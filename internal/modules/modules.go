// Package modules is the counterpart of rust-anything's `crates.rs` with `crates.toml`: the
// libraries a source language's code imports and the Go package that replaces each (a standard
// library package where there is one, else a module), from a data table: adding a mapping is a
// few lines in `modules.toml`, not code.
package modules

// Fit says how well a Go package covers what the original's library does.
type Fit string

const (
	// Good: a maintained package (or the standard library) does the same job.
	Good Fit = "good"
	// Partial: a package covers the common case; some behavior needs checking or extra work.
	Partial Fit = "partial"
	// None: no Go equivalent; keep this part in the original or call it across the bridge.
	None Fit = "none"
)

// Match is the Go counterpart of a dependency of the original.
type Match struct {
	// Go names the standard library package or the module (comma separated when several):
	// `encoding/json`, `github.com/dlclark/regexp2`. It is empty when Fit is None.
	Go   string `json:"go"`
	Fit  Fit    `json:"fit"`
	Note string `json:"note"`
	// Row is the table row that matched, within its language: two names with the same row are
	// one library spelled two ways (`yaml` and `PyYAML`).
	Row int `json:"-"`
	// Tooling marks test, build or lint tooling, not part of the running app.
	Tooling bool `json:"-"`
}
