package build

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangC, cSetup{}) }

// cSetup builds the C library a C caller links against in place of the original
// (codegen/c.go): the Go side again as a c-archive, linked with the generated C bridge into
// build/lib<unit>.dylib (.so on Linux), with build/<unit>.h beside it. One self-contained library:
// a C caller needs nothing else.
type cSetup struct{}

// CLibrary is the path of the C library of a C port module.
func CLibrary(moduleDir string, m *core.Manifest) string {
	ext := ".so"
	if runtime.GOOS == "darwin" {
		ext = ".dylib"
	}
	return filepath.Join(moduleDir, Dir, "lib"+codegen.CUnit(m)+ext)
}

func (cSetup) AfterBuild(ctx context.Context, moduleDir string, m *core.Manifest) error {
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return err
	}
	files, err := codegen.CBridge(m, root)
	if err != nil {
		return err
	}
	dir := filepath.Join(moduleDir, Dir)
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	archive := filepath.Join(dir, "lib"+codegen.LibName(m)+".a")
	if err := run(ctx, moduleDir, "go build -buildmode=c-archive", "go", "build", "-buildmode=c-archive", "-trimpath", "-o", archive, "."); err != nil {
		return err
	}
	cc := os.Getenv("CC")
	if cc == "" {
		cc = "cc"
	}
	args := []string{"-shared", "-fPIC", "-O1", "-o", CLibrary(moduleDir, m), filepath.Join(dir, codegen.CBridgeFile), archive}
	if runtime.GOOS == "darwin" {
		args = append(args, "-framework", "CoreFoundation", "-framework", "Security", "-lresolv")
	} else {
		args = append(args, "-lpthread", "-ldl", "-lm")
	}
	return run(ctx, moduleDir, "cc (the C bridge)", cc, args...)
}

func run(ctx context.Context, dir, step, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return &Error{Step: step, Output: fmt.Sprintf("%s%v", out.String(), err)}
	}
	return nil
}
