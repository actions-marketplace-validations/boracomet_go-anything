package codegen

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func batchManifest(lang core.Lang, batches ...core.Batch) *core.Manifest {
	str := func(n string) core.Param { return core.Param{Name: n, TSType: "string"} }
	return &core.Manifest{
		Schema: core.ManifestSchema, Language: lang, ModuleName: "m-go", Unit: "m",
		Exports: []core.Export{
			{Name: "fuzzyScore", Params: []core.Param{str("text"), str("query")}, Returns: "number"},
			{Name: "slug", Params: []core.Param{str("text"), {Name: "sep", TSType: "string", Optional: true, Default: `"-"`}}, Returns: "string"},
			{Name: "flag", Params: []core.Param{{Name: "on", TSType: "boolean"}}, Returns: "boolean"},
			{Name: "count", Params: []core.Param{{Name: "n", TSType: "int"}}, Returns: "int"},
			{Name: "words", Params: []core.Param{str("text")}, Returns: "string[]"},
			{Name: "push", Params: []core.Param{{Name: "xs", TSType: "string[]"}, str("x")}, Returns: "void", Mutates: []string{"xs"}},
			{Name: "later", Params: []core.Param{str("text")}, Returns: "Promise<number>", IsAsync: true},
			{Name: "tags", Params: []core.Param{{Name: "list", TSType: "string[]"}}, Returns: "number"},
		},
		Batches: batches,
	}
}

func TestBatchSpecsParseAndNameTheirClasses(t *testing.T) {
	b, err := ParseBatch(" fuzzyScore : text ")
	if err != nil || b.Function != "fuzzyScore" || b.Param != "text" {
		t.Fatalf("%+v %v", b, err)
	}
	for _, empty := range []string{"add:", ":a", " : ", "add: ", "add"} {
		if _, err := ParseBatch(empty); err == nil || !strings.Contains(err.Error(), "write it as function:param") {
			t.Errorf("%q: %v", empty, err)
		}
	}
	plans, err := PlanBatches(batchManifest(core.LangTS, b))
	if err != nil {
		t.Fatal(err)
	}
	p := plans[0]
	if p.Class != "FuzzyScoreBatch" || p.IndexName() != "FuzzyScoreIndex" || p.Item != 0 || !p.Ranks() || len(p.Fixed()) != 1 {
		t.Errorf("%+v", p)
	}
}

func TestBatchesRefuseWhatTheReferenceRefuses(t *testing.T) {
	for _, c := range []struct {
		batch core.Batch
		want  string
	}{
		{core.Batch{Function: "nope", Param: "a"}, "`nope` is not a function of port/port.go (functions: fuzzyScore, slug, flag, count, words, push, later, tags)"},
		{core.Batch{Function: "slug", Param: "zz"}, "`slug` has no parameter `zz` (parameters: text, sep)"},
		{core.Batch{Function: "push", Param: "x"}, "`push` changes an argument in place or prints: a batch returns only results"},
		{core.Batch{Function: "tags", Param: "list"}, "batch items must be strings, numbers or booleans; `list` is `[]string`"},
		{core.Batch{Function: "later", Param: "text"}, "`later` is async"},
		{core.Batch{Function: "words", Param: "text"}, "batch results must be numbers, booleans or strings; `words` returns `[]string`"},
	} {
		_, err := PlanBatches(batchManifest(core.LangTS, c.batch))
		if err == nil || err.Error() != c.want {
			t.Errorf("%+v: %v\nwant %s", c.batch, err, c.want)
		}
	}
	m := batchManifest(core.LangTS, core.Batch{Function: "slug", Param: "text"})
	m.Exports = append(m.Exports, core.Export{Name: "SlugBatch", Params: []core.Param{}, Returns: "string"})
	if _, err := PlanBatches(m); err == nil || !strings.Contains(err.Error(), "needs the name SlugBatch") {
		t.Errorf("a class name another export has: %v", err)
	}
}

func TestEveryKindOfBatchGeneratesCodeThatParses(t *testing.T) {
	for _, lang := range []core.Lang{core.LangPython, core.LangTS} {
		m := batchManifest(lang,
			core.Batch{Function: "fuzzyScore", Param: "text"}, core.Batch{Function: "slug", Param: "text"},
			core.Batch{Function: "flag", Param: "on"}, core.Batch{Function: "count", Param: "n"})
		files, err := GeneratedGoFiles(m)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"batch/batch.go", "wire.go", "main.go", "goany/wire.go"} {
			if _, err := parser.ParseFile(token.NewFileSet(), name, files[name], 0); err != nil {
				t.Errorf("%s %s: %v", lang, name, err)
			}
		}
		if !strings.Contains(string(files["batch/batch.go"]), "func (b *FuzzyScoreBatch) Rank(p0 string, atLeast float64) ([]uint32, error)") {
			t.Errorf("a batch of numbers ranks:\n%s", files["batch/batch.go"])
		}
		if strings.Contains(string(files["batch/batch.go"]), "func (b *SlugBatch) Rank") {
			t.Error("a batch of strings does not rank")
		}
		check, err := BatchCheckGo(m)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := parser.ParseFile(token.NewFileSet(), "main.go", check, 0); err != nil {
			t.Errorf("%s check program: %v", lang, err)
		}
		if lang == core.LangPython {
			py, err := PythonInit(m, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"class FuzzyScoreBatch:", "def rank(self, query, min):", "class CountBatch:", "def run(self, sep):"} {
				if !strings.Contains(string(py), want) {
					t.Errorf("__init__.py has no %q", want)
				}
			}
		} else {
			js, err := IndexCJS(m)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"class FuzzyScoreBatch {", "rank (query, min) {", "exports.FlagBatch = FlagBatch"} {
				if !strings.Contains(string(js), want) {
					t.Errorf("index.cjs has no %q", want)
				}
			}
		}
	}
}

func TestFindIndexReadsTheIndexAPortDefines(t *testing.T) {
	plans, err := PlanBatches(batchManifest(core.LangTS, core.Batch{Function: "fuzzyScore", Param: "text"}))
	if err != nil {
		t.Fatal(err)
	}
	p := plans[0]
	port := func(body string) []byte { return []byte("package port\n\n" + body) }
	if index, _, err := FindIndex(port("func FuzzyScore(text, query string) (float64, error) { return 0, nil }\n"), p); err != nil || index != "" {
		t.Errorf("no index: %q %v", index, err)
	}
	good := "type FuzzyScoreIndex struct{ keys []string }\n\nfunc NewFuzzyScoreIndex(items []string) *FuzzyScoreIndex { return nil }\n\nfunc (x *FuzzyScoreIndex) Run(query string) ([]float64, error) { return nil, nil }\n"
	if index, ranks, err := FindIndex(port(good), p); err != nil || index != "FuzzyScoreIndex" || ranks {
		t.Errorf("index: %q %v %v", index, ranks, err)
	}
	withRank := good + "\nfunc (x *FuzzyScoreIndex) Rank(query string, min float64) ([]uint32, error) { return nil, nil }\n"
	if _, ranks, err := FindIndex(port(withRank), p); err != nil || !ranks {
		t.Errorf("rank: %v %v", ranks, err)
	}
	for body, want := range map[string]string{
		"type FuzzyScoreIndex struct{}\n": "New FuzzyScoreIndex", // replaced below
		"type FuzzyScoreIndex struct{}\n\nfunc NewFuzzyScoreIndex(items []int64) *FuzzyScoreIndex { return nil }\n":                                                                      "NewFuzzyScoreIndex is func([]int64) *FuzzyScoreIndex: want func(items []string) *FuzzyScoreIndex",
		"type FuzzyScoreIndex struct{}\n\nfunc NewFuzzyScoreIndex(items []string) *FuzzyScoreIndex { return nil }\n":                                                                     "its Run is missing: want func(string) ([]float64, error)",
		"type FuzzyScoreIndex struct{}\n\nfunc NewFuzzyScoreIndex(items []string) *FuzzyScoreIndex { return nil }\n\nfunc (x *FuzzyScoreIndex) Run(q string) []float64 { return nil }\n": "its Run is func(string) []float64",
		good + "\nfunc (x *FuzzyScoreIndex) Rank(query string) ([]uint32, error) { return nil, nil }\n":                                                                                  "its Rank is func(string) ([]uint32, error): want func(string, float64) ([]uint32, error)",
	} {
		if strings.HasPrefix(want, "New ") {
			want = "NewFuzzyScoreIndex is missing"
		}
		if _, _, err := FindIndex(port(body), p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s\n%v\nwant %s", body, err, want)
		}
	}
}

func TestWhatCrossesTheBinaryWire(t *testing.T) {
	m := batchManifest(core.LangPython)
	funcs, err := Plan(m)
	if err != nil {
		t.Fatal(err)
	}
	wired := map[string]bool{}
	for _, f := range funcs {
		wired[f.Export.Name] = Wired(m.Language, f)
	}
	for name, want := range map[string]bool{"fuzzyScore": true, "words": true, "slug": true, "push": false, "later": false} {
		if wired[name] != want {
			t.Errorf("%s wired %v, want %v (a function that changes its arguments or is async keeps the JSON wire)", name, wired[name], want)
		}
	}
	rest := core.Export{Name: "sum", Params: []core.Param{{Name: "xs", TSType: "number", Rest: true}}, Returns: "number"}
	f, err := planFunc(rest, "Sum", nil)
	if err != nil || Wired(core.LangTS, f) {
		t.Error("a rest parameter keeps the JSON wire")
	}
	bytesParam := core.Export{Name: "b", Params: []core.Param{{Name: "data", TSType: "pybytes"}}, Returns: "int"}
	f, _ = planFunc(bytesParam, "B", nil)
	if !Wired(core.LangPython, f) || Wired(core.LangTS, f) {
		t.Error("bytes cross the binary wire from Python only")
	}
	table, err := WireTableText(m)
	if err != nil || !strings.HasPrefix(table, WireVersion+"\nfuzzyScore\nslug\n") || strings.Contains(table, "push") {
		t.Errorf("table %q %v", table, err)
	}
}
