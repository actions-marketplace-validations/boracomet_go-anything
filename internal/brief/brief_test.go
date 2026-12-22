package brief

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/languages"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/state"
)

// rust-anything's tests of `brief` (src/explain.rs), and what this one says when it cannot tell.

const text = "export function shoutLoud(s: string, times?: number): string {\n  if (s === '') throw new TypeError('empty')\n  return s.toUpperCase()\n}\n" +
	"export function each(f: (x: number) => number): number { return f(1) }\n"

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// bridged is a repository with one unit, bridged: the repository and the port module.
func bridged(t *testing.T, unit, source string) (root, module string) {
	t.Helper()
	dir := t.TempDir()
	root, module = filepath.Join(dir, "repo"), filepath.Join(dir, "port with spaces")
	write(t, filepath.Join(root, "package.json"), `{"name":"p"}`)
	write(t, filepath.Join(root, filepath.FromSlash(unit)), source)
	if _, err := bridge.Bridge(bridge.Options{Root: root, Unit: unit, Out: module, Name: "text-go"}); err != nil {
		t.Fatal(err)
	}
	return root, module
}

func brief(t *testing.T, module string, wants ...string) string {
	t.Helper()
	got, err := Text(module)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	return got
}

func TestBriefNamesExportsKeptFunctionsAndTheRecording(t *testing.T) {
	root, module := bridged(t, "src/text.ts", text)
	brief(t, module,
		"text-go: unit `src/text.ts` of "+root+" (TypeScript/JavaScript, C shared library)\nfiles: src/text.ts\n",
		"exports (1):\n  shoutLoud(s: string, times?: number): string   src/text.ts:1\n    port: func ShoutLoud(s string, times *float64) (string, error)\n",
		"kept in the original (1):\n  each   src/text.ts:5: ",
		"compared: errors by class only\n",
		"recording: none (go-anything record '"+module+"')\n",
		"port: port/port.go, ", ", 1 stub left\n")

	write(t, filepath.Join(module, core.CasesFile), `{"fn":"shoutLoud","args":["a"],"ok":"A"}`+"\n"+`{"fn":"shoutLoud","args":[""],"error":"TypeError: empty"}`+"\n")
	brief(t, module, "recording: 2 cases\n  shoutLoud: 2 cases, 1 threw (50%)\n    1 x TypeError: empty\n",
		"recording state: no recorded-from.json: record again\n", "last diff: none yet\n")

	write(t, filepath.Join(module, core.CasesFile), "{\"fn\":\"shoutLoud\",\"args\":[\"a\"],\"ok\":\"A\"}\nnot a case\n")
	brief(t, module, "recording: cases.jsonl could not be read: ", "cases.jsonl:2: ")
}

func TestBriefSaysWhetherTheRecordingStillHolds(t *testing.T) {
	root, module := bridged(t, "src/text.ts", text)
	write(t, filepath.Join(module, core.CasesFile), `{"fn":"shoutLoud","args":["a"],"ok":"A"}`+"\n")
	m, err := core.ReadManifest(module)
	if err != nil {
		t.Fatal(err)
	}
	snap, ok := recording.TakeSnapshot(module, m)
	if !ok {
		t.Fatal("no snapshot")
	}
	if err := recording.SaveRecordedFrom(module, m, snap.Hash, snap.Files, recording.RecordedFrom{FileSHA256: snap.Digests}); err != nil {
		t.Fatal(err)
	}
	state.Save(module, state.LastDiff, map[string]any{"port": state.PortVersion(module), "passed": 1, "total": 1})
	brief(t, module, "recording state: up to date with the original\nlast diff: 1/1\n")

	write(t, filepath.Join(module, "port", "more.go"), "package port\n")
	brief(t, module, "last diff: 1/1, of an earlier version of the port\nport: port/more.go, port/port.go, ")

	source := filepath.Join(root, "src", "text.ts")
	write(t, source, text+"// changed\n")
	brief(t, module, "recording state: stale: src/text.ts changed since it was recorded")

	// What cannot be compared is not called up to date.
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	brief(t, module, "files: the original's unit cannot be read from the root above\n", "recording state: unknown: the original cannot be read\n")
	write(t, source, text)

	write(t, filepath.Join(module, core.CasesFile), `{"fn":"shoutLoud","args":["a"],"ok":"B"}`+"\n")
	brief(t, module, "recording state: altered: cases.jsonl changed since `record` wrote it")
	write(t, filepath.Join(module, core.RecordedFromFile), "{")
	brief(t, module, "recording state: unknown: recorded-from.json: ")
}

func TestBriefCountsClassesInExportsAndUsesSingularMethod(t *testing.T) {
	_, module := bridged(t, "src/counter.ts", "export class Counter {\n  private n = 0;\n  bump(by: number): number { this.n += by; return this.n; }\n}\n")
	brief(t, module, "exports (1):\n  class Counter (1 method: bump)   src/counter.ts:1\n")
}

func TestAnUnreadablePortFileIsAnErrorNotNoPortFile(t *testing.T) {
	_, module := bridged(t, "src/text.ts", text)
	port := filepath.Join(module, "port", "port.go")
	if err := os.Chmod(port, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(port); err == nil {
		t.Skip("this user reads a file without permission")
	}
	if got, err := Text(module); err == nil || !strings.Contains(err.Error(), "port/port.go") {
		t.Errorf("%v\n%s", err, got)
	}
	os.Chmod(port, 0o644)
	if err := os.Remove(port); err != nil {
		t.Fatal(err)
	}
	brief(t, module, "\nport: no port/port.go\n")
}

func TestBriefReadsThePortAsCode(t *testing.T) {
	_, module := bridged(t, "src/text.ts", text)
	port := filepath.Join(module, "port", "port.go")
	write(t, port, `package port

// func ShoutLoud() { panic("go-anything: not ported: a comment") }
/* panic("go-anything: not ported: another") */

type T struct{}

func (T) ShoutLoud() {}

// ShoutLoud is written over several lines.
func ShoutLoud(
	s string, // the text
	times *float64,
) (string, error) {
	return s, nil
}

func first() { panic("go-anything: not ported: first") }

func second() string { panic("later") }
`)
	got := brief(t, module, "    port: func ShoutLoud(s string, times *float64) (string, error)\n", ", 2 stubs left\n")
	if strings.Count(got, "    port: ") != 1 {
		t.Error(got)
	}
	write(t, port, "package port\n\nfunc ShoutLoud(s string, times *float64) (string, error) {\n")
	brief(t, module, "; it does not parse: port/port.go:3:")
}

func TestAFolderThatIsNoPortModuleIsRefused(t *testing.T) {
	if _, err := Text(t.TempDir()); err == nil {
		t.Error("no error")
	}
}
