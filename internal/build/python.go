package build

import (
	"context"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangPython, pythonSetup{}) }

// pythonSetup installs nothing: the wrapper loads the library with ctypes, which Python has.
type pythonSetup struct{}

func (pythonSetup) AfterBuild(context.Context, string, *core.Manifest) error { return nil }
