package fuzz_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/python"
	"github.com/boracomet/go-anything/internal/recording"
)

// These tests run the loop as a user does, with nothing faked: a small Python original is read by
// the language plugin, bridged into a real port module, recorded by running it, ported by hand,
// built into a shared library, and fuzzed through the real harness.

const original = `def shout(text: str) -> str:
    if len(text) == 0:
        raise ValueError("text must not be empty")
    return text + "!"


def clamp(n: int, low: int, high: int) -> int:
    if low > high:
        raise ValueError("low must not exceed high")
    return max(low, min(n, high))
`

// port is a correct port; poison, when set, is a text on which shout answers differently: the
// planted wrong port.
func port(poison string) string {
	branch := ""
	if poison != "" {
		branch = fmt.Sprintf("\tif strings.Contains(text, %q) {\n\t\treturn text + \"?\", nil\n\t}\n", poison)
	}
	return `// Package port is the Go port of textkit.py.
package port

import (
	"errors"
	"strings"
)

var _ = strings.Contains

// Shout is the port of shout.
func Shout(text string) (string, error) {
	if len(text) == 0 {
		return "", errors.New("ValueError: text must not be empty")
	}
` + branch + `	return text + "!", nil
}

// Clamp is the port of clamp.
func Clamp(n int64, low int64, high int64) (int64, error) {
	if low > high {
		return 0, errors.New("ValueError: low must not exceed high")
	}
	return max(low, min(n, high)), nil
}
`
}

const portTest = `package port

import "testing"

func TestShout(t *testing.T) {
	if got, err := Shout("hi"); err != nil || got != "hi!" {
		t.Errorf("Shout(hi) = %q, %v", got, err)
	}
	if _, err := Shout(""); err == nil {
		t.Error("Shout of the empty string must fail")
	}
}

func TestClamp(t *testing.T) {
	if got, err := Clamp(5, 1, 3); err != nil || got != 3 {
		t.Errorf("Clamp(5, 1, 3) = %d, %v", got, err)
	}
	if _, err := Clamp(1, 3, 1); err == nil {
		t.Error("Clamp with low above high must fail")
	}
}
`

func need(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end: runs the original and builds the port")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

// bridged makes the repository and its port module with the correct port in place, recorded and
// built.
func bridged(t *testing.T) (repo, mod string) {
	t.Helper()
	need(t, "go", "python3", "gcc")
	repo = t.TempDir()
	for rel, text := range map[string]string{
		"textkit.py":     original,
		"pyproject.toml": "[project]\nname = \"textkit\"\nversion = \"0.1.0\"\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plugin, err := core.PluginFor(core.LangPython)
	if err != nil {
		t.Fatal(err)
	}
	ux, err := plugin.Exports(repo, "textkit.py")
	if err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "textkit.py", Lang: core.LangPython}, ux)
	if err != nil {
		t.Fatal(err)
	}
	mod = out.ModuleDir
	setPort(t, mod, "")
	if err := os.WriteFile(filepath.Join(mod, "port", "port_test.go"), []byte(portTest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), mod, harness.RecordOptions{Cases: 20}); err != nil {
		t.Fatalf("record: %v", err)
	}
	acceptWideInts(t, mod, "clamp")
	build(t, mod)
	return repo, mod
}

// acceptWideInts lists that a function's port takes int64: `record` tries integers outside it, and
// these tests are about other differences. A gate then runs with AcceptKnownDiffs 1.
func acceptWideInts(t *testing.T, mod, fn string) {
	t.Helper()
	line := fmt.Sprintf("{\"fn\": %q, \"when\": %q, \"reason\": \"the test's real inputs are small\"}\n", fn, recording.IntBeyondInt64)
	if err := os.WriteFile(filepath.Join(mod, core.KnownDiffsFile), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func build(t *testing.T, mod string) {
	t.Helper()
	if err := (harness.Harness{}).Build(context.Background(), mod); err != nil {
		t.Fatalf("build: %v", err)
	}
}

// setPort writes the port (the planted wrong one for a poison) and builds it.
func setPort(t *testing.T, mod, poison string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(mod, core.PortFile), []byte(port(poison)), 0o644); err != nil {
		t.Fatal(err)
	}
	// Once the module has been built, the new port is built too.
	if _, err := os.Stat(filepath.Join(mod, "build")); err == nil {
		build(t, mod)
	}
}

// recordedHolds says whether any recorded shout argument holds the text.
func recordedHolds(t *testing.T, mod, text string) bool {
	t.Helper()
	cases, err := core.ReadCases(mod)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if c.Fn == "shout" && len(c.Args) == 1 && strings.Contains(c.Args[0].Str(), text) {
			return true
		}
	}
	return false
}

// poisonFor picks a text the recording does not hold but fresh inputs draw: the planted wrong
// port answers differently on it, and `diff` cannot see it.
func poisonFor(t *testing.T, mod string) string {
	t.Helper()
	for _, p := range []string{"😀", "ünï", "İstanbul", "日本語", "straße", "ΣΑΣ", "{name}", "src/a/b.ts", "emoji"} {
		if !recordedHolds(t, mod, p) {
			return p
		}
	}
	t.Fatal("the recording holds every candidate poison text: pick others")
	return ""
}
