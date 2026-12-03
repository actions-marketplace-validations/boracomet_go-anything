package build

import (
	"context"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangC, cSetup{}) }

// cSetup installs nothing: the C bridge (c_bridge.c) is compiled into the shared library by
// cgo in `go build`, and a C caller links against that library directly.
type cSetup struct{}

func (cSetup) AfterBuild(context.Context, string, *core.Manifest) error { return nil }
