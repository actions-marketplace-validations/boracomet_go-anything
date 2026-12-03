package build

import (
	"context"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangPowerShell, powerShellSetup{}) }

// powerShellSetup installs nothing: the wrapper (ps/<name>.ps1) declares its P/Invoke methods
// with Reflection.Emit when it loads, which every PowerShell 7 has.
type powerShellSetup struct{}

func (powerShellSetup) AfterBuild(context.Context, string, *core.Manifest) error { return nil }
