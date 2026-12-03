package doctor

import "github.com/boracomet/go-anything/internal/core"

func init() { registerTool(core.LangTS, &nodeRuntime) }

var nodeRuntime = runtimeSpec{
	name:    "node",
	program: fixed("node"),
	args:    []string{"--version"},
	minimum: Version{22, 6, 0},
	fix: [3]string{
		"brew install node@24 && export PATH=\"$(brew --prefix node@24)/bin:$PATH\"",
		"winget install OpenJS.NodeJS",
		"fnm install 24 && fnm default 24",
	},
}
