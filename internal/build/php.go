package build

import (
	"context"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangPHP, phpSetup{}) }

// phpSetup installs nothing: the wrapper (php/<name>.php) loads the library with PHP's FFI
// extension, which `doctor` checks for.
type phpSetup struct{}

func (phpSetup) AfterBuild(context.Context, string, *core.Manifest) error { return nil }
