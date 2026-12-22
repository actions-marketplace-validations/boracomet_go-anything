// Package builtfrom records which sources a built library came from, by content
// (rust-anything's `built_from.rs`).
//
// A file's date says little about its content: `mv port.go.bak port.go`, `cp -p`, `tar x` and a
// restored backup all put a source in place with an older date than the library. `go build` reads
// contents, so a build is never stale; the library an earlier build left is. A build therefore
// writes a record, the hashes of the sources and of the library it installed, and a library is
// replayed or shipped only while both still hold.
package builtfrom

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/state"
)

const (
	// Host is the record of the last build for this machine, relative to the port module.
	Host = ".go-anything/built-from.json"
	// AndroidFile is the same record for the libraries of `build --profile android`.
	AndroidFile = ".go-anything/built-from-android.json"
)

// seal is what a record holds.
type seal struct {
	Schema string `json:"schema"`
	// SourcesSHA256 is one hash over the path and content of every file Sources lists.
	SourcesSHA256 string `json:"sources_sha256"`
	// Libraries is the SHA-256 of each library the build left: by its file name in build/, or by
	// its ABI for Android.
	Libraries map[string]string `json:"libraries"`
}

const unreadable = "cannot list what the library is built from; fix the cause below and build again"

// sourceExts are the extensions of the files the go command compiles into a package.
var sourceExts = map[string]bool{
	".go": true, ".c": true, ".cc": true, ".cpp": true, ".cxx": true, ".m": true, ".h": true, ".hh": true,
	".hpp": true, ".hxx": true, ".f": true, ".F": true, ".for": true, ".f90": true, ".s": true, ".S": true,
	".sx": true, ".swig": true, ".swigcxx": true, ".syso": true,
}

// SourceFiles lists the files the port module's library is built from: go.mod, go.sum and the
// sources of the module and of the local folders its go.mod replaces modules with, tests left out,
// and the files they embed. Published modules are left out: go.sum holds their hashes.
func SourceFiles(moduleDir string) ([]string, error) {
	return sourceFiles(context.Background(), moduleDir, nil)
}

// sourceFiles is SourceFiles for a build with env, the variables that choose the files (nil: a
// build for this machine).
func sourceFiles(ctx context.Context, moduleDir string, env []string) ([]string, error) {
	roots := []string{moduleDir}
	mod, err := os.ReadFile(filepath.Join(moduleDir, "go.mod"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		parsed, err := modfile.Parse("go.mod", mod, nil)
		if err != nil {
			return nil, err
		}
		for _, r := range parsed.Replace {
			if r.New.Version != "" {
				continue // a published module in place of another
			}
			dep := filepath.FromSlash(r.New.Path)
			if !filepath.IsAbs(dep) {
				dep = filepath.Join(moduleDir, dep)
			}
			roots = append(roots, dep)
		}
	}
	var out []string
	embeds := false
	seen := map[string]bool{}
	for _, root := range roots {
		if err := scan(root, root, seen, &out, &embeds); err != nil {
			return nil, err
		}
	}
	if embeds {
		files, err := embedded(ctx, moduleDir, env)
		if err != nil {
			return nil, err
		}
		out = append(out, files...)
	}
	sort.Strings(out)
	unique := out[:0]
	for i, f := range out {
		if i == 0 || f != out[i-1] {
			unique = append(unique, f)
		}
	}
	return unique, nil
}

// scan adds the source files under dir, a folder of the module at root. Symbolic links are
// followed, as the compiler does, each folder once.
func scan(root, dir string, seen map[string]bool, out *[]string, embeds *bool) error {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // go says what is missing when it builds
		}
		return err
	}
	if seen[real] {
		return nil
	}
	seen[real] = true
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Stat(path)
		if err != nil {
			continue // a link to nothing
		}
		if info.IsDir() {
			if name == "testdata" || name == "node_modules" || dir == root && name == "build" {
				continue
			}
			if err := scan(root, path, seen, out, embeds); err != nil {
				return err
			}
			continue
		}
		module := dir == root && (name == "go.mod" || name == "go.sum")
		if !module && (!sourceExts[filepath.Ext(name)] || strings.HasSuffix(name, "_test.go")) {
			continue
		}
		*out = append(*out, path)
		if !*embeds && strings.HasSuffix(name, ".go") {
			text, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			*embeds = bytes.Contains(text, []byte("//go:embed"))
		}
	}
	return nil
}

// embedded lists the files the library embeds (`//go:embed`), as the go command resolves their
// patterns, so a file added to an embedded folder is one of them.
func embedded(ctx context.Context, moduleDir string, env []string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-json=Dir,Standard,Module,EmbedFiles", ".")
	cmd.Dir = moduleDir
	cmd.Env = Env(env)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("go list: %w\n%s", err, strings.TrimSpace(stderr.String()))
	}
	var out []string
	for dec := json.NewDecoder(&stdout); dec.More(); {
		var p struct {
			Dir      string
			Standard bool
			Module   *struct {
				Main    bool
				Replace *struct{ Version string }
			}
			EmbedFiles []string
		}
		if err := dec.Decode(&p); err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		local := p.Module != nil && (p.Module.Main || p.Module.Replace != nil && p.Module.Replace.Version == "")
		if p.Standard || !local {
			continue
		}
		for _, f := range p.EmbedFiles {
			out = append(out, filepath.Join(p.Dir, filepath.FromSlash(f)))
		}
	}
	return out, nil
}

// Env is this process's environment with what every build of a port module sets, and more.
func Env(more []string) []string {
	env := append(os.Environ(), "CGO_ENABLED=1", "GOWORK=off", "GOFLAGS=-mod=mod")
	return append(env, more...)
}

// snapshot is the SHA-256 of each source file, by its path from the module.
type snapshot map[string]string

func snapshotOf(ctx context.Context, moduleDir string, env []string) (snapshot, error) {
	// `go list` names files by their real path, and a relative path must not depend on how the
	// module was named.
	dir, err := filepath.EvalSymlinks(moduleDir)
	if err != nil {
		return nil, err
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return nil, err
	}
	files, err := sourceFiles(ctx, dir, env)
	if err != nil {
		return nil, err
	}
	out := snapshot{}
	for _, f := range files {
		sum, err := Digest(f)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(dir, f)
		if err != nil {
			rel = f
		}
		out[filepath.ToSlash(rel)] = sum
	}
	return out, nil
}

func (s snapshot) sha256() string {
	names := make([]string, 0, len(s))
	for name := range s {
		names = append(names, name)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		fmt.Fprintf(h, "%s\x00%s\n", name, s[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// withoutModule leaves out go.mod and go.sum, which the go command itself completes while it
// builds (-mod=mod).
func (s snapshot) withoutModule() snapshot {
	out := snapshot{}
	for name, sum := range s {
		if name != "go.mod" && name != "go.sum" {
			out[name] = sum
		}
	}
	return out
}

// Digest is the SHA-256 of a file.
func Digest(file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func loadSeal(moduleDir, file string) (seal, bool) {
	var s seal
	ok := state.Load(moduleDir, file, &s) && s.Schema == state.Schema("built-from") && s.SourcesSHA256 != "" && len(s.Libraries) > 0
	return s, ok
}

func saveSeal(moduleDir, file string, sources snapshot, libs map[string]string) error {
	data, err := json.MarshalIndent(seal{Schema: state.Schema("built-from"), SourcesSHA256: sources.sha256(), Libraries: libs}, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(moduleDir, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("recording what the library is built from: %w", err)
	}
	return os.Rename(tmp, path)
}

func discardSeal(moduleDir, file string) error {
	err := os.Remove(filepath.Join(moduleDir, filepath.FromSlash(file)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Run runs compile, then finish, and records in file what the libraries they left came from.
// Sources that change while they run fail the build: which of the two versions the library holds
// is not known. Sources that cannot be listed do not: the library is built, and Stale says why it
// is not replayed.
func Run(ctx context.Context, moduleDir, file string, env []string, compile, finish func() error, libs func() (map[string]string, error)) error {
	before, listed := snapshotOf(ctx, moduleDir, env)
	if err := compile(); err != nil {
		return err
	}
	compiled, err := snapshotOf(ctx, moduleDir, env)
	listed = errors.Join(listed, err)
	if err := finish(); err != nil {
		return err
	}
	after, err := snapshotOf(ctx, moduleDir, env)
	if err = errors.Join(listed, err); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return discardSeal(moduleDir, file)
	}
	if before.withoutModule().sha256() != compiled.withoutModule().sha256() || compiled.sha256() != after.sha256() {
		if err := discardSeal(moduleDir, file); err != nil {
			return err
		}
		return fmt.Errorf("the port's sources changed while go was building; run `%s build %s` again", core.Name, moduleDir)
	}
	sums, err := libs()
	if err != nil {
		return err
	}
	return saveSeal(moduleDir, file, after, sums)
}

// Record records libraries with these hashes as built from the sources as they are now, for a
// caller that put them there itself.
func Record(moduleDir, file string, env []string, libs map[string]string) error {
	sources, err := snapshotOf(context.Background(), moduleDir, env)
	if err != nil {
		return err
	}
	return saveSeal(moduleDir, file, sources, libs)
}

// Stale says why a library with these hashes is not known to hold the port as it is now: "" when
// it does.
func Stale(moduleDir, file string, env []string, sums map[string]string) (string, error) {
	s, ok := loadSeal(moduleDir, file)
	now, err := snapshotOf(context.Background(), moduleDir, env)
	if err != nil {
		return "", fmt.Errorf("%s:\n%w", unreadable, err)
	}
	if !ok {
		return "has no record of the sources it was built from", nil
	}
	for name, sum := range sums {
		if s.Libraries[name] != sum {
			return "is not the library the last build installed", nil
		}
	}
	if s.SourcesSHA256 != now.sha256() {
		return "was built from other contents than the port's sources have now", nil
	}
	return "", nil
}

// androidEnv chooses the sources of an Android build. The ABIs differ in nothing a port module's
// generated files select on.
var androidEnv = []string{"GOOS=android", "GOARCH=arm64"}

// Android runs build, which leaves a library for each ABI and returns their paths by ABI, and
// records what they came from, as `build` does for this machine's library. An ABI built earlier from
// the same sources stays recorded.
func Android(ctx context.Context, moduleDir string, build func() (map[string]string, error)) error {
	sums := map[string]string{}
	compile := func() error {
		libs, err := build()
		for abi, lib := range libs {
			if err == nil {
				sums[abi], err = Digest(lib)
			}
		}
		return err
	}
	return Run(ctx, moduleDir, AndroidFile, androidEnv, compile, func() error { return nil }, func() (map[string]string, error) {
		if last, ok := loadSeal(moduleDir, AndroidFile); ok {
			now, err := snapshotOf(ctx, moduleDir, androidEnv)
			if err == nil && last.SourcesSHA256 == now.sha256() {
				for abi, sum := range last.Libraries {
					if _, built := sums[abi]; !built {
						sums[abi] = sum
					}
				}
			}
		}
		return sums, nil
	})
}

// AndroidStale says why lib, the library for abi, is not known to hold the port as it is now: ""
// when it does.
func AndroidStale(moduleDir, abi, lib string) (string, error) {
	sum, err := Digest(lib)
	if err != nil {
		return "", err
	}
	return Stale(moduleDir, AndroidFile, androidEnv, map[string]string{abi: sum})
}
