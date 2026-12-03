package harness_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/swift"
)

const swiftInputs = `{"fn": "addCounts", "args": [9223372036854775807, 1]}
{"fn": "addCounts", "args": [2, 3]}
{"fn": "visibleLength", "args": ["👍🏽"]}
{"fn": "visibleLength", "args": ["e\u0301"]}
{"fn": "visibleLength", "args": ["🇹🇷 ok"]}
{"fn": "parseScore", "args": ["", 100]}
{"fn": "parseScore", "args": ["x1", 100]}
{"fn": "parseScore", "args": ["150", 100]}
{"fn": "parseScore", "args": ["+42", 100]}
{"fn": "average", "args": [[]]}
{"fn": "average", "args": [[1.5, 2.5, 4]]}
{"fn": "wordCounts", "args": ["To be or not to be", ["or"]]}
{"fn": "wordCounts", "args": ["ΣΑΣ İstanbul", []]}
`

// swiftPortWith is the Go port of the Swift fixture, with its placeholders filled.
func swiftPortWith(changes map[string]string) string {
	fill := map[string]string{
		"ADD": `sum := a + b
	if (a > 0 && b > 0 && sum < 0) || (a < 0 && b < 0 && sum >= 0) {
		// INFALLIBLE: Swift stops the program when the sum overflows Int; a panic is the port's trap
		panic("go-anything: arithmetic overflow")
	}
	return sum, nil`,
		"COUNT": "graphemes(text)",
	}
	for k, v := range changes {
		fill[k] = v
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "swift", "port.go.tmpl"))
	if err != nil {
		panic(err)
	}
	src := string(data)
	for k, v := range fill {
		src = strings.ReplaceAll(src, "{{"+k+"}}", v)
	}
	return src
}

func swiftRepo(t *testing.T) string {
	t.Helper()
	// Only the sources: bridging reads the fixture, and the test writes next to it.
	repo := filepath.Join(t.TempDir(), "repo")
	for _, f := range []string{"Package.swift", "Sources/TextKit/TextKit.swift"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "swift", "package", f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, f), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

// The loop on a SwiftPM target, with the real swiftc: bridge, record (a trap is recorded as a
// trap), build, and diff of a correct port; then wrong ports, each refused where it is wrong.
func TestSwiftPortedMatchesAndWrongPortsFail(t *testing.T) {
	need(t, "swiftc", "go", "gcc")
	repo := swiftRepo(t)
	plugin, err := core.PluginFor(core.LangSwift)
	if err != nil {
		t.Fatal(err)
	}
	ux, err := plugin.Exports(repo, "Sources/TextKit/TextKit.swift")
	if err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "Sources/TextKit/TextKit.swift", Lang: core.LangSwift}, ux)
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	stubs, _ := os.ReadFile(filepath.Join(dir, core.PortFile))
	for _, sig := range []string{
		"func AddCounts(a int64, b int64) (int64, error)", "func VisibleLength(text string) (int64, error)",
		"func ParseScore(text string, limit int64) (int64, error)", "func Average(values []float64) (*float64, error)",
		"func WordCounts(text string, stop []string) (*goany.Map[int64], error)",
	} {
		if !strings.Contains(string(stubs), sig) {
			t.Errorf("port.go lacks %q:\n%s", sig, stubs)
		}
	}
	wrapper, err := os.ReadFile(filepath.Join(dir, "swift", "TextkitGo.swift"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wrapper), "public func parseScore(_ text: String, max limit: Int = 100) throws -> Int {") || strings.Contains(string(wrapper), "func applyTwice") {
		t.Errorf("the wrapper:\n%s", wrapper)
	}
	if _, err := os.Stat(filepath.Join(dir, "swift", "TextkitGoNative", "module.modulemap")); err != nil {
		t.Error("the wrapper's C module: ", err)
	}

	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(swiftInputs), 0o644); err != nil {
		t.Fatal(err)
	}
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 20, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Cases < 50 {
		t.Fatalf("recorded %+v", rec)
	}
	data, _ := os.ReadFile(filepath.Join(dir, core.CasesFile))
	lines := string(data)
	for _, want := range []string{
		`{"fn":"addCounts","args":[2,3],"ok":5,"post":true}`,
		`{"fn":"visibleLength","args":["👍🏽"],"ok":1,"post":true}`,
		"{\"fn\":\"visibleLength\",\"args\":[\"e\u0301\"],\"ok\":1,\"post\":true}",
		`{"fn":"visibleLength","args":["🇹🇷 ok"],"ok":4,"post":true}`,
		`{"fn":"parseScore","args":["",100],"error":"empty","error_type":"ScoreError","post":true}`,
		`{"fn":"parseScore","args":["x1",100],"error":"notANumber","error_type":"ScoreError","post":true}`,
		`{"fn":"parseScore","args":["150",100],"error":"outOfRange(150)","error_type":"ScoreError","post":true}`,
		`{"fn":"parseScore","args":["+42",100],"ok":42,"post":true}`,
		`{"fn":"average","args":[[]],"ok":null,"post":true}`,
		`{"fn":"average","args":[[1.5,2.5,4]],"ok":2.6666666666666665,"post":true}`,
		`{"fn":"wordCounts","args":["To be or not to be",["or"]],"ok":{"be":2,"not":1,"to":2},"post":true}`,
	} {
		if !strings.Contains(lines, want+"\n") {
			t.Errorf("the recording lacks %s", want)
		}
	}
	overflow := ""
	for _, l := range strings.Split(lines, "\n") {
		if strings.HasPrefix(l, `{"fn":"addCounts","args":[9223372036854775807,1]`) {
			overflow = l
		}
	}
	if !strings.Contains(overflow, `"error_type":"trap"`) {
		t.Fatalf("the overflow is recorded as a trap: %q", overflow)
	}

	writePort(t, dir, swiftPortWith(nil))
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))

	t.Run("counts scalars, not graphemes", func(t *testing.T) {
		plant(t, dir, swiftPortWith(map[string]string{"COUNT": "int64(len([]rune(text)))"}), "visibleLength", "return", "value")
	})
	t.Run("wraps where Swift traps", func(t *testing.T) {
		plant(t, dir, swiftPortWith(map[string]string{"ADD": "return a + b, nil"}), "addCounts", "return vs throw", "type")
	})
	t.Run("another text for an error", func(t *testing.T) {
		src := strings.Replace(swiftPortWith(nil), "ScoreError: outOfRange(%d)", "ScoreError: out of range (%d)", 1)
		plant(t, dir, src, "parseScore", "throw", "value|error message")
	})
	t.Run("lowercases the word at once, with a final sigma", func(t *testing.T) {
		src := strings.Replace(swiftPortWith(nil), "key := lowered(string(rs[start:end]))", "key := strings.ToLower(string(rs[start:end]))", 1)
		plant(t, dir, src, "wordCounts", "return", "key|value|missing key|extra key")
	})
	t.Run("a nil mean is 0", func(t *testing.T) {
		src := strings.Replace(swiftPortWith(nil), "return nil, nil", "zero := 0.0\n\t\treturn &zero, nil", 1)
		plant(t, dir, src, "average", "return", "type|value")
	})
}
