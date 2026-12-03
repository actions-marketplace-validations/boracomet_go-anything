package doctor

import "github.com/boracomet/go-anything/internal/core"

func init() { registerTool(core.LangKotlin, &kotlinRuntime) }

// kotlinRuntime is `kotlinc`, which compiles the driver `record` and `diff` run a Kotlin unit
// through (rust-anything's doctor has it with no minimum). The driver then runs on `java`, which
// must be 22 or newer for the Foreign Function & Memory API the wrapper loads the Go library with;
// kotlinc runs on that same JDK.
var kotlinRuntime = runtimeSpec{
	name:    "kotlinc",
	program: fixed("kotlinc"),
	args:    []string{"-version"},
	minimum: Version{1, 9, 0},
	fix: [3]string{
		"brew install kotlin",
		"winget install JetBrains.Kotlin",
		"sdk install kotlin",
	},
}
