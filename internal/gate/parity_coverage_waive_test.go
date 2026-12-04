package gate

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/obligations/standing"
)

// Ports of the coverage tests of rust-anything's src/gate.rs that read the obligations
// decisions: an export the decisions waive needs no recorded case, and a decisions file that
// cannot be read fails the check.

// pcwWithoutHalf is the fixture port with `half`'s cases removed, and half's obligation id.
func pcwWithoutHalf(t *testing.T) (repo, mod, id string) {
	t.Helper()
	repo, mod = newPort(t)
	edit(t, mod, "cases.jsonl", func(s string) string {
		var keep []string
		for _, l := range strings.Split(s, "\n") {
			if !strings.Contains(l, `"fn":"half"`) {
				keep = append(keep, l)
			}
		}
		return strings.Join(keep, "\n")
	})
	rerecord(t, mod)
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Exports {
		if e.Name == "half" {
			id = "export:" + e.File + "#half"
		}
	}
	if id == "" {
		t.Fatal("the fixture has no export `half`")
	}
	return repo, mod, id
}

func TestParityCoveragePassesForAnExportTheDecisionsWaive(t *testing.T) {
	repo, mod, id := pcwWithoutHalf(t)
	writeFile(t, filepath.Join(repo, "go", "DECISIONS.md"), "# Decisions\n\n## ADR-001: Waive half\nStatus: accepted\nDecision: `"+id+"`\n")
	writeFile(t, filepath.Join(repo, "go", "obligations-decisions.toml"),
		"[[waive]]\nadr = \"ADR-001\"\ndate = \"2026-01-02\"\nreason = \"never called\"\nitems = [\""+id+"\"]\n")
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if c := checkOf(t, out, "coverage"); c.Status != Pass {
		t.Errorf("coverage: %+v", c)
	}
}

func TestParityCoverageFailsWhenTheDecisionsCannotBeRead(t *testing.T) {
	repo, mod, _ := pcwWithoutHalf(t)
	writeFile(t, filepath.Join(repo, "go", "obligations-decisions.toml"), "not [toml\n")
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "coverage", "the waived obligations could not be read")
}

// pcwConcordance is the reference's concordance: bridge unit of a fixture, ask coverage which
// exports have no case, waive those the obligations registry knows, and return the ones it does
// not (which `waive` refuses and coverage still names).
func pcwConcordance(t *testing.T, fixture, unit string) []string {
	t.Helper()
	repo := t.TempDir()
	copyTree(t, fixture, repo)
	dir := filepath.Join(repo, "go", "unit")
	if _, err := bridge.Bridge(bridge.Options{Root: repo, Unit: unit, Out: dir}); err != nil {
		t.Fatal(err)
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	coverage := func() Check {
		var notes []string
		c, _ := coverageCheck(context.Background(), nil, nil, dir, m, nil, nil, nil, Options{}, &notes)
		return c
	}
	var wanted []string
	for _, u := range evidence.ExportsWithoutCase(m, nil) {
		wanted = append(wanted, u.ID)
	}
	if len(wanted) == 0 {
		t.Fatalf("%s: the unit has no exports", fixture)
	}
	if before := coverage(); before.Status == Pass {
		t.Fatalf("%s: coverage passed with no case: %s", fixture, before.Detail)
	}
	ledger, err := obligations.Build(repo, obligations.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var known, unknown []string
	for _, id := range wanted {
		if slices.ContainsFunc(ledger.Obligations, func(o obligations.Obligation) bool { return o.ID == id }) {
			known = append(known, id)
		} else {
			unknown = append(unknown, id)
		}
	}
	if len(known) > 0 {
		if _, err := standing.Waive(repo, known, "concordance test"); err != nil {
			t.Fatalf("waive %v: %v", known, err)
		}
	}
	for _, id := range unknown {
		if _, err := standing.Waive(repo, []string{id}, "concordance test"); err == nil {
			t.Errorf("%s: `%s` is waived though unknown", fixture, id)
		}
	}
	after := coverage()
	if (after.Status == Pass) != (len(unknown) == 0) {
		t.Errorf("%s: coverage %v with unknown ids %v: %s", fixture, after.Status, unknown, after.Detail)
	}
	return unknown
}

// coverage_ids_match_the_registry_and_waive_for_a_python_unit: the one known divergence is the
// class `Stack`, which the bridge names in stack.py and the registry only as re-exported from
// __init__.py; coverage still asks for it. Every other id agrees and is waived.
func TestParityCoverageIDsMatchTheRegistryAndWaiveForAPythonUnit(t *testing.T) {
	unknown := pcwConcordance(t, "../../testdata/fixtures/analyze/python", "src/textkit/")
	if !slices.Equal(unknown, []string{"export:src/textkit/stack.py#Stack"}) {
		t.Errorf("unknown ids %v", unknown)
	}
}

func TestParityCoverageIDsMatchTheRegistryAndWaiveForACUnit(t *testing.T) {
	if unknown := pcwConcordance(t, "../../testdata/fixtures/c", "src/text.c"); len(unknown) != 0 {
		t.Errorf("unknown ids %v", unknown)
	}
}
