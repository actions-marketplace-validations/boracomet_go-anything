package report_test

import (
	"context"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/measuretest"
	"github.com/boracomet/go-anything/internal/report"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func wellFormed(t *testing.T, doc string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(doc))
	for {
		if _, err := dec.Token(); err == io.EOF {
			return
		} else if err != nil {
			t.Fatalf("card.svg is not well-formed XML: %v", err)
		}
	}
}

func demo(t *testing.T) (repo, mod string) {
	t.Helper()
	measuretest.Need(t, "go", "python3", "gcc")
	repo = measuretest.CopyDemo(t, "py-textkit")
	return repo, filepath.Join(repo, "go", "textkit-go")
}

// report on a built, recorded port writes REPORT.md, card.svg and report.json with what the
// reference's reports say: the unit, the recorded cases matched, the speedup, the fallback rate,
// on or off, and the machine.
func TestReportWritesMarkdownAndSVGForARealPort(t *testing.T) {
	_, mod := demo(t)
	out := filepath.Join(t.TempDir(), "custom-report")
	c, err := report.Run(context.Background(), report.Options{ModuleDir: mod, Out: out})
	if err != nil {
		t.Fatal(err)
	}
	if c.MarkdownPath != filepath.Join(out, "REPORT.md") || c.SVGPath != filepath.Join(out, "card.svg") {
		t.Errorf("paths %s, %s", c.MarkdownPath, c.SVGPath)
	}
	cases, _ := core.ReadCases(mod)
	if c.Cases != len(cases) || c.Matched != c.Cases || c.Cases == 0 || c.FallbackCases != 0 {
		t.Errorf("cases %d matched %d fallback %d of %d recorded", c.Cases, c.Matched, c.FallbackCases, len(cases))
	}
	md := read(t, c.MarkdownPath)
	for _, want := range []string{
		"## `textkit-go` in Go", "![textkit-go report card](card.svg)",
		"| Unit | `textkit.py` (Python) |", "| Comparison | exact |",
		"| Recorded cases matched | ", "| Speedup, call included | not measured |",
		"| Fallback to the original | 0.0% (0 of ", "| Switched on | off |", "| Machine | ",
		"cores", "no speed is claimed",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("REPORT.md lacks %q:\n%s", want, md)
		}
	}
	svg := read(t, c.SVGPath)
	wellFormed(t, svg)
	for _, want := range []string{"textkit-go", "ported to", "Go port", "Same result as the original on all", "not measured", "0.0% of cases", "cores"} {
		if !strings.Contains(svg, want) {
			t.Errorf("card.svg lacks %q", want)
		}
	}
	if strings.Contains(svg, "faster") || strings.Contains(svg, "slower") {
		t.Error("the card claims a speed nobody measured")
	}
	saved := read(t, filepath.Join(out, "report.json"))
	for _, want := range []string{`"schema": "go-anything/report@1"`, `"language_id": "python"`, `"language": "Python"`, `"measured": false`, `"functions"`} {
		if !strings.Contains(saved, want) {
			t.Errorf("report.json lacks %q:\n%s", want, saved)
		}
	}
	// The default folder is <module>/report.
	if _, err := report.Run(context.Background(), report.Options{ModuleDir: mod}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(mod, "report", "REPORT.md")); err != nil {
		t.Error(err)
	}
	// The diff the report ran is the module's last diff.
	if got := read(t, filepath.Join(mod, ".go-anything", "last-diff.json")); !strings.Contains(got, `"passed"`) {
		t.Errorf("last-diff.json: %s", got)
	}
}

func writeBench(t *testing.T, mod string, rows string, mtime time.Time) {
	t.Helper()
	path := filepath.Join(mod, filepath.FromSlash(report.BenchFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

// A bench result shows as the speedup; one older than the port's code, or unreadable, is not used.
func TestReportReadsTheBenchResultAndRefusesAStaleOne(t *testing.T) {
	_, mod := demo(t)
	rows := `[{"fn":"title_case","cases":100,"original_ns":9120000,"go_ns":290000,"speedup":31.4},
{"fn":"wrap","cases":100,"original_ns":1000,"go_ns":2000,"speedup":0.5,"failing":true}]`
	writeBench(t, mod, rows, time.Now().Add(time.Hour))
	c, err := report.Run(context.Background(), report.Options{ModuleDir: mod, Out: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Measured || len(c.Bench) != 2 || c.Speedup < 31 || c.Speedup > 32 {
		t.Fatalf("measured %v, %d rows, speedup %v", c.Measured, len(c.Bench), c.Speedup)
	}
	md, svg := read(t, c.MarkdownPath), read(t, c.SVGPath)
	for _, want := range []string{"| Speedup, call included | 31x (geometric mean) |", "| `title_case` | 100 | 9.1 ms | 290.0 µs | 31x |", "| `wrap` | 100 | 1.0 µs | 2.0 µs | left out: cases do not match |"} {
		if !strings.Contains(md, want) {
			t.Errorf("REPORT.md lacks %q:\n%s", want, md)
		}
	}
	if !strings.Contains(svg, "31x faster") || !strings.Contains(svg, ">per call<") {
		t.Errorf("card.svg:\n%s", svg)
	}
	wellFormed(t, svg)

	// A result made before the port's code last changed is not the port's.
	writeBench(t, mod, rows, time.Now().Add(-48*time.Hour))
	c, err = report.Run(context.Background(), report.Options{ModuleDir: mod, Out: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if c.Measured || strings.Contains(read(t, c.SVGPath), "faster") {
		t.Error("a stale bench result was used")
	}
	if !strings.Contains(strings.Join(c.Notes, "\n"), "older than the port's code") {
		t.Errorf("notes: %q", c.Notes)
	}
	// A result that is no list of timings says so, and claims no speed.
	writeBench(t, mod, `{"not": "rows"}`, time.Now().Add(time.Hour))
	c, err = report.Run(context.Background(), report.Options{ModuleDir: mod, Out: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if c.Measured || !strings.Contains(strings.Join(c.Notes, "\n"), "not a list of timings") {
		t.Errorf("measured %v, notes %q", c.Measured, c.Notes)
	}
}

// The switch state comes from the audit log: on after an `enable`, off after a `disable`.
func TestReportShowsWhetherTheUnitIsSwitchedOn(t *testing.T) {
	repo, mod := demo(t)
	on := func(change string) {
		_, base, ok := audit.ModuleEntry(mod)
		if !ok {
			t.Fatal("not a port module")
		}
		base.Command, base.Change, base.Functions = change, change, []string{"wrap"}
		if err := audit.Record(repo, "test", base); err != nil {
			t.Fatal(err)
		}
	}
	state := func() string {
		c, err := report.Run(context.Background(), report.Options{ModuleDir: mod, Out: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if c.Enabled == nil {
			t.Fatal("switch state not known")
		}
		md := read(t, c.MarkdownPath)
		for _, line := range strings.Split(md, "\n") {
			if strings.HasPrefix(line, "| Switched on | ") {
				return strings.TrimSuffix(strings.TrimPrefix(line, "| Switched on | "), " |")
			}
		}
		t.Fatal("no Switched on row")
		return ""
	}
	if got := state(); got != "off" {
		t.Errorf("before any switch: %s", got)
	}
	on("on")
	if got := state(); got != "on" {
		t.Errorf("after enable: %s", got)
	}
	on("off")
	if got := state(); got != "off" {
		t.Errorf("after disable: %s", got)
	}
}

// A card says what the recorded cases showed, so a recording that cannot be trusted gets none.
func TestReportRefusesARecordingThatCannotBeTrusted(t *testing.T) {
	_, mod := demo(t)
	path := filepath.Join(mod, core.CasesFile)
	data := read(t, path)
	lines := strings.Split(data, "\n")
	lines[0] = strings.Replace(lines[0], `"ok"`, `"ok"`, 1) + " "
	// Edit a recorded line, so its hash no longer matches what record wrote.
	edited := strings.Replace(data, lines[1], strings.Replace(lines[1], "\"post\":true", "\"post\":true,\"unknown\":1", 1), 1)
	if edited == data {
		edited = strings.Replace(data, "\"ok\":", "\"ok\": ", 1)
	}
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "r")
	if _, err := report.Run(context.Background(), report.Options{ModuleDir: mod, Out: out}); err == nil || !strings.Contains(err.Error(), "no report for a recording that cannot be trusted") {
		t.Fatalf("an edited recording: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "REPORT.md")); err == nil {
		t.Error("a report was written for it")
	}
	// A missing recorded-from.json fails closed, too.
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(mod, core.RecordedFromFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := report.Run(context.Background(), report.Options{ModuleDir: mod, Out: out}); err == nil || !strings.Contains(err.Error(), "cannot be trusted") {
		t.Errorf("no recorded-from.json: %v", err)
	}
}

// A wrong port gets a card that says how many cases match, lists the remaining differences, and
// never says "same result".
func TestReportOnAWrongPortSaysHowManyCasesMatch(t *testing.T) {
	_, mod := demo(t)
	path := filepath.Join(mod, core.PortFile)
	src := read(t, path)
	head := "func TitleCase(text goany.Value) (goany.Value, error) {\n"
	planted := strings.Replace(src, head, head+"\tif true {\n\t\treturn goany.Str(\"planted\"), nil\n\t}\n", 1)
	if planted == src {
		t.Fatal("the demo port changed: plant the bug elsewhere")
	}
	if err := os.WriteFile(path, []byte(planted), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := report.Run(context.Background(), report.Options{ModuleDir: mod, Out: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if c.Matched >= c.Cases || len(c.Differences) == 0 {
		t.Fatalf("matched %d of %d, %d differences", c.Matched, c.Cases, len(c.Differences))
	}
	md, svg := read(t, c.MarkdownPath), read(t, c.SVGPath)
	if !strings.Contains(md, "### Remaining differences") || !strings.Contains(md, "title_case: return") {
		t.Errorf("REPORT.md:\n%s", md)
	}
	if strings.Contains(svg, "Same result") || !strings.Contains(svg, " match the original") {
		t.Errorf("card.svg:\n%s", svg)
	}
	wellFormed(t, svg)
}

// MinMs times the port as part of the report: a module nobody benched is measured, and a saved
// result that is wrong for this port (planted here) is replaced by the fresh one.
func TestReportWithMinMsRunsBenchFirst(t *testing.T) {
	_, mod := demo(t)
	c, err := report.Run(context.Background(), report.Options{ModuleDir: mod, Out: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if c.Measured {
		t.Fatal("measured without a bench result")
	}
	writeBench(t, mod, `[{"fn":"planted","cases":1,"original_ns":1,"go_ns":1,"speedup":1}]`, time.Now().Add(time.Hour))
	c, err = report.Run(context.Background(), report.Options{ModuleDir: mod, Out: t.TempDir(), MinMs: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Measured || len(c.Bench) == 0 {
		t.Fatalf("not measured: %+v", c.Notes)
	}
	for _, r := range c.Bench {
		if r.Fn == "planted" {
			t.Fatal("the saved result was reported instead of a fresh one")
		}
	}
}
