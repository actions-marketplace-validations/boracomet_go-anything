package doctor

import "github.com/boracomet/go-anything/internal/core"

func init() { registerTool(core.LangRust, &rustRuntime) }

// rustRuntime is cargo, which builds the driver that records a Rust original and the wrapper
// crate its callers load; rustc comes with it. 1.77 is the oldest that reads the generated
// code (C string literals).
var rustRuntime = runtimeSpec{
	name:    "cargo",
	program: func(string) string { return "cargo" },
	args:    []string{"--version"},
	minimum: Version{1, 77, 0},
	fix: [3]string{
		"curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh",
		"winget install Rustlang.Rustup",
		"curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh",
	},
}
