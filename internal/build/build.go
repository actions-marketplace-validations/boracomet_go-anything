// Package build builds a port module: `go build -buildmode=c-shared` into `build/`, and for a
// TS/JS unit the koffi package its wrapper loads the library with (rust-anything's
// `harness::build`).
package build

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

// Dir is the folder the shared library is built into, relative to the port module.
const Dir = "build"

// LibraryFile is the shared library's file name on this platform: libtextkit_go.dylib, .so, or
// textkit_go.dll.
func LibraryFile(m *core.Manifest) string {
	lib := codegen.LibName(m)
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

// Build builds the port module's shared library, and installs koffi for a TS/JS wrapper when
// it is missing. It returns the library's path.
func Build(ctx context.Context, moduleDir string) (string, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return "", err
	}
	m, err := core.ReadManifest(moduleDir)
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
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Run(); err != nil {
		if output.Len() == 0 {
			return "", fmt.Errorf("go build: %w", err)
		}
		return "", &Error{Step: "go build", Output: output.String()}
	}
	if m.Language == core.LangTS {
		if err := ensureKoffi(ctx, moduleDir); err != nil {
			return "", err
		}
	}
	return out, nil
}

// ensureKoffi installs the wrapper's koffi into the port module when it is not there.
func ensureKoffi(ctx context.Context, moduleDir string) error {
	if _, err := os.Stat(filepath.Join(moduleDir, "node_modules", "koffi", "package.json")); err == nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(moduleDir, "package.json")); err != nil {
		return fmt.Errorf("no package.json in %s: run `%s bridge --force` to write it again", moduleDir, core.Name)
	}
	cmd := exec.CommandContext(ctx, "npm", "install", "--no-audit", "--no-fund", "--loglevel=error")
	cmd.Dir = moduleDir
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Run(); err != nil {
		return &Error{Step: "npm install (koffi " + codegen.KoffiVersion + ", which index.cjs loads the library with)", Output: output.String() + err.Error()}
	}
	return nil
}
