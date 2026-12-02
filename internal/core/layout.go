// Package core holds the contracts the workstreams share: names on disk, the bridge manifest,
// the recorded case, and the interfaces one area calls another through.
//
// Nothing here does work. A package that needs another area's behavior takes it through an
// interface declared here, so areas can be written and tested apart. Change this package only
// when a contract has to change, and say so in the pull request: every area reads it.
package core

// Name is the tool's name: the binary, the MCP server and the skill.
const Name = "go-anything"

// What `bridge` makes for one unit is a "port module": a Go module of its own inside the
// original's repository. rust-anything calls the same thing a crate.
const (
	// GoDir is the folder in the original's repository that holds everything go-anything
	// generates: `<repo>/go/<unit>-go/` per port module, `<repo>/go/app` for a front door.
	GoDir = "go"
	// ModuleSuffix ends a port module's default name: `textkit` becomes `textkit-go`.
	ModuleSuffix = "-go"

	// ManifestFile describes the port module: what was bridged, from where, and how.
	ManifestFile = "go-anything.json"
	// ManifestSchema is the manifest's `schema` field.
	ManifestSchema = "go-anything/bridge@1"

	// PortDir is the pure-Go package the port lives in, relative to the port module. It is the
	// only code a person or an agent writes; everything else in the module is generated.
	PortDir = "port"
	// PortFile holds the stubs `bridge` writes and the port replaces.
	PortFile = "port/port.go"
	// StubMarker is the panic message of a function not ported yet. `bridge` writes
	// `panic("go-anything: not ported: <name>")` and `gate` refuses a port that still holds it.
	StubMarker = "go-anything: not ported"
	// InfallibleMarker lets a `panic` stand where the original returns an error:
	// `// INFALLIBLE: <why>` on the line above it.
	InfallibleMarker = "// INFALLIBLE:"

	// CasesFile is the recording: one Case per line.
	CasesFile = "cases.jsonl"
	// RecordedFromFile says what the recording was made from (hashes of the original and of the
	// cases), so `gate` can tell a stale or altered recording. A missing file fails closed.
	RecordedFromFile = "recorded-from.json"
	// KnownDiffsFile lists differences a person accepted, one per line.
	KnownDiffsFile = "known-diffs.jsonl"
	// PinnedFile holds the pinned clock and random numbers of `record --pin-clock`.
	PinnedFile = "pinned.json"

	// AuditFile is the append-only log of every switch and gate, relative to the repository.
	AuditFile = "go/audit.jsonl"
	// RulesFile keeps the behavior a person corrected, relative to the repository.
	RulesFile = "go/RULES.md"
)

// Environment variables. They mirror rust-anything's RUST_ANYTHING_* one for one.
const (
	// EnvMode is `old`, `shadow` or `new`: which side answers.
	EnvMode = "GO_ANYTHING_MODE"
	// EnvUnitPrefix + NAME = `original` sends one unit back to the original for one run.
	EnvUnitPrefix = "GO_ANYTHING_UNIT_"
	// EnvSeed and EnvCases are set for a `fuzz --generator` command.
	EnvSeed  = "GO_ANYTHING_SEED"
	EnvCases = "GO_ANYTHING_CASES"
)

// The one C ABI every source language loads. A port module builds with
// `go build -buildmode=c-shared` and exports exactly these two symbols; the request and the
// answer are the JSON wire of docs/wire.md.
const (
	// ABICall is `char* GoAnythingCall(const char* request, size_t len, size_t* out_len)`.
	ABICall = "GoAnythingCall"
	// ABIFree is `void GoAnythingFree(char* answer)`.
	ABIFree = "GoAnythingFree"
)
