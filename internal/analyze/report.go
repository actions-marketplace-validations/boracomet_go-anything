// Package analyze builds the migration plan: units, their dependency graph, port order and
// readiness. It is the counterpart of rust-anything's `analyze.rs` and the plan rendering of
// `report.rs`.
//
// A unit is the smallest thing we suggest porting at once: a folder of source files, or a
// single file that sits directly in a package's source root.
package analyze

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/risks"
)

// Schema is the version of the JSON output. Bump on any breaking change to its shape.
const Schema = "go-anything/analyze@1"

// Status says what to do with a unit.
type Status string

const (
	// Ready is good to port now.
	Ready Status = "ready"
	// Caution is portable, with risks to handle first.
	Caution Status = "caution"
	// Blocked depends on something with no Go equivalent, or on dynamic code.
	Blocked Status = "blocked"
	// Keep is UI or editor code: stays in the original language.
	Keep Status = "keep"
)

// Label is the status as plans print it.
func (s Status) Label() string { return string(s) }

// Bridge is how a unit reaches Go once ported: rust-anything's napi-rs / PyO3 / wasm-bindgen
// become the one C shared library, or a WASI module for portable TS/JS (planned).
type Bridge string

const (
	BridgeCShared Bridge = "cshared"
	BridgeWasm    Bridge = "wasm"
	// BridgeKeep keeps the unit in the original language (named for JS, the first language;
	// it applies to all, and `--json` keeps the reference's spelling).
	BridgeKeep Bridge = "keep-in-js"
)

// Label is the bridge as plans print it.
func (b Bridge) Label() string {
	switch b {
	case BridgeCShared:
		return "C shared library"
	case BridgeWasm:
		return "WASI module"
	}
	return "keep"
}

func bridgeOf(k core.BridgeKind) Bridge {
	if k == core.BridgeWasm {
		return BridgeWasm
	}
	return BridgeCShared
}

// Report is the plan.
type Report struct {
	Schema       string             `json:"schema"`
	Language     core.Lang          `json:"language"`
	Summary      Summary            `json:"summary"`
	Packages     []PackageReport    `json:"packages"`
	Units        []UnitReport       `json:"units"`
	StartHere    []string           `json:"start_here"`
	Dependencies []DependencyReport `json:"dependencies"`
	// WholeApp is set by `analyze --whole-app`: entry points, every dependency, pieces and
	// decisions.
	WholeApp *WholeApp `json:"whole_app,omitempty"`
	// Scope is set when `--package`, `--include` or `--exclude` narrowed the plan: what it
	// covers and what it left out.
	Scope *ScopeReport `json:"scope,omitempty"`
	// Warnings are problems with the input itself, such as every source file being excluded by
	// ignore rules.
	Warnings []string `json:"warnings,omitempty"`

	// langName and registry are what the plan's prose says about the language.
	langName string
	registry string
}

// Summary counts what was found.
type Summary struct {
	Packages    int `json:"packages"`
	SourceFiles int `json:"source_files"`
	TestFiles   int `json:"test_files"`
	UIFiles     int `json:"ui_files"`
	LOC         int `json:"loc"`
	Units       int `json:"units"`
	Ready       int `json:"ready"`
	Caution     int `json:"caution"`
	Blocked     int `json:"blocked"`
	Keep        int `json:"keep"`
	ParseErrors int `json:"parse_errors"`
}

// PackageReport is one package of the workspace.
type PackageReport struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
	// Order is the position in dependency order: packages come after the workspace packages
	// they use.
	Order int `json:"order"`
	// Runtime is `node` when any of its code uses the host runtime's APIs, else `portable`.
	Runtime       string   `json:"runtime"`
	WorkspaceDeps []string `json:"workspace_deps"`
	TestFiles     int      `json:"test_files"`
	Units         []string `json:"units"`
}

// Float is a float64 that JSON prints the way serde does: whole numbers keep a `.0`.
type Float float64

// MarshalJSON implements json.Marshaler.
func (f Float) MarshalJSON() ([]byte, error) {
	s := strconv.FormatFloat(float64(f), 'f', -1, 64)
	if !strings.ContainsAny(s, ".eE") {
		s += ".0"
	}
	return []byte(s), nil
}

// UnitReport is the plan for one unit.
type UnitReport struct {
	ID      string   `json:"id"`
	Package string   `json:"package"`
	Files   []string `json:"files"`
	LOC     int      `json:"loc"`
	// Wave is the port order inside the repo: a unit's dependencies are in earlier waves.
	Wave int `json:"wave"`
	// Readiness is 0-100: how safe and easy a port looks from the code alone.
	Readiness     uint            `json:"readiness"`
	Status        Status          `json:"status"`
	Bridge        Bridge          `json:"bridge"`
	Platforms     []lang.Platform `json:"platforms"`
	Risks         []RiskReport    `json:"risks"`
	InternalDeps  []string        `json:"internal_deps"`
	WorkspaceDeps []string        `json:"workspace_deps"`
	ExternalDeps  []string        `json:"external_deps"`
	// DirectTests counts the test files that import this unit directly.
	DirectTests int `json:"direct_tests"`
	// FanIn counts the units that import this one.
	FanIn int `json:"fan_in"`
	// Density is loops and string-offset operations per 100 lines: a rough hint of
	// compute-heavy code.
	Density Float `json:"density"`
	// Priority is 0-100: readiness balanced with value (compute-heavy, tested, big enough to
	// matter). `start_here` is ordered by it.
	Priority uint `json:"priority"`
	// Exports counts exported functions and classes, Bridgeable how many of them can cross a
	// bridge unchanged.
	Exports    int `json:"exports"`
	Bridgeable int `json:"bridgeable"`
	// ParseErrors counts files of the unit with a syntax error, or that are not valid UTF-8:
	// the export list may be missing functions that follow the error, so `bridge` refuses it
	// without `--force`.
	ParseErrors int `json:"parse_errors"`
	// ParseErrorFiles says which of the unit's files those are, so bridging one file of the unit
	// is judged by that file alone.
	ParseErrorFiles []string `json:"parse_error_files,omitempty"`
	Notes           []string `json:"notes"`
	// Reasons are the notes that explain Status when it is blocked or keep.
	Reasons []string `json:"-"`
}

// RiskReport is one risk of a unit.
type RiskReport struct {
	Risk     risks.Risk     `json:"risk"`
	Severity risks.Severity `json:"severity"`
	Count    int            `json:"count"`
	// Samples are the `path:line` of the first occurrences.
	Samples []string `json:"samples"`
}

// DependencyReport is a third-party dependency and its Go counterpart.
type DependencyReport struct {
	Name   string  `json:"name"`
	UsedBy int     `json:"used_by"`
	Go     *string `json:"go"`
	// Fit is `good`, `partial`, `none`, or `unknown` when the table has no entry.
	Fit  string `json:"fit"`
	Note string `json:"note"`
}

// JSON renders the report as `--json` prints it: indented by two spaces, with a trailing
// newline, and without HTML escaping.
func (r *Report) JSON() ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func depFit(m modules.Match, ok bool) string {
	if !ok {
		return "unknown"
	}
	return string(m.Fit)
}
