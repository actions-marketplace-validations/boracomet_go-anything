package build

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
)

func TestACompileErrorIsReportedAsTheCompilerPrintsIt(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil || testing.Short() {
		t.Skip("builds a port module")
	}
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "m.py"), []byte("def f(n: int) -> int:\n    return n\n"), 0o644)
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "m.py"}, &core.UnitExports{Exports: []core.Export{
		{Name: "f", File: "m.py", Line: 1, Returns: "int", Params: []core.Param{{Name: "n", TSType: "int"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	// The stubs build as they are.
	lib, err := Build(context.Background(), out.ModuleDir)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(lib) != LibraryFile(out.Manifest) {
		t.Fatal(lib)
	}
	os.WriteFile(filepath.Join(out.ModuleDir, core.PortFile), []byte("package port\n\nfunc F(n int64) (int64, error) {\n\treturn n + undefinedName, nil\n}\n"), 0o644)
	_, err = Build(context.Background(), out.ModuleDir)
	var be *Error
	if !errors.As(err, &be) || be.Step != "go build" || !strings.Contains(be.Output, "undefined: undefinedName") || !strings.Contains(be.Output, "port.go:4") {
		t.Fatalf("%v", err)
	}
}
