package frontdoor_test

// rust-anything's tests/library.rs, the part about the front door of a library: the public API
// is read in every source language, the replay is 0/0 cases with every export falling back, and
// the lift is refused while no unit is wired. (The reference's other tests there wire a unit of a
// library and lift it, which go-anything does not build yet.)

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/frontdoor"
	"github.com/boracomet/go-anything/internal/lift"
)

// the_public_api_is_found_in_every_language. The reference's `go` case has no counterpart: Go is
// the target language here, not a source language.
func TestParityThePublicAPIIsFoundInEveryLanguage(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the front door")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	cases := []struct{ fixture, export string }{
		{"analyze/lib/ts", "shout"},
		{"analyze/python", "slugify"},
		{"c", "count_words"},
		{"ruby", "slugify"},
		{"java", "slugify"},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			repo := filepath.Join(root, "repo")
			if err := app.CopyTree(filepath.Join("..", "..", "testdata", "fixtures", filepath.FromSlash(c.fixture)), repo); err != nil {
				t.Fatal(err)
			}
			out, err := frontdoor.FrontDoor(frontdoor.Options{Repo: repo, Library: true, Check: true})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(out.API, func(a frontdoor.APIUnit) bool { return slices.Contains(a.Exports, c.export) }) {
				t.Errorf("no %s in %+v", c.export, out.API)
			}
			r := out.Replay
			if r == nil || r.Passed != 0 || r.Total != 0 || r.Fallback == nil {
				t.Fatalf("%+v", r)
			}
			if r.Fallback.Cases != r.Fallback.Total || r.Fallback.Total == 0 {
				t.Errorf("%+v", r.Fallback)
			}
			state, err := frontdoor.LoadState(repo)
			if err != nil {
				t.Fatal(err)
			}
			if !state.IsLibrary() {
				t.Errorf("kind %q", state.Kind)
			}
			blocked, err := lift.Lift(lift.Options{Repo: repo})
			if err != nil {
				t.Fatal(err)
			}
			if blocked.Lifted || !slices.ContainsFunc(blocked.Blockers, func(b string) bool { return strings.Contains(b, "no unit is wired") }) {
				t.Errorf("%+v", blocked.Blockers)
			}
		})
	}
}
