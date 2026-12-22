package pack

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
)

// smoke replays the recorded cases through the package that was just written, the way an install
// would load it: the wheel unpacked as the module the original's callers import, or the npm
// package with its loader forbidden to fall back to the original (GO_ANYTHING_MODE=new). A package
// that only works because the original answers fails here. It returns the note to print and an
// error when a case differs.
func (p *plan) smoke(ctx context.Context) (string, error) {
	if _, err := os.Stat(filepath.Join(p.moduleDir, core.CasesFile)); err != nil {
		return fmt.Sprintf("Not verified: %s has no recorded cases, so nothing was run through the package; run `%s record %s` and package again.",
			p.moduleDir, core.Name, shell(p.moduleDir)), nil
	}
	if p.hostLib == "" {
		return "Not verified: the package holds no library of this machine, so the recorded cases were not run through it.", nil
	}
	if os.Getenv(core.EnvMode) == "old" {
		return "Not verified: " + core.EnvMode + "=old is set, which runs the original; unset it and package again.", nil
	}
	harness, err := core.TheHarness()
	if err != nil {
		return "Not verified: " + err.Error(), nil
	}
	scratch, err := os.MkdirTemp("", "go-anything-package-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(scratch)
	opts := core.DiffOptions{}
	var through string
	switch p.m.Language {
	case core.LangPython:
		wheel := filepath.Join(p.out, "dist", p.wheelFile(p.hostPlatform))
		if err := p.scratchWheel(scratch, wheel); err != nil {
			return "", err
		}
		through = wheel
	default:
		note, err := p.scratchNPM(scratch)
		if err != nil || note != "" {
			return note, err
		}
		preload := filepath.Join(scratch, "mode-new.cjs")
		if err := os.WriteFile(preload, []byte("process.env."+core.EnvMode+" = 'new'\n"), 0o644); err != nil {
			return "", err
		}
		opts.NodeArgs = []string{"-r", preload}
		through = p.out
	}
	report, err := harness.Diff(ctx, scratch, opts)
	if err != nil {
		return "", fmt.Errorf("running the recorded cases through %s: %w", through, err)
	}
	if report.Total == 0 || !report.OK() {
		first := ""
		if len(report.Mismatches) > 0 {
			mm := report.Mismatches[0]
			first = fmt.Sprintf(" (first: %s, %s %s: %s)", mm.Fn, mm.Where, mm.Path, mm.Detail)
		}
		return "", fmt.Errorf("the package answers %d of %d recorded cases differently from the original%s: run `%s diff %s` for the differences, fix the port and package again",
			report.Total-report.Matched-report.Known, report.Total, first, core.Name, shell(p.moduleDir))
	}
	return fmt.Sprintf("Verified: all %d recorded cases ran through %s on this machine, loaded as an install loads it, with no fallback to the original.", report.Total, through), nil
}

// scratchModule writes what Diff reads of a port module into scratch: the manifest pointed at the
// original's repository, the recording and its settings, and a stand-in for build/ that is empty,
// so a wrapper that loaded the library from there instead of from the package would fail.
func (p *plan) scratchModule(scratch, moduleName string) error {
	root, err := p.m.OriginalRoot(p.moduleDir)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(scratch, root)
	if err != nil {
		return err
	}
	m := *p.m
	m.Root = filepath.ToSlash(rel)
	m.ModuleName = moduleName
	if err := m.Write(scratch); err != nil {
		return err
	}
	for _, name := range []string{core.CasesFile, core.RecordedFromFile, core.KnownDiffsFile, core.PinnedFile} {
		data, err := os.ReadFile(filepath.Join(p.moduleDir, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(scratch, name), data, 0o644); err != nil {
			return err
		}
	}
	lib := build.Library(scratch, &m)
	if err := os.MkdirAll(filepath.Dir(lib), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(lib, nil, 0o644); err != nil {
		return err
	}
	return build.Record(scratch)
}

// scratchWheel unpacks the wheel's module into scratch/python/, where the harness imports the
// port from, named as the original's callers import it.
func (p *plan) scratchWheel(scratch, wheel string) error {
	if err := p.scratchModule(scratch, p.module); err != nil {
		return err
	}
	r, err := zip.OpenReader(wheel)
	if err != nil {
		return fmt.Errorf("opening the wheel: %w", err)
	}
	defer r.Close()
	prefix := strings.ReplaceAll(p.module, ".", "/") + "/"
	for _, member := range r.File {
		if !strings.HasPrefix(member.Name, prefix) || member.FileInfo().IsDir() {
			continue
		}
		target := filepath.Join(scratch, "python", filepath.FromSlash(member.Name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		src, err := member.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(src)
		src.Close()
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, member.Mode()); err != nil {
			return err
		}
	}
	return nil
}

// scratchNPM copies the main package and this machine's platform package into scratch, with the
// koffi the port module installed beside them. A non-empty note says why it cannot be checked.
func (p *plan) scratchNPM(scratch string) (string, error) {
	koffi := filepath.Join(p.moduleDir, "node_modules")
	if _, err := os.Stat(filepath.Join(koffi, "koffi")); err != nil {
		return fmt.Sprintf("Not verified: koffi is not installed in %s (`%s build %s` installs it), so the package could not be loaded here.", p.moduleDir, core.Name, shell(p.moduleDir)), nil
	}
	if err := p.scratchModule(scratch, p.m.ModuleName); err != nil {
		return "", err
	}
	if err := os.Symlink(koffi, filepath.Join(scratch, "node_modules")); err != nil {
		return "", err
	}
	for _, rel := range []string{"index.cjs", "binding.cjs", "native.cjs", "package.json", "fallback", "npm/" + p.hostPlatform.Key} {
		if err := copyTree(filepath.Join(p.out, filepath.FromSlash(rel)), filepath.Join(scratch, filepath.FromSlash(rel))); err != nil {
			return "", err
		}
	}
	return "", nil
}

// copyTree copies a file or a folder; a path that does not exist is skipped.
func copyTree(from, to string) error {
	info, err := os.Stat(from)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		return os.WriteFile(to, data, info.Mode().Perm())
	}
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		return copyTree(path, filepath.Join(to, rel))
	})
}
