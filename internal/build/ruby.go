package build

import (
	"context"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangRuby, rubySetup{}) }

// rubySetup installs nothing: the wrapper loads the library with Fiddle, which Ruby ships.
type rubySetup struct{}

func (rubySetup) AfterBuild(context.Context, string, *core.Manifest) error { return nil }
