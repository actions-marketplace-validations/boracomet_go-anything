package doctor

import "github.com/boracomet/go-anything/internal/core"

func init() { registerTool(core.LangRuby, &rubyRuntime) }

// rubyRuntime runs Ruby originals and the Ruby wrapper (Fiddle ships with Ruby 3). macOS's system
// Ruby is 2.6: install a current one (rust-anything's `doctor.rs`).
var rubyRuntime = runtimeSpec{
	name:    "ruby",
	program: fixed("ruby"),
	args:    []string{"--version"},
	minimum: Version{3, 0, 0},
	fix: [3]string{
		"brew install ruby && export PATH=\"$(brew --prefix ruby)/bin:$PATH\"",
		"winget install RubyInstallerTeam.RubyWithDevKit.3.4",
		"sudo apt install ruby-full",
	},
}
