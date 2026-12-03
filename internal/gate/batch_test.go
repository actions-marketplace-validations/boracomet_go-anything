package gate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/python"
	_ "github.com/boracomet/go-anything/internal/lang/ts"
)

// The batch check with the real bridge, harness, python3 and node: a batch over the default
// index is not checked (the recorded cases check it), one over the port's own passes; a planted
// index that answers something else than calling
// the function once per item (a wrong value, a wrong order, a wrong rank, a wrong error) fails;
// so does a port whose index the manifest does not record.

type batchFixture struct {
	lang      core.Lang
	dir, unit string
	batches   []string
	port      string
	pages     string // a PagesIndex whose error has the wrong class
	itemType  string
}

func batchFixtures() []batchFixture {
	return []batchFixture{
		{lang: core.LangPython, dir: "python", unit: "src/match/fuzzy.py", batches: []string{"score:text", "pages:total"}, port: "batch.python.port.go.tmpl", itemType: "int64",
			pages: "\ntype PagesIndex struct{ items []int64 }\n\nfunc NewPagesIndex(items []int64) *PagesIndex { return &PagesIndex{items} }\n\nfunc (x *PagesIndex) Run(perPage int64) ([]int64, error) {\n\tif perPage <= 0 {\n\t\treturn nil, errors.New(\"TypeError: per_page must be positive\")\n\t}\n\tout := make([]int64, len(x.items))\n\tfor i, t := range x.items {\n\t\tn, _ := Pages(t, perPage)\n\t\tout[i] = n\n\t}\n\treturn out, nil\n}\n"},
		{lang: core.LangTS, dir: "ts", unit: "src/fuzzy.ts", batches: []string{"score:text", "pages:total"}, port: "batch.ts.port.go.tmpl", itemType: "float64",
			pages: "\ntype PagesIndex struct{ items []float64 }\n\nfunc NewPagesIndex(items []float64) *PagesIndex { return &PagesIndex{items} }\n\nfunc (x *PagesIndex) Run(perPage float64) ([]float64, error) {\n\tif !(perPage > 0) {\n\t\treturn nil, errors.New(\"TypeError: perPage must be positive\")\n\t}\n\tout := make([]float64, len(x.items))\n\tfor i, t := range x.items {\n\t\tout[i], _ = Pages(t, perPage)\n\t}\n\treturn out, nil\n}\n"},
	}
}

func batchTemplate(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "port", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "{{LIB}}", "fuzzy_go")
}

// batchModule bridges, ports, records and builds the batch fixture of one language.
func batchModule(t *testing.T, f batchFixture) string {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end: runs the original and builds the port")
	}
	repo := filepath.Join(t.TempDir(), "repo")
	copyTree(t, filepath.Join("..", "..", "testdata", "fixtures", "port", "batch", f.dir), repo)
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: f.unit, Lang: f.lang, Batch: f.batches})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(out.ModuleDir, core.PortFile), batchTemplate(t, f.port))
	h, err := core.TheHarness()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.(interface{ Record(string, int) error }).Record(out.ModuleDir, 60); err != nil {
		t.Fatalf("record: %v", err)
	}
	return out.ModuleDir
}

// setPort writes port.go, refreshes and builds.
func setPort(t *testing.T, dir, src string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, core.PortFile), src)
	if _, err := bridge.Refresh(dir); err != nil {
		t.Fatal(err)
	}
	h, _ := core.TheHarness()
	if err := h.Build(context.Background(), dir); err != nil {
		t.Fatalf("build: %v", err)
	}
}

func runBatchCheck(t *testing.T, dir string) Check {
	t.Helper()
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	cases, err := core.ReadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	seed := uint64(7)
	c := batchCheck(context.Background(), dir, m, cases, Options{HeldOutSeed: &seed})
	if c == nil {
		t.Fatal("no batch check for a module with batches")
	}
	return *c
}

func TestBatchCheckLeavesOutTheDefaultIndexAndPassesThePortsOwn(t *testing.T) {
	for _, f := range batchFixtures() {
		t.Run(string(f.lang), func(t *testing.T) {
			dir := batchModule(t, f)
			port := batchTemplate(t, f.port)
			setPort(t, dir, port)
			m, err := core.ReadManifest(dir)
			if err != nil {
				t.Fatal(err)
			}
			if c := batchCheck(context.Background(), dir, m, nil, Options{}); c != nil {
				t.Fatalf("the default index was checked: %+v", c)
			}
			index := strings.ReplaceAll(batchTemplate(t, "batch.index.go.tmpl"), "{{EMPTY}}", "")
			setPort(t, dir, port+index)
			c := runBatchCheck(t, dir)
			if !c.Passed() || !strings.Contains(c.Detail, "Batch ScoreIndex (score): ") || !strings.Contains(c.Detail, "rank checks match") || !strings.Contains(c.Detail, "fresh items answer as the port called once per item") {
				t.Fatalf("the port's own index: %s\n%s", c.Detail, c.Fix)
			}
			if strings.Contains(c.Detail, " 0/0 cases") {
				t.Errorf("nothing was checked: %s", c.Detail)
			}
			if _, err := os.Stat(filepath.Join(dir, ".go-anything")); err == nil {
				entries, _ := os.ReadDir(filepath.Join(dir, ".go-anything"))
				for _, e := range entries {
					if strings.HasPrefix(e.Name(), "batchcheck-") {
						t.Errorf("the check program was left behind: %s", e.Name())
					}
				}
			}
		})
	}
}

func TestBatchCheckRefusesABatchThatDiffers(t *testing.T) {
	for _, f := range batchFixtures() {
		t.Run(string(f.lang), func(t *testing.T) {
			dir := batchModule(t, f)
			port := batchTemplate(t, f.port)
			index := batchTemplate(t, "batch.index.go.tmpl")
			for _, plant := range []struct {
				name, src, want string
			}{
				// 0.5 where the original scores an empty query 1.
				{"a wrong value", port + strings.ReplaceAll(index, "{{EMPTY}}", " / 2"), `ScoreBatch(`},
				// The results of the items in reverse order.
				{"a wrong order", port + strings.ReplaceAll(strings.ReplaceAll(index, "{{EMPTY}}", ""), "\treturn out, nil\n}", "\tfor i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {\n\t\tout[i], out[j] = out[j], out[i]\n\t}\n\treturn out, nil\n}"), "expected"},
				// A Rank of its own that ranks lowest first.
				{"a wrong rank", port + strings.ReplaceAll(index, "{{EMPTY}}", "") + "\nfunc (x *ScoreIndex) Rank(query string, min float64) ([]uint32, error) {\n\tout, _ := x.Run(query)\n\tvar order []uint32\n\tfor i, r := range out {\n\t\tif r >= min {\n\t\t\torder = append(order, uint32(i))\n\t\t}\n\t}\n\treturn order, nil\n}\n", "rank(min="},
				// An error of another class than the original's.
				{"a wrong error", port + f.pages, "expected the error"},
			} {
				t.Run(plant.name, func(t *testing.T) {
					setPort(t, dir, plant.src)
					c := runBatchCheck(t, dir)
					if c.Passed() {
						t.Fatalf("passed:\n%s", c.Detail)
					}
					if !strings.Contains(c.Detail, plant.want) || !strings.Contains(c.Fix, core.PortFile) {
						t.Errorf("%s\nfix: %s\nwant %q", c.Detail, c.Fix, plant.want)
					}
				})
			}
		})
	}
}

func TestBatchCheckRefusesAnIndexTheManifestDoesNotRecord(t *testing.T) {
	f := batchFixtures()[0]
	dir := batchModule(t, f)
	port := batchTemplate(t, f.port)
	setPort(t, dir, port)
	index := strings.ReplaceAll(batchTemplate(t, "batch.index.go.tmpl"), "{{EMPTY}}", "")
	writeFile(t, filepath.Join(dir, core.PortFile), port+index)
	c := runBatchCheck(t, dir)
	if c.Passed() || !strings.Contains(c.Detail, "defines ScoreIndex for the batch of `score`, which the manifest does not record") || !strings.Contains(c.Fix, "refresh") {
		t.Errorf("%s\n%s", c.Detail, c.Fix)
	}
	writeFile(t, filepath.Join(dir, core.PortFile), port+strings.ReplaceAll(index, "func (x *ScoreIndex) Run(query string) ([]float64, error)", "func (x *ScoreIndex) Run(query string, n int) ([]float64, error)"))
	if c := runBatchCheck(t, dir); c.Passed() || !strings.Contains(c.Detail, "its Run is func(string, int) ([]float64, error)") {
		t.Errorf("a Run of another signature: %s", c.Detail)
	}
}

func TestGateRunsTheBatchCheck(t *testing.T) {
	f := batchFixtures()[1]
	dir := batchModule(t, f)
	setPort(t, dir, batchTemplate(t, f.port)+strings.ReplaceAll(batchTemplate(t, "batch.index.go.tmpl"), "{{EMPTY}}", ""))
	out, err := Run(context.Background(), dir, Options{HeldOutCases: 0, NoAudit: true}, Deps{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range out.Checks {
		if c.Name == "batch" {
			if !c.Passed() {
				t.Errorf("%s", c.Detail)
			}
			return
		}
	}
	t.Errorf("gate ran no batch check: %+v", out.Checks)
}
