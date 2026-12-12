package cli

import "runtime/debug"

// A release build sets Version with -ldflags. `go install ...@v0.3.0` does not, so without this
// it reported 0.0.0-dev; take the module version the go command recorded instead.
func init() {
	if Version != "0.0.0-dev" {
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := moduleVersion(info.Main.Version); v != "" {
			Version = v
		}
	}
}

// moduleVersion turns a module version as the go command records it ("v0.3.0") into the form
// releases use ("0.3.0"). A local build records "(devel)" or nothing: that gives "".
func moduleVersion(v string) string {
	if v == "" || v == "(devel)" || v[0] != 'v' {
		return ""
	}
	return v[1:]
}
