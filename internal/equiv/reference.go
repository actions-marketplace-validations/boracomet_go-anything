package equiv

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// Reference is the port to compare with: File, else Base.
type Reference struct {
	// File is a Go file, or a folder of them.
	File string
	// Base is a commit, branch or tag of the module's repository.
	Base string
}

// put replaces the port in copy, a private copy of the module in moduleDir, with the reference.
// It says what the reference is and which part of the port it stands for.
func (r Reference) put(moduleDir, copy string) (label, stands string, err error) {
	if r.File == "" {
		return commitPort(moduleDir, copy, r.Base)
	}
	info, err := os.Stat(r.File)
	if err != nil {
		return "", "", fmt.Errorf("reading the reference port: %w", err)
	}
	if info.IsDir() {
		from := r.File
		if _, err := os.Stat(filepath.Join(from, core.ManifestFile)); err == nil {
			from = filepath.Join(from, core.PortDir) // a whole port module
		}
		files, err := portFiles(from)
		if err != nil {
			return "", "", fmt.Errorf("reading the reference port: %w", err)
		}
		if len(files) == 0 {
			return "", "", fmt.Errorf("the reference %s holds no Go files", r.File)
		}
		return "folder", core.PortDir + "/", replacePort(copy, files)
	}
	text, err := os.ReadFile(r.File)
	if err != nil {
		return "", "", fmt.Errorf("reading the reference port: %w", err)
	}
	// One file stands for the file of the port that has its name, else for port.go: a port split
	// over several files is compared one file at a time, with the others shared.
	stands = core.PortFile
	if same := path.Join(core.PortDir, filepath.Base(r.File)); same != stands && !strings.HasSuffix(same, "_test.go") {
		if info, err := os.Stat(filepath.Join(copy, filepath.FromSlash(same))); err == nil && info.Mode().IsRegular() {
			stands = same
		}
	}
	return "file", stands, os.WriteFile(filepath.Join(copy, filepath.FromSlash(stands)), text, 0o644)
}

// portFiles are the files of a port's folder by path relative to it, tests left out.
func portFiles(dir string) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(p, "_test.go") {
			return err
		}
		if info, err := os.Stat(p); err != nil || !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		out[filepath.ToSlash(rel)] = data
		return err
	})
	if err != nil {
		return nil, err
	}
	for name := range out {
		if strings.HasSuffix(name, ".go") {
			return out, nil
		}
	}
	return nil, nil
}

func replacePort(copy string, files map[string][]byte) error {
	dir := filepath.Join(copy, core.PortDir)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	for name, data := range files {
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return fmt.Errorf("the reference holds a file outside its folder: %s", name)
		}
		to := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(to, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if said := strings.TrimSpace(stderr.String()); said != "" {
			return "", errors.New(said)
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return string(out), nil
}

// commitPort puts the whole port/ folder of a commit in the copy.
func commitPort(moduleDir, copy, name string) (label, stands string, err error) {
	if strings.TrimSpace(name) == "" || strings.HasPrefix(name, "-") {
		return "", "", fmt.Errorf("--base needs a commit, branch or tag, not `%s`", name)
	}
	if _, err := git(moduleDir, "rev-parse", "--show-toplevel"); err != nil {
		return "", "", fmt.Errorf("--base reads the port from the repository's history: %w", err)
	}
	commit, err := git(moduleDir, "rev-parse", "--verify", "--quiet", name+"^{commit}")
	if err != nil {
		return "", "", fmt.Errorf("this clone has no commit `%s`", name)
	}
	commit = strings.TrimSpace(commit)
	// Paths in a tree are from the top of the repository, and git says where the module is in it.
	prefix, err := git(moduleDir, "rev-parse", "--show-prefix")
	if err != nil {
		return "", "", err
	}
	here := strings.TrimSuffix(prefix, "\n") + core.PortDir + "/"
	list, err := git(moduleDir, "ls-tree", "-r", "-z", "--full-tree", commit, "--", here)
	if err != nil {
		return "", "", err
	}
	files := map[string][]byte{}
	for _, entry := range strings.Split(list, "\x00") {
		meta, file, ok := strings.Cut(entry, "\t")
		if !ok || strings.HasSuffix(file, "_test.go") {
			continue
		}
		fields := strings.Fields(meta) // mode, type, object
		if len(fields) != 3 || fields[1] != "blob" || fields[0] == "120000" {
			return "", "", fmt.Errorf("commit `%s` holds something that is not a file at %s", name, file)
		}
		text, err := git(moduleDir, "cat-file", "blob", fields[2])
		if err != nil {
			return "", "", err
		}
		files[strings.TrimPrefix(file, here)] = []byte(text)
	}
	if _, ok := files[path.Base(core.PortFile)]; !ok {
		return "", "", fmt.Errorf("commit `%s` has no %s%s", name, here, path.Base(core.PortFile))
	}
	return "commit " + commit, core.PortDir + "/", replacePort(copy, files)
}

// digest is the SHA-256 of the port of a module: its files by name, tests left out.
func digest(moduleDir string) string {
	dir := filepath.Join(moduleDir, core.PortDir)
	files, err := portFiles(dir)
	if err != nil {
		return ""
	}
	h := sha256.New()
	for _, name := range sorted(files) {
		fmt.Fprintf(h, "%s\x00%d\x00", name, len(files[name]))
		h.Write(files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}
