package doctor

import "github.com/boracomet/go-anything/internal/core"

func init() { registerTool(core.LangPHP, &phpRuntime) }

// phpRuntime is `php`: the wrapper loads the Go library with the FFI extension (`php -m` lists
// it), which is on by default for the CLI; `record` and `diff` pass `-d ffi.enable=1`.
var phpRuntime = runtimeSpec{
	name:    "php",
	program: fixed("php"),
	args:    []string{"--version"},
	minimum: Version{8, 1, 0},
	fix: [3]string{
		"brew install php",
		"winget install PHP.PHP.8.4",
		"sudo apt install php-cli php-ffi",
	},
}
