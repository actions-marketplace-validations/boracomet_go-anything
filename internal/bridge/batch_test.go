package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func TestKeepEntriesAreTrimmed(t *testing.T) {
	// rust-anything's keep_entries_are_trimmed, plus its rule that `::` stays in a name.
	for entry, want := range map[string][2]string{
		"add":                {"add", ""},
		" add ":              {"add", ""},
		" add : slow in Go ": {"add", "slow in Go"},
		"add:":               {"add", ""},
		"Str::length":        {"Str::length", ""},
		"Str::length: slow":  {"Str::length", "slow"},
		"name: a: b":         {"name", "a: b"},
	} {
		name, reason := keepEntry(entry)
		if name != want[0] || reason != want[1] {
			t.Errorf("keepEntry(%q) = %q, %q; want %q, %q", entry, name, reason, want[0], want[1])
		}
	}
	keep := map[string]string{"add": ""}
	if r := keepReason(keep, core.Export{Name: "add"}); r != "kept on request" {
		t.Errorf("a --keep without a reason: %q", r)
	}
}

func TestUnknownAsJSONNamesAreRefused(t *testing.T) {
	// rust-anything's unknown_as_json_names_are_refused.
	if err := checkAsJSON([]string{"T"}, []string{"U", "T"}, "src/a.ts"); err != nil {
		t.Error(err)
	}
	err := checkAsJSON([]string{"Q"}, []string{"U", "T", "T"}, "src/a.ts")
	if err == nil || err.Error() != "--as-json `Q` is not a type parameter of `src/a.ts` (type parameters: T, U)" {
		t.Errorf("%v", err)
	}
	err = checkAsJSON([]string{"T"}, nil, "src/a.ts")
	if err == nil || err.Error() != "--as-json `T` is not a type parameter of `src/a.ts` (it has none)" {
		t.Errorf("%v", err)
	}
}

func TestAsJSONBridgesADataGeneric(t *testing.T) {
	// rust-anything's as_json_bridges_a_data_generic.
	e := core.Export{Name: "paginate", TypeParams: []string{"T"},
		Params:  []core.Param{{Name: "items", TSType: "T[]"}, {Name: "page", TSType: "number"}},
		Returns: "{ data: T[]; Total: number }"}
	if keepReason(nil, e) == "" {
		t.Fatal("a generic stays in the original")
	}
	substituteJSON(&e, []string{"T"})
	if len(e.TypeParams) != 0 || e.Params[0].TSType != "unknown[]" || e.Returns != "{ data: unknown[]; Total: number }" {
		t.Errorf("%+v", e)
	}
	if r := keepReason(nil, e); r != "" {
		t.Errorf("an --as-json generic crosses: %s", r)
	}
	constrained := core.Export{Name: "id", TypeParams: []string{"K extends Function", "T"}, Params: []core.Param{{Name: "x", TSType: "T"}}, Returns: "K"}
	substituteJSON(&constrained, []string{"T"})
	if len(constrained.TypeParams) != 1 || constrained.Params[0].TSType != "unknown" || constrained.Returns != "K" {
		t.Errorf("only the named parameter is replaced: %+v", constrained)
	}
}

func TestBridgeTakesAsJSONForATypeParameterItsConstraintResolved(t *testing.T) {
	// rust-anything's bridge_accepts_as_json_for_a_type_parameter_its_constraint_resolved and
	// bridge_refuses_an_as_json_name_that_is_not_a_type_parameter: the plugin resolves
	// `T extends string` to string, the file still declares T.
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "id.ts"), []byte("export function identity<T extends string>(x: T): T { return x; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ux := &core.UnitExports{Files: []string{"id.ts"}, Exports: []core.Export{
		{Name: "identity", File: "id.ts", Line: 1, Params: []core.Param{{Name: "x", TSType: "(string)"}}, Returns: "(string)", TypeParams: []string{}},
	}}
	if _, err := Scaffold(Options{Root: root, Unit: "id.ts", Lang: core.LangTS, AsJSON: []string{"T"}}, ux); err != nil {
		t.Errorf("a declared type parameter: %v", err)
	}
	_, err := Scaffold(Options{Root: root, Unit: "id.ts", Lang: core.LangTS, AsJSON: []string{"Q"}, Out: filepath.Join(root, "other")}, ux)
	if err == nil || !strings.Contains(err.Error(), "--as-json `Q` is not a type parameter of `id.ts` (type parameters: T)") {
		t.Errorf("%v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "other")); statErr == nil {
		t.Error("a refused bridge writes nothing")
	}
}

func TestBridgeAndRefreshAddBatchesOrRefuseThem(t *testing.T) {
	root := repo(t)
	ux := &core.UnitExports{Files: []string{"m.py"}, Exports: []core.Export{
		{Name: "score", File: "m.py", Line: 1, Returns: "number", Params: []core.Param{{Name: "text", TSType: "string"}, {Name: "query", TSType: "string"}}},
		{Name: "words", File: "m.py", Line: 5, Returns: "string[]", Params: []core.Param{{Name: "text", TSType: "string"}}},
	}}
	if _, err := Scaffold(Options{Root: root, Unit: "m.py", Batch: []string{"words:text"}}, ux); err == nil || !strings.Contains(err.Error(), "batch results must be numbers, booleans or strings") {
		t.Fatalf("bridge --batch of a function returning a list: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, core.GoDir)); err == nil {
		t.Fatal("a refused batch writes no module")
	}
	out, err := Scaffold(Options{Root: root, Unit: "m.py", Batch: []string{"score:text", "score:text"}}, ux)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Manifest.Batches) != 1 || out.Manifest.Batches[0].Index != "" {
		t.Errorf("one batch, on the default index: %+v", out.Manifest.Batches)
	}
	for _, f := range []string{"batch/batch.go", "python/m_go/__init__.py"} {
		data, err := os.ReadFile(filepath.Join(out.ModuleDir, f))
		if err != nil || !strings.Contains(string(data), "ScoreBatch") {
			t.Errorf("%s has no ScoreBatch: %v", f, err)
		}
	}
	before, _ := os.ReadFile(filepath.Join(out.ModuleDir, core.ManifestFile))
	if _, err := AddBatches(out.ModuleDir, []string{"words:text"}); err == nil {
		t.Fatal("refresh --batch of a function returning a list")
	}
	if after, _ := os.ReadFile(filepath.Join(out.ModuleDir, core.ManifestFile)); string(after) != string(before) {
		t.Error("a refused batch leaves the module as it was")
	}
	if _, err := AddBatches(out.ModuleDir, []string{"score"}); err == nil || !strings.Contains(err.Error(), "write it as function:param") {
		t.Errorf("%v", err)
	}
	// A port that defines the index: refresh records it, and the generated batch runs it.
	port := filepath.Join(out.ModuleDir, core.PortFile)
	src, _ := os.ReadFile(port)
	src = append(src, []byte("\ntype ScoreIndex struct{ items []string }\n\nfunc NewScoreIndex(items []string) *ScoreIndex { return &ScoreIndex{items} }\n\nfunc (x *ScoreIndex) Run(query string) ([]float64, error) { return make([]float64, len(x.items)), nil }\n")...)
	if err := os.WriteFile(port, src, 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Refresh(out.ModuleDir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(r.Changes, "\n"), "the batch of `score` runs the port's ScoreIndex") {
		t.Errorf("changes %v", r.Changes)
	}
	m, err := core.ReadManifest(out.ModuleDir)
	if err != nil || m.Batches[0].Index != "ScoreIndex" {
		t.Fatalf("%+v %v", m.Batches, err)
	}
	gen, _ := os.ReadFile(filepath.Join(out.ModuleDir, "batch", "batch.go"))
	if !strings.Contains(string(gen), "port.NewScoreIndex(items)") || strings.Contains(string(gen), "ScoreDefaultIndex struct") {
		t.Errorf("the batch runs the port's index:\n%s", gen)
	}
}

func TestBridgeRefusesAUnitWithASyntaxErrorBeforeAnythingElse(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "m.ts"), []byte("export function ok(a: number): number { return a }\nexport function broken(a: number { return a }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ux := &core.UnitExports{Files: []string{"m.ts"}}
	if n := parseErrors(root, ux, "m.ts"); n != 1 {
		t.Errorf("parse errors %d", n)
	}
	if err := os.WriteFile(filepath.Join(root, "latin1.py"), []byte("# caf\xe9\ndef f(a):\n    return a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := parseErrors(root, &core.UnitExports{Files: []string{"latin1.py"}}, "latin1.py"); n != 1 {
		t.Errorf("a file that is not UTF-8 counts as a parse error: %d", n)
	}
}
