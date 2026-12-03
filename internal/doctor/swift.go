package doctor

import "github.com/boracomet/go-anything/internal/core"

func init() { registerTool(core.LangSwift, &swiftRuntime) }

// swiftRuntime is `swiftc`, which compiles the driver `record` and `diff` run a Swift unit
// through.
var swiftRuntime = runtimeSpec{
	name:    "swiftc",
	program: fixed("swiftc"),
	args:    []string{"--version"},
	minimum: Version{5, 9, 0},
	fix: [3]string{
		"xcode-select --install",
		"winget install Swift.Toolchain",
		"install Swift 5.9+ from https://www.swift.org/install",
	},
}
