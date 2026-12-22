package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Lang is a source language: the one the original is written in. The target is always Go.
type Lang string

const (
	LangTS         Lang = "ts" // TypeScript and JavaScript
	LangPython     Lang = "python"
	LangRuby       Lang = "ruby"
	LangJava       Lang = "java"
	LangC          Lang = "c"
	LangPHP        Lang = "php"
	LangCSharp     Lang = "csharp"
	LangKotlin     Lang = "kotlin"
	LangPowerShell Lang = "powershell"
	LangSwift      Lang = "swift"
	LangRust       Lang = "rust" // where rust-anything has Go as a source, go-anything has Rust
)

// DisplayName is the language as documentation writes it.
func (l Lang) DisplayName() string {
	switch l {
	case LangTS:
		return "TypeScript/JavaScript"
	case LangPython:
		return "Python"
	case LangRuby:
		return "Ruby"
	case LangJava:
		return "Java"
	case LangC:
		return "C"
	case LangPHP:
		return "PHP"
	case LangCSharp:
		return "C#"
	case LangKotlin:
		return "Kotlin"
	case LangPowerShell:
		return "PowerShell"
	case LangSwift:
		return "Swift"
	case LangRust:
		return "Rust"
	}
	return string(l)
}

// ShortName is the language as a short list writes it: "TS/JS" for TypeScript/JavaScript, the
// display name for the others.
func (l Lang) ShortName() string {
	if l == LangTS {
		return "TS/JS"
	}
	return l.DisplayName()
}

// BridgeKind is how the original's runtime loads the Go port.
type BridgeKind string

const (
	// BridgeCShared is a C shared library (`-buildmode=c-shared`) loaded through the source
	// language's FFI: ctypes in Python, koffi in Node, Fiddle in Ruby. The default everywhere.
	BridgeCShared BridgeKind = "cshared"
	// BridgeWasm is a WASI module (`GOOS=wasip1 GOARCH=wasm`) for portable TS/JS units, where
	// rust-anything uses wasm-bindgen. Planned, not in the first milestone.
	BridgeWasm BridgeKind = "wasm"
)

// Param is one parameter of an export. Types are written in the TS-like dialect every language
// plugin maps into (`string`, `number`, `int`, `boolean`, `T[]`, `Record<string, T>`,
// `T | undefined`, object literals), as in rust-anything: the planner, the generators and the
// stubs all read one dialect whatever the source language is.
type Param struct {
	Name        string `json:"name"`
	TSType      string `json:"ts_type"`
	Optional    bool   `json:"optional"`
	Rest        bool   `json:"rest"`
	Default     string `json:"default,omitempty"`      // the default as the source spells it
	KeywordOnly bool   `json:"keyword_only,omitempty"` // Python and Ruby
	// PositionalOnly is a Python parameter before `/`: a call cannot name it.
	PositionalOnly bool `json:"positional_only,omitempty"`
	// Typed is set by `refresh` when the port took a `Record<string, T>` parameter as a typed
	// `*goany.Map[T]`: the wire then decodes the argument into the map and refuses a value of
	// another shape by the parameter's name. Without it such a parameter is a goany.Value, as
	// `bridge` writes it.
	Typed bool `json:"typed,omitempty"`
}

// Export is a function of the unit that crosses the bridge.
type Export struct {
	Name           string   `json:"name"`
	File           string   `json:"file"` // relative to Manifest.Root
	Line           int      `json:"line"`
	Params         []Param  `json:"params"`
	Returns        string   `json:"returns"`
	IsAsync        bool     `json:"is_async"`
	IsGenerator    bool     `json:"is_generator"`
	TypeParams     []string `json:"type_params"`
	UsesInstanceof bool     `json:"uses_instanceof"`
	// Mutates names the parameters the body changes in place (TS/JS and Python): the port takes
	// them by pointer and `record` keeps their value after the call.
	Mutates []string `json:"mutates,omitempty"`
	// Prints is set when the body writes to standard output: the port takes `stdout
	// *strings.Builder` and `record` keeps what was printed.
	Prints bool `json:"prints,omitempty"`
	// WholeModule is set for the function a CommonJS file is (`module.exports = f`): its name is
	// `default`, and the wrapper is that function, with the other exports as its properties.
	WholeModule bool `json:"whole_module,omitempty"`
}

// Class is a class of the unit whose objects live in Go once ported.
type Class struct {
	Name        string   `json:"name"`
	File        string   `json:"file"`
	Line        int      `json:"line"`
	Constructor []Param  `json:"constructor"`
	Methods     []Export `json:"methods"`
	Blocker     *string  `json:"blocker"` // why the class stays in the original, when it does
}

// Kept is an export that stays in the original, with the reason `bridge` gives for it
// (rust-anything's `js_only`).
type Kept struct {
	Name   string `json:"name"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// Batch is a `--batch function:param` class: many `param` values kept in Go, one call.
type Batch struct {
	Function string `json:"function"`
	Param    string `json:"param"`
	// Index is the port's own index type for this batch (`FuzzyScoreIndex`), which prepares the
	// items once, when port/port.go defines one: `bridge` and `refresh` read it from there.
	Index string `json:"index,omitempty"`
	// IndexRanks says that index has its own Rank.
	IndexRanks bool `json:"index_ranks,omitempty"`
}

// Manifest is go-anything.json, written by `bridge` and read by every later step.
type Manifest struct {
	Schema     string     `json:"schema"`
	Root       string     `json:"root"` // the original's repository, relative to the port module
	Unit       string     `json:"unit"` // unit id from `analyze`, or a source file
	Language   Lang       `json:"language"`
	Kind       BridgeKind `json:"kind"`
	ModuleName string     `json:"module_name"` // e.g. `textkit-go`
	Exports    []Export   `json:"exports"`
	Classes    []Class    `json:"classes"`
	Kept       []Kept     `json:"kept"`
	Batches    []Batch    `json:"batches"`

	// Saved comparison settings, set by `record` and read by `diff` and `gate`.
	FloatTolerance float64 `json:"float_tolerance,omitempty"`
	IgnoreKeyOrder bool    `json:"ignore_key_order,omitempty"`
	Messages       bool    `json:"messages,omitempty"` // compare error messages, not only classes
	PinClock       bool    `json:"pin_clock,omitempty"`

	// EndState is what the bindings are for once the port is done (`bridge --end-state`):
	// `replace`, `bindings` or `scaffold`; none when not given.
	EndState string `json:"end_state,omitempty"`
}

// EndStates are the end states `bridge --end-state` takes (rust-anything's `bridge::EndState`).
var EndStates = []string{"replace", "bindings", "scaffold"}

// ReadManifest loads go-anything.json from a port module.
func ReadManifest(moduleDir string) (*Manifest, error) {
	path := filepath.Join(moduleDir, ManifestFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s (run `%s bridge` first): %w", path, Name, err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if m.Schema != ManifestSchema {
		return nil, fmt.Errorf("%s: schema %q, this %s reads %q", path, m.Schema, Name, ManifestSchema)
	}
	return &m, nil
}

// Write saves the manifest into a port module, indented, with a trailing newline.
func (m *Manifest) Write(moduleDir string) error {
	if m.Schema == "" {
		m.Schema = ManifestSchema
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	// A new file renamed over the old one: a reader of the old file still reads all of it, and a
	// crash leaves one manifest or the other, never half of one (rust-anything's `write_atomic`).
	tmp, err := os.CreateTemp(moduleDir, "."+ManifestFile+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(moduleDir, ManifestFile))
}

// OriginalRoot is the original's repository as an absolute path. Root is relative to the module
// folder when the module is inside the repository, and absolute when it is outside it.
func (m *Manifest) OriginalRoot(moduleDir string) (string, error) {
	if filepath.IsAbs(filepath.FromSlash(m.Root)) {
		return filepath.Clean(filepath.FromSlash(m.Root)), nil
	}
	return filepath.Abs(filepath.Join(moduleDir, m.Root))
}
