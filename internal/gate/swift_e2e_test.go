package gate_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/swift"
)

const swiftInputs = `{"fn": "addCounts", "args": [9223372036854775807, 1]}
{"fn": "addCounts", "args": [2, 3]}
{"fn": "visibleLength", "args": ["👍🏽"]}
{"fn": "visibleLength", "args": ["é"]}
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

const swiftPortTest = `package port

import "testing"

func TestAddCounts(t *testing.T) {
	if got, err := AddCounts(2, 3); err != nil || got != 5 {
		t.Errorf("AddCounts(2, 3) = %d, %v", got, err)
	}
}

func TestParseScore(t *testing.T) {
	if got, err := ParseScore("+42", 100); err != nil || got != 42 {
		t.Errorf("ParseScore(+42) = %d, %v", got, err)
	}
	if _, err := ParseScore("", 100); err == nil {
		t.Error("an empty score must fail")
	}
}
`

func swiftPort(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "swift", "port.go.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	src := strings.NewReplacer("{{ADD}}", `sum := a + b
	if (a > 0 && b > 0 && sum < 0) || (a < 0 && b < 0 && sum >= 0) {
		// INFALLIBLE: Swift stops the program when the sum overflows Int; a panic is the port's trap
		panic("go-anything: arithmetic overflow")
	}
	return sum, nil`, "{{COUNT}}", "graphemes(text)").Replace(string(data))
	return src
}

// gate, with the real harness and the real swiftc, on a Swift unit ported correctly, and then
// ported with cheats.
func TestGateOnASwiftUnit(t *testing.T) {
	need(t, "go", "swiftc", "gcc")
	repo := t.TempDir()
	for _, f := range []string{"Package.swift", "Sources/TextKit/TextKit.swift"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "swift", "package", f))
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(filepath.Join(repo, f)), 0o755)
		if err := os.WriteFile(filepath.Join(repo, f), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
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
	mod := out.ModuleDir
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	os.WriteFile(inputs, []byte(swiftInputs), 0o644)
	if _, err := harness.Record(context.Background(), mod, harness.RecordOptions{Cases: 20, Inputs: inputs}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte(swiftPort(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "port", "port_test.go"), []byte(swiftPortTest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (harness.Harness{}).Build(context.Background(), mod); err != nil {
		t.Fatal(err)
	}
	g := gateIt(t, mod)
	if !g.Passed {
		t.Fatalf("the gate failed:\n%s", gate.Text(g))
	}
	if c := find(t, g, "error cases"); c.Status == gate.Fail {
		t.Errorf("error cases: %s", c.Detail)
	}
	if c := find(t, g, "behavior"); !strings.Contains(c.Detail, "recorded cases match") {
		t.Errorf("behavior: %s", c.Detail)
	}

	// A port that matches nothing it was not shown fails the held-out check or the behavior.
	cheat := strings.Replace(swiftPort(t), "return graphemes(text), nil", "return 1, nil", 1)
	if !strings.Contains(cheat, "return 1, nil") {
		cheat = strings.Replace(swiftPort(t), "graphemes(text), nil", "1, nil", 1)
	}
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte(cheat), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := (harness.Harness{}).Build(context.Background(), mod); err != nil {
		t.Fatal(err)
	}
	bad := gateIt(t, mod)
	if bad.Passed || find(t, bad, "behavior").Status != gate.Fail {
		t.Fatalf("a wrong port passed the gate:\n%s", gate.Text(bad))
	}
}
