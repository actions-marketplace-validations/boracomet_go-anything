package enable

import (
	"fmt"
	"path/filepath"

	"github.com/boracomet/go-anything/internal/core"
)

func init() {
	Switches.Refuse(core.LangRust, func(m *core.Manifest, dir string) string {
		return rustSwitch("`enable` switches TS/JS and Python ports in place", m, dir)
	})
}

// rustSwitch is how a Rust caller switches to the port: the wrapper crate is the original's API,
// so a dependency on it in place of the original is the switch (rust-anything has no in-place
// switch for its compiled source languages either).
func rustSwitch(head string, m *core.Manifest, dir string) string {
	pkg, path := "<crate>", filepath.Join(dir, "rust")
	if m != nil {
		pkg = m.ModuleName
		if dir == "" {
			path = filepath.Join(core.GoDir, m.ModuleName, "rust")
		}
	}
	return fmt.Sprintf("%s; a Rust caller switches by depending on the wrapper crate in place of the original, once `diff` passes: in its Cargo.toml, `<original> = { package = \"<original>-go\", path = %q }` (the crate of %s)", head, path, pkg)
}
