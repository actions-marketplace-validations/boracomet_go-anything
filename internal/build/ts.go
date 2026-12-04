package build

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangTS, tsSetup{}) }

// tsSetup installs the koffi package index.cjs loads the library with.
type tsSetup struct{}

func (tsSetup) AfterBuild(ctx context.Context, moduleDir string, m *core.Manifest) error {
	if m.Kind == core.BridgeWasm {
		return nil // index.cjs runs the WebAssembly module with Node alone
	}
	return ensureKoffi(ctx, moduleDir)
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
