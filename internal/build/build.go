// Package build builds a port module: `go build -buildmode=c-shared` into `build/`, and for a
// TS/JS unit the koffi package its wrapper loads the library with (rust-anything's
// `harness::build`).
package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/process"
)

// Dir is the folder the shared library is built into, relative to the port module.
const Dir = "build"

// LibraryFile is the shared library's file name on this platform: libtextkit_go.dylib, .so, or
// textkit_go.dll.
func LibraryFile(m *core.Manifest) string {
	lib := codegen.LibName(m)
	if m.Kind == core.BridgeWasm {
		return lib + ".wasm"
	}
	switch runtime.GOOS {
	case "darwin":
		return "lib" + lib + ".dylib"
	case "windows":
		return lib + ".dll"
	}
	return "lib" + lib + ".so"
}

// Library is the built library's path in the port module.
func Library(moduleDir string, m *core.Manifest) string {
	return filepath.Join(moduleDir, Dir, LibraryFile(m))
}

// Error is a failed build: the tool's own output, as it printed it.
type Error struct {
	Step   string // "go build" or "npm install"
	Output string
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s failed:\n%s", e.Step, strings.TrimRight(e.Output, "\n"))
}

// Build builds the port module's shared library (or the WebAssembly module of a wasm bridge),
// and installs koffi for a TS/JS wrapper when it is missing. It returns the library's path.
func Build(ctx context.Context, moduleDir string) (string, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return "", err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return "", err
	}
	setup, err := Setups.For(m.Language, m, moduleDir)
	if err != nil {
		return "", err
	}
	out := Library(moduleDir, m)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-buildmode=c-shared", "-trimpath", "-o", out, ".")
	cmd.Dir = moduleDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=1", "GOWORK=off", "GOFLAGS=-mod=mod")
	if m.Kind == core.BridgeWasm {
		// A WASI reactor: -buildmode=c-shared on wasip1 exports _initialize and the
		// //go:wasmexport functions of main_wasip1.go; cgo is off, so main.go is left out.
		cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0", "GOWORK=off", "GOFLAGS=-mod=mod")
	}
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	// The library is dated when its build started: a source saved while go compiled is then newer
	// than the library, and diff refuses it instead of testing the version before the edit. A
	// library go hands out from its cache, or leaves as it was, is dated now, not like the file
	// it came from.
	started := time.Now()
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return "", process.StartError(cmd, err)
		}
		if output.Len() == 0 {
			return "", fmt.Errorf("go build: %w", err)
		}
		return "", &Error{Step: "go build", Output: output.String()}
	}
	if err := os.Chtimes(out, started, started); err != nil {
		return "", err
	}
	if err := setup.AfterBuild(ctx, moduleDir, m); err != nil {
		return "", err
	}
	return out, nil
}

// Setup is what a language's wrapper needs in the port module besides the library, installed
// after `go build` (TS/JS: the koffi package index.cjs loads the library with). A language
// registers one from an init function in its own file (python.go, ts.go), a no-op when the
// wrapper needs nothing (Python's ctypes is in the standard library).
type Setup interface {
	AfterBuild(ctx context.Context, moduleDir string, m *core.Manifest) error
}

// Setups are the registered languages' Setup parts.
var Setups = core.NewRegistry[Setup](core.StepBuild, nil)
