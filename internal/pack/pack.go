// Package pack is `go-anything package`: it turns a gated port module into packages end users
// install (rust-anything's `package`, in src/package.rs).
//
// A port module is a C shared library plus the wrapper the original's callers load, so what ships
// is the wrapper and one library per platform:
//
//   - a TypeScript/JavaScript port becomes an npm package: a main package whose loader picks
//     `<name>-<platform>` from its optionalDependencies and falls back to the original when it is
//     one plain JS file, and one package per platform holding that platform's library;
//   - a Python port becomes a wheel (`py3-none-<platform>`, ctypes loads the library) importable
//     under the original's module name, built by a script of the package folder.
//
// It writes files, and builds a wheel and replays the recorded cases for this machine. It never
// builds for another platform (the generated GitHub Actions workflow builds each one on its own
// runner: cgo needs a C compiler for the target) and never publishes. A CLI front door (a whole
// app) is not covered: go-anything has no front door yet.
package pack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

const (
	// Stamp lists what the last run wrote, so a rerun replaces only that.
	Stamp       = "go-anything-package.json"
	stampSchema = "go-anything/package@1"
	// GoDir is the folder of the package that holds the Go sources the library is built from.
	GoDir = "go"
)

// Options are the command's flags.
type Options struct {
	// ModuleDir is the port module made by `bridge`.
	ModuleDir string
	// Name is the package name on npm or PyPI; defaults to the module's name (`textkit-go`).
	Name string
	// Version defaults to the original package's.
	Version string
	// Out is the output folder; defaults to `<module>/build/package`: gate reads every Go file of
	// the port module except the ones under build/, so a package folder anywhere else in the module
	// would be checked as if it were the port.
	Out string
	// DryRun lists what would be written and writes nothing.
	DryRun bool
	// Fallback is the module the npm loader requires where no library fits the platform (for
	// example the original npm package); it defaults to the original file when that is plain JS.
	Fallback string
}

// Layout says what a package folder holds.
type Layout string

const (
	NPM   Layout = "npm"
	Wheel Layout = "wheel"
)

// Outcome is what `package` did, as it prints with --json.
type Outcome struct {
	Layout  Layout `json:"layout"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Out     string `json:"out"`
	// Module is the Python module the wheel installs (`import <module>`).
	Module string `json:"module,omitempty"`
	// Platforms are the npm platform packages, `<name>-<key>`.
	Platforms []string `json:"platforms,omitempty"`
	// Wheel is the wheel built for this machine, relative to Out.
	Wheel  string   `json:"wheel,omitempty"`
	Files  []string `json:"files"`
	DryRun bool     `json:"dry_run"`
	Notes  []string `json:"notes"`
}

// Platform is a platform a port ships a library for. cgo links the library with the platform's own
// C compiler, so each one is built on a runner of that platform and none is cross-compiled.
type Platform struct {
	// Key is the npm key (`darwin-arm64`), also the name of the platform package's suffix.
	Key    string
	GOOS   string
	GOARCH string
	// OS, CPU and Libc are npm's `os`, `cpu` and `libc` fields of the platform package.
	OS, CPU, Libc string
	// Runner is the GitHub-hosted runner of that platform, as of writing; check the labels
	// GitHub offers before relying on them.
	Runner string
	// WheelTag is the platform part of a wheel's tag.
	WheelTag string
}

// Platforms are the platforms the generated workflows build for.
var Platforms = []Platform{
	{Key: "darwin-arm64", GOOS: "darwin", GOARCH: "arm64", OS: "darwin", CPU: "arm64", Runner: "macos-latest", WheelTag: "macosx_12_0_arm64"},
	{Key: "darwin-x64", GOOS: "darwin", GOARCH: "amd64", OS: "darwin", CPU: "x64", Runner: "macos-15-intel", WheelTag: "macosx_12_0_x86_64"},
	{Key: "linux-x64-gnu", GOOS: "linux", GOARCH: "amd64", OS: "linux", CPU: "x64", Libc: "glibc", Runner: "ubuntu-22.04", WheelTag: "manylinux_2_35_x86_64"},
	{Key: "linux-arm64-gnu", GOOS: "linux", GOARCH: "arm64", OS: "linux", CPU: "arm64", Libc: "glibc", Runner: "ubuntu-22.04-arm", WheelTag: "manylinux_2_35_aarch64"},
	{Key: "win32-x64", GOOS: "windows", GOARCH: "amd64", OS: "win32", CPU: "x64", Runner: "windows-latest", WheelTag: "win_amd64"},
}

// LibFile is the library's file name on the platform: libtextkit_go.dylib, .so or textkit_go.dll.
func (p Platform) LibFile(m *core.Manifest) string {
	lib := codegen.LibName(m)
	switch p.GOOS {
	case "darwin":
		return "lib" + lib + ".dylib"
	case "windows":
		return lib + ".dll"
	}
	return "lib" + lib + ".so"
}

// Host is the platform of the machine running go-anything, when a package is built for it.
func Host() (Platform, bool) {
	for _, p := range Platforms {
		if p.GOOS == runtime.GOOS && p.GOARCH == runtime.GOARCH {
			if p.GOOS == "linux" && isMusl() {
				return Platform{}, false
			}
			return p, true
		}
	}
	return Platform{}, false
}

func isMusl() bool {
	found, _ := filepath.Glob("/lib/ld-musl-*")
	return len(found) > 0
}

type content struct {
	text string
	copy string // a file to copy
	exec bool
}

type file struct {
	path string
	content
}

func text(path, s string) file { return file{path: path, content: content{text: s}} }

// Package lays out the packages of a port module.
func Package(ctx context.Context, opts Options) (*Outcome, error) {
	moduleDir, err := filepath.Abs(opts.ModuleDir)
	if err != nil {
		return nil, err
	}
	if opts.Version != "" {
		if err := validateVersion(opts.Version); err != nil {
			return nil, err
		}
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	if m.Kind != core.BridgeCShared {
		return nil, fmt.Errorf("package covers the C shared library bridge; this port module is a %q bridge", m.Kind)
	}
	var layout Layout
	switch m.Language {
	case core.LangTS:
		layout = NPM
	case core.LangPython:
		layout = Wheel
	default:
		return nil, fmt.Errorf("package covers Python and TypeScript/JavaScript ports; this one is %s", m.Language.DisplayName())
	}
	if opts.Fallback != "" && layout != NPM {
		return nil, fmt.Errorf("--fallback is for TypeScript/JavaScript ports; this one is %s", m.Language.DisplayName())
	}
	if err := refuseKept(m); err != nil {
		return nil, err
	}
	if stubs := unported(moduleDir); len(stubs) > 0 && !opts.DryRun {
		return nil, fmt.Errorf("%s is not a port yet: %s still holds `%s`. Port it, check it with `%s gate %s`, then package again",
			moduleDir, strings.Join(stubs, ", "), core.StubMarker, core.Name, shell(moduleDir))
	}
	out := filepath.Join(moduleDir, build.Dir, "package")
	if opts.Out != "" {
		if out, err = filepath.Abs(opts.Out); err != nil {
			return nil, err
		}
	}
	for _, dir := range []string{filepath.Join(moduleDir, core.PortDir), filepath.Join(moduleDir, "goany")} {
		if within(out, dir) {
			return nil, fmt.Errorf("--out cannot be inside the port module's %s folder", filepath.Base(dir))
		}
	}
	name := opts.Name
	if name == "" {
		name = m.ModuleName
	}
	var notes []string
	version := opts.Version
	if version == "" {
		version = originalVersion(moduleDir, m)
		if version == "" {
			version = "0.1.0"
			notes = append(notes, "No version found in the original package; using 0.1.0. Pass --version to set one.")
		}
	}
	p := &plan{moduleDir: moduleDir, out: out, m: m, name: name, version: version, opts: opts}
	switch layout {
	case NPM:
		err = p.npm()
	default:
		err = p.wheel()
	}
	if err != nil {
		return nil, passedFlagError(err, opts)
	}
	notes = append(notes, p.notes...)
	notes = append(notes, "Nothing was published.")
	outcome := &Outcome{Layout: layout, Name: name, Version: version, Out: out, Module: p.module,
		Platforms: p.platforms, DryRun: opts.DryRun}
	for _, f := range p.files {
		outcome.Files = append(outcome.Files, f.path)
	}
	if opts.DryRun {
		outcome.Notes = notes
		return outcome, nil
	}
	w, err := write(out, layout, name, version, p.files)
	if err != nil {
		return nil, err
	}
	if layout == Wheel {
		wheelNotes, wheel, err := p.buildWheel(ctx, w)
		if err != nil {
			return nil, err
		}
		notes = append(notes, wheelNotes...)
		outcome.Wheel = wheel
		if wheel != "" {
			outcome.Files = append(outcome.Files, wheel)
		}
	}
	note, err := p.smoke(ctx)
	if err != nil {
		return nil, err
	}
	notes = append(notes, note)
	outcome.Notes = notes
	return outcome, nil
}

// plan is what one run lays out.
type plan struct {
	moduleDir, out string
	m              *core.Manifest
	name, version  string
	opts           Options
	files          []file
	notes          []string
	module         string
	platforms      []string
	// hostLib is this machine's built library, when there is a fresh one; hostPlatform its platform.
	hostLib      string
	hostPlatform Platform
}

// refuseKept stops a module whose wrapper reaches back into the original's repository: a kept
// export or a class that stays in the original is served from the original's file by a path
// relative to the port module, which a package does not carry.
func refuseKept(m *core.Manifest) error {
	var names []string
	for _, k := range m.Kept {
		names = append(names, k.Name)
	}
	for _, c := range m.Classes {
		if c.Blocker != nil {
			names = append(names, c.Name)
		}
	}
	if len(names) > 0 {
		return fmt.Errorf("%s stay in the original (kept exports and classes the port does not cover): the wrapper loads them from the original's repository, which a package does not carry. Port them, or package a unit without them",
			strings.Join(names, ", "))
	}
	return nil
}

// unported lists the files of port/ that still hold a stub.
func unported(moduleDir string) []string {
	var found []string
	root := filepath.Join(moduleDir, core.PortDir)
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), core.StubMarker) {
			rel, _ := filepath.Rel(moduleDir, path)
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(found)
	return found
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func shell(path string) string {
	if strings.ContainsAny(path, " \t'\"$`\\") {
		return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
	}
	return path
}

// goSources lists the files the library is built from, relative to the port module: the module
// file, the generated cgo side, the generated runtime and the port. Tests stay behind.
func goSources(moduleDir string) ([]string, error) {
	var files []string
	for _, f := range []string{"go.mod", "go.sum", "main.go", "wire.go"} {
		if _, err := os.Stat(filepath.Join(moduleDir, f)); err == nil {
			files = append(files, f)
		} else if f != "go.sum" {
			return nil, fmt.Errorf("%s has no %s: run `%s bridge --force` to write it again", moduleDir, f, core.Name)
		}
	}
	for _, dir := range []string{"goany", core.PortDir} {
		err := filepath.WalkDir(filepath.Join(moduleDir, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			base := d.Name()
			if d.IsDir() {
				if base == "testdata" || strings.HasPrefix(base, ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(base, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(moduleDir, path)
			files = append(files, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// goFiles are the Go sources as files of the package, under go/.
func (p *plan) goFiles() error {
	sources, err := goSources(p.moduleDir)
	if err != nil {
		return err
	}
	for _, rel := range sources {
		p.files = append(p.files, file{path: GoDir + "/" + rel, content: content{copy: filepath.Join(p.moduleDir, filepath.FromSlash(rel))}})
	}
	return nil
}

// hostLibrary finds this machine's built library and says whether it is older than the sources.
func (p *plan) hostLibrary(wrapper string) {
	host, ok := Host()
	if !ok {
		p.notes = append(p.notes, fmt.Sprintf("This machine (%s/%s) is not one of the platforms packages are built for, so none was tried here.", runtime.GOOS, runtime.GOARCH))
		return
	}
	p.hostPlatform = host
	lib := build.Library(p.moduleDir, p.m)
	info, err := os.Stat(lib)
	if err != nil {
		p.notes = append(p.notes, fmt.Sprintf("No built library in %s: run `%s build %s` and package again to try the package on this machine.",
			filepath.Join(p.moduleDir, build.Dir), core.Name, shell(p.moduleDir)))
		return
	}
	sources, _ := goSources(p.moduleDir)
	sources = append(sources, wrapper)
	for _, rel := range sources {
		if st, err := os.Stat(filepath.Join(p.moduleDir, filepath.FromSlash(rel))); err == nil && st.ModTime().After(info.ModTime().Add(time.Second)) {
			p.notes = append(p.notes, fmt.Sprintf("%s is older than %s: run `%s build %s` and package again; no library of this machine was put in the package.",
				lib, rel, core.Name, shell(p.moduleDir)))
			return
		}
	}
	p.hostLib = lib
}

// ---- names and versions ----------------------------------------------------------------------

var (
	numberRe = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)
	preRe    = regexp.MustCompile(`^[0-9A-Za-z-]+$`)
)

// validateVersion accepts MAJOR.MINOR.PATCH with an optional -prerelease, as npm's semver takes it:
// no whitespace and no leading zeros in a number.
func validateVersion(version string) error {
	numbers, pre, hasPre := strings.Cut(version, "-")
	parts := strings.Split(numbers, ".")
	ok := len(parts) == 3
	for _, part := range parts {
		ok = ok && numberRe.MatchString(part)
	}
	if ok && hasPre {
		for _, id := range strings.Split(pre, ".") {
			if id == "" || !preRe.MatchString(id) || (isDigits(id) && !numberRe.MatchString(id)) {
				ok = false
			}
		}
	}
	if !ok {
		return fmt.Errorf("`%s` is not a valid package version (MAJOR.MINOR.PATCH, e.g. 1.2.0); pass --version", version)
	}
	return nil
}

// passedFlagError rewrites a refusal of a name or version the user passed with --name or --version:
// it names the flag and value instead of telling them to pass the flag they just passed (upstream
// #1612). A name or version taken from the module or the original still ends with the hint.
func passedFlagError(err error, opts Options) error {
	text := err.Error()
	for _, f := range []struct{ flag, value, hint string }{
		{"--name", opts.Name, "; pass --name"},
		{"--version", opts.Version, "; pass --version"},
	} {
		if f.value == "" || !strings.HasSuffix(text, f.hint) {
			continue
		}
		text = strings.TrimSuffix(text, f.hint)
		quoted := "`" + f.value + "`"
		if strings.Contains(text, quoted) {
			text = strings.Replace(text, quoted, "`"+f.flag+" "+f.value+"`", 1)
		} else {
			text = f.flag + " " + text
		}
		return errors.New(text)
	}
	return err
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

var npmSegment = regexp.MustCompile(`^[a-z0-9-][a-z0-9._-]*$`)

// validateNPMName takes a name npm accepts at publish time: lowercase and URL-safe, a scope that is
// exactly `@scope/name`, and no `.` or `_` at the start of either part.
func validateNPMName(name string) error {
	if len(name) > 214 {
		return badNPMName(name)
	}
	segments := []string{name}
	if rest, ok := strings.CutPrefix(name, "@"); ok {
		scope, bare, found := strings.Cut(rest, "/")
		if !found {
			return badNPMName(name)
		}
		segments = []string{bare, scope}
	}
	for _, segment := range segments {
		if !npmSegment.MatchString(segment) {
			return badNPMName(name)
		}
	}
	return nil
}

func badNPMName(name string) error {
	return fmt.Errorf("`%s` is not a valid npm package name (lowercase, URL-safe); pass --name", name)
}

var pypiName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?$`)

func validatePyPIName(name string) error {
	if !pypiName.MatchString(name) || len(name) > 214 {
		return fmt.Errorf("invalid Python package name `%s`: use ASCII letters, digits, `-`, `_`, or `.`; pass --name", name)
	}
	return nil
}

// ---- writing ---------------------------------------------------------------------------------

type stamp struct {
	Schema  string   `json:"schema"`
	Layout  Layout   `json:"layout"`
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Files   []string `json:"files"`
}

type writer struct {
	out   string
	stamp stamp
}

// add lists one more file in the stamp: a file the run made after writing, such as the wheel.
func (w *writer) add(path string) error {
	w.stamp.Files = append(w.stamp.Files, path)
	return w.writeStamp()
}

func (w *writer) writeStamp() error {
	if err := os.MkdirAll(w.out, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(w.stamp, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(w.out, Stamp), append(data, '\n'), 0o644)
}

func safeRelative(path string) bool {
	if path == "" || filepath.IsAbs(path) || strings.HasPrefix(path, "/") {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." || part == "" || part == "." {
			return false
		}
	}
	return true
}

// write puts the files in the output folder. The stamp of an earlier run says which files are
// ours: those are replaced and anything else is left alone; a non-empty folder without a stamp is
// refused. The stamp is written before the files and again after, so a run that stops halfway
// leaves a folder the next run takes over.
func write(out string, layout Layout, name, version string, files []file) (*writer, error) {
	for _, f := range files {
		if !safeRelative(f.path) {
			return nil, fmt.Errorf("refusing to write outside the package output folder: `%s`", f.path)
		}
	}
	stampPath := filepath.Join(out, Stamp)
	var listed []string
	if data, err := os.ReadFile(stampPath); err == nil {
		var old stamp
		if err := json.Unmarshal(data, &old); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", stampPath, err)
		}
		for _, f := range old.Files {
			if safeRelative(f) {
				if err := os.Remove(filepath.Join(out, filepath.FromSlash(f))); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return nil, err
				}
			}
		}
		listed = old.Files
	} else if entries, err := os.ReadDir(out); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%s is not empty and was not written by `%s package`; pass --out with an empty or new folder", out, core.Name)
	}
	w := &writer{out: out, stamp: stamp{Schema: stampSchema, Layout: layout, Name: name, Version: version}}
	seen := map[string]bool{}
	w.stamp.Files = append(w.stamp.Files, listed...)
	for _, f := range listed {
		seen[f] = true
	}
	var written []string
	for _, f := range files {
		written = append(written, f.path)
		if !seen[f.path] {
			w.stamp.Files = append(w.stamp.Files, f.path)
		}
	}
	if err := w.writeStamp(); err != nil {
		return nil, err
	}
	for _, f := range files {
		target := filepath.Join(out, filepath.FromSlash(f.path))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		mode := os.FileMode(0o644)
		if f.exec {
			mode = 0o755
		}
		var err error
		if f.copy != "" {
			var data []byte
			if data, err = os.ReadFile(f.copy); err == nil {
				err = os.WriteFile(target, data, mode)
			}
		} else {
			err = os.WriteFile(target, []byte(f.text), mode)
		}
		if err != nil {
			return nil, fmt.Errorf("writing %s: %w", target, err)
		}
	}
	w.stamp.Files = written
	return w, w.writeStamp()
}
