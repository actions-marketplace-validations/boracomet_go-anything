package build

import (
	"context"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangRust, rustSetup{}) }

// rustSetup installs nothing: the wrapper crate loads the library with dlopen when it is first
// called, and cargo builds it with the driver (internal/harness/rust.go) or with the callers.
type rustSetup struct{}

func (rustSetup) AfterBuild(context.Context, string, *core.Manifest) error { return nil }
