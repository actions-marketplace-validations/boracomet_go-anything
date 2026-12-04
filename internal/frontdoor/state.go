// Package frontdoor is rust-anything's `front_door.rs` and `front_door_http.rs` with Go for
// Rust: `app front-door` scaffolds `<repo>/go/app`, a Go program that owns a CLI's or a
// server's entry point and hands every command (or request) no unit answers yet to the
// original, and `app wire` hands a gated unit's commands (or routes) to its port behind a kill
// switch, `GO_ANYTHING_UNIT_<NAME>=original`.
//
// What changes with Go: the generated program needs nothing outside the standard library (the
// reference's clap parser is a small matcher in `cli/cli.go`, its axum server is net/http), a
// unit is a port module required with a `replace` directive instead of a path dependency, and
// each unit's glue is a package of its own, `units/<unit>/`, so a helper file written beside it
// survives every rewrite of `units/units.go`. A library (`--library`, or a repository with no main
// and no server) gets a module for its public API, unit by unit (library.go).
package frontdoor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

const (
	// AppDir is the front door, relative to the repository.
	AppDir = core.GoDir + "/app"
	// StateFile is what the front door routes and which units are wired to it.
	StateFile = core.ManifestFile
	// KillSwitchPrefix starts the variable that sends a wired unit back to the original.
	KillSwitchPrefix = "GO_ANYTHING_UNIT_"
	// RepoEnv is read at build time: the repository the original runs from.
	RepoEnv = "GO_ANYTHING_REPO"
	// ModeEnv set to `old` sends every command to the original.
	ModeEnv = "GO_ANYTHING_MODE"
	schema  = "go-anything/front-door@1"
	// glueMarker is in the stub `wire` writes, until someone writes the glue.
	glueMarker = `panic(fmt.Sprintf("go-anything: glue for`
	binDir     = "bin"
)

// Kind is what the front door stands in front of.
type Kind string

const (
	CLI  Kind = "cli"
	HTTP Kind = "http"
)

// State is `go/app/go-anything.json`: the commands the front door routes and the units wired
// to them.
type State struct {
	Schema   string      `json:"schema"`
	Name     string      `json:"name"`
	Commands []string    `json:"commands"`
	Units    []WiredUnit `json:"units"`
	Lifted   bool        `json:"lifted,omitempty"`
	// Kind is empty for a CLI, as the reference leaves it out.
	Kind Kind `json:"kind,omitempty"`
	// Routes are a server's recorded requests, as `METHOD /path`, to choose routes from.
	Routes []string `json:"routes,omitempty"`
	// API is a library's public API, unit by unit.
	API []APIUnit `json:"api,omitempty"`
	// Module is the Go module path of the front door (`go/app/go.mod`).
	Module string `json:"module"`
	// Binary is the program `go build` writes in `go/app/bin/`.
	Binary string `json:"binary"`
}

// WiredUnit is one unit the front door hands commands or routes to.
type WiredUnit struct {
	Name string `json:"name"`
	// Module is the port module's Go module path (`textkit_go`); Path its folder, relative to
	// the front door.
	Module   string   `json:"module"`
	Path     string   `json:"path"`
	Commands []string `json:"commands"`
	Routes   []string `json:"routes,omitempty"`
	Switch   string   `json:"switch"`
	// Unit is, for a library, the unit id the module ports.
	Unit string `json:"unit,omitempty"`
	// Kept are, for a library, the exports that stay in the original language.
	Kept []string `json:"kept,omitempty"`
}

func (s *State) isHTTP() bool { return s.Kind == HTTP }

// LoadState reads the front door's state.
func LoadState(repo string) (*State, error) {
	path := filepath.Join(repo, filepath.FromSlash(AppDir), StateFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("reading %s: run `%s app front-door` first", path, core.Name)
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	s := &State{}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return s, nil
}

func (s *State) save(repo string) error {
	return s.saveIn(filepath.Join(repo, filepath.FromSlash(AppDir)))
}

func (s *State) saveIn(appDir string) error {
	path := filepath.Join(appDir, StateFile)
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// packageName is the binary's name: lower case, letters, digits, `-` and `_`.
// moduleName is the front door's module path: the binary's name, unless the go command reserves
// that name as a package pattern (`go build tool` means the toolchain's tools, not a module
// named tool); then it gets a first path element of its own and keeps the name last.
func moduleName(binary string) string {
	switch binary {
	case "all", "cmd", "std", "tool", "work":
		return "frontdoor/" + binary
	}
	return binary
}

func packageName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + 'a' - 'A')
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" || out[0] >= '0' && out[0] <= '9' {
		out = strings.TrimRight("app-"+out, "-")
	}
	return out
}

// goKeywords and the names the generated units package imports: a glue package must not take
// one of them.
var reserved = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true, "default": true,
	"defer": true, "else": true, "fallthrough": true, "for": true, "func": true, "go": true,
	"goto": true, "if": true, "import": true, "interface": true, "map": true, "package": true,
	"range": true, "return": true, "select": true, "struct": true, "switch": true, "type": true,
	"var": true, "cli": true, "os": true, "original": true, "http": true, "strings": true,
	"fmt": true, "url": true, "units": true, "main": true,
}

// ident is a unit's name as a Go package name.
func ident(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + 'a' - 'A')
		default:
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" || out[0] >= '0' && out[0] <= '9' || reserved[out] {
		out = "unit_" + out
	}
	return out
}

// unitName is the unit a port module stands for: `textkit_go` and `textkit-go` are `textkit`.
func unitName(module string) string {
	for _, suffix := range []string{core.ModuleSuffix, "_go"} {
		if s, ok := strings.CutSuffix(module, suffix); ok && s != "" {
			return s
		}
	}
	return module
}

// KillSwitch is `GO_ANYTHING_UNIT_<NAME>`, the variable that sends a unit back to the original.
func KillSwitch(module string) string {
	return KillSwitchPrefix + strings.ToUpper(strings.TrimPrefix(ident(unitName(module)), "unit_"))
}

// isStub says the glue file still holds the stub `wire` wrote, however gofmt wrapped it.
func isStub(glue string) bool {
	squash := func(s string) string { return strings.Join(strings.Fields(s), "") }
	return strings.Contains(squash(glue), squash(glueMarker))
}

// isWord is a subcommand-like argument: a letter, then letters, digits, `-` and `_`.
func isWord(arg string) bool {
	if arg == "" || !(arg[0] >= 'a' && arg[0] <= 'z' || arg[0] >= 'A' && arg[0] <= 'Z') {
		return false
	}
	for _, r := range arg {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
