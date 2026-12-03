package build

import (
	"context"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangCSharp, csharpSetup{}) }

// csharpSetup installs nothing: the wrapper (cs/<Name>.cs) loads the library with P/Invoke, which
// .NET has built in. The driver loads it from build/; an app finds it where it loads native
// libraries from (next to the app).
type csharpSetup struct{}

func (csharpSetup) AfterBuild(context.Context, string, *core.Manifest) error { return nil }
