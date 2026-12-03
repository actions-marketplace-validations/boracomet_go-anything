package build

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Setups.Register(core.LangSwift, swiftSetup{}) }

// swiftSetup makes the library findable by what swiftc links against it. The wrapper reaches the
// library through a C module map (swift/<Name>Native/module.modulemap) and the executable that
// links it records the library's install name; Go's c-shared library on macOS has the bare file
// name for it, which no runtime search path can resolve, so it is given `@rpath/<file>`, and the
// executables built with `-rpath build/` find it where `build` left it. (The reference copies the
// library into swift/ for the same reason: cargo's own folder is not stable.) The library is
// signed again afterwards: changing it breaks the signature, which arm64 refuses to load.
type swiftSetup struct{}

func (swiftSetup) AfterBuild(ctx context.Context, moduleDir string, m *core.Manifest) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	lib := Library(moduleDir, m)
	name := lib[strings.LastIndex(lib, "/")+1:]
	for _, args := range [][]string{
		{"install_name_tool", "-id", "@rpath/" + name, lib},
		{"codesign", "--force", "--sign", "-", lib},
	} {
		if out, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput(); err != nil {
			return &Error{Step: args[0] + " (the Swift wrapper finds the library through @rpath)", Output: fmt.Sprintf("%s\n%v", out, err)}
		}
	}
	return nil
}
