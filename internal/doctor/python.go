package doctor

import "github.com/boracomet/go-anything/internal/core"

func init() { registerTool(core.LangPython, &pythonRuntime) }

var pythonRuntime = runtimeSpec{
	name: "python3",
	program: func(goos string) string {
		if goos == "windows" {
			return "python"
		}
		return "python3"
	},
	args:    []string{"--version"},
	minimum: Version{3, 9, 0},
	fix: [3]string{
		"brew install python@3.13 && export PATH=\"$(brew --prefix python@3.13)/libexec/bin:$PATH\"",
		"winget install Python.Python.3.13",
		"sudo apt install python3",
	},
}
