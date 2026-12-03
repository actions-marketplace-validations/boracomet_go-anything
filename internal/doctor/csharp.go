package doctor

import "github.com/boracomet/go-anything/internal/core"

func init() { registerTool(core.LangCSharp, &dotnetRuntime) }

// dotnetRuntime is `dotnet`, the .NET SDK: `record` and `diff` compile a driver with the unit's
// project sources by `dotnet build`, and the wrapper loads the Go library with P/Invoke.
var dotnetRuntime = runtimeSpec{
	name:    "dotnet",
	program: fixed("dotnet"),
	args:    []string{"--version"},
	minimum: Version{8, 0, 0},
	fix: [3]string{
		"brew install --cask dotnet-sdk",
		"winget install Microsoft.DotNet.SDK.8",
		"install the .NET SDK from https://dotnet.microsoft.com/download",
	},
}
