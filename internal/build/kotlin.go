package build

import (
	"context"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangKotlin, kotlinSetup{}) }

// kotlinSetup installs nothing: the wrapper loads the library with Java's Foreign Function &
// Memory API by its path (`-Dgo-anything.lib.<lib>=build/lib<lib>.dylib`), which needs no install
// name, no copy and nothing on the classpath.
type kotlinSetup struct{}

func (kotlinSetup) AfterBuild(context.Context, string, *core.Manifest) error { return nil }
