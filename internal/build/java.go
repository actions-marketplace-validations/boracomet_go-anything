package build

import (
	"context"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangJava, javaSetup{}) }

// javaSetup installs nothing: the wrapper classes (java/) load the library with the FFM API,
// which the JDK ships (final since Java 22); `record` and `diff` compile them with javac.
type javaSetup struct{}

func (javaSetup) AfterBuild(context.Context, string, *core.Manifest) error { return nil }
