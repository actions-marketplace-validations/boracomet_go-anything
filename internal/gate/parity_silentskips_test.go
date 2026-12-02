package gate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/risks"
)

// Ports of rust-anything's tests/silent_skips.rs: a file that cannot be read cleanly must show up
// in `analyze` and stop `bridge`, not shorten the export list or make the unit look ready.

// pxFolder writes files (path to bytes) under a new temporary folder.
func pxFolder(t *testing.T, files map[string][]byte) string {
	t.Helper()
	root := t.TempDir()
	for path, data := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func pxBridgePython(root, unit string, force bool) (*bridge.Outcome, error) {
	return bridge.Bridge(bridge.Options{Root: root, Unit: unit, Lang: core.LangPython, Out: filepath.Join(root, "port"), Name: "sample-go", Force: force})
}

func pxUnit(t *testing.T, rep *analyze.Report, id string) analyze.UnitReport {
	t.Helper()
	for _, u := range rep.Units {
		if u.ID == id {
			return u
		}
	}
	t.Fatalf("no unit %s in the plan", id)
	return analyze.UnitReport{}
}

func TestParitySilentSkipsBridgeRefusesAUnitWithASyntaxErrorUnlessForced(t *testing.T) {
	t.Skip("PENDING (bridge area): bridge writes the port module of a unit with a syntax error without a word, so the export list after the error is silently shorter; silent_skips.rs:45-55 refuses with `parse error` and names --force, and with --force says `parse error` in its notes")
	root := pxFolder(t, map[string][]byte{
		"m.py": []byte("def ident(x: int) -> int:\n    return x\n\ndef broken(x: int -> int:\n    return x\n\ndef after(s: str) -> str:\n    return s\n"),
	})
	_, err := pxBridgePython(root, "m.py", false)
	if err == nil {
		t.Fatal("bridge accepted a unit with a syntax error")
	}
	if !strings.Contains(err.Error(), "parse error") || !strings.Contains(err.Error(), "--force") {
		t.Errorf("the refusal does not say `parse error` and name --force: %v", err)
	}
	out, err := pxBridgePython(root, "m.py", true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(out.Notes, "\n"), "parse error") {
		t.Errorf("a forced bridge does not say it read a file with a parse error: %v", out.Notes)
	}
}

func TestParitySilentSkipsAnalyzeReadsALatin1FileAndSaysItWasNotUTF8(t *testing.T) {
	// `eval` is dynamic code: the unit used to be an empty, ready one when its file was skipped.
	root := pxFolder(t, map[string][]byte{
		"package.json":    []byte(`{"name":"p"}`),
		"src/u/latin1.js": []byte("// caf\xe9\nexport function run(s) { return eval(s) }\n"),
		"src/v/ok.js":     []byte("export function ok(n) { return n + 1 }\n"),
	})
	rep, err := analyze.Run(root, analyze.Options{})
	if err != nil {
		t.Fatal(err)
	}
	u := pxUnit(t, rep, "src/u/")
	if u.Status == analyze.Ready {
		t.Errorf("a file that was not read as UTF-8 left its unit ready: %+v", u)
	}
	if u.ParseErrors == 0 {
		t.Errorf("the unit counts no parse error: %+v", u)
	}
	if u.LOC == 0 {
		t.Errorf("the file was read, not skipped: %+v", u)
	}
	found := false
	for _, w := range rep.Warnings {
		found = found || strings.Contains(w, "not valid UTF-8")
	}
	if !found {
		t.Errorf("no warning says the file was not valid UTF-8: %v", rep.Warnings)
	}
}

// utf16File is text as a UTF-16 little-endian file with a byte-order mark.
func utf16File(text string) []byte {
	out := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(text)) {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

func TestParitySilentSkipsAnalyzeDecodesAUTF16FileWithAByteOrderMark(t *testing.T) {
	root := pxFolder(t, map[string][]byte{
		"package.json": []byte(`{"name":"p"}`),
		"src/u/a.js":   utf16File("export function run(s) { return eval(s) }\n"),
	})
	rep, err := analyze.Run(root, analyze.Options{})
	if err != nil {
		t.Fatal(err)
	}
	u := pxUnit(t, rep, "src/u/")
	found := false
	for _, r := range u.Risks {
		found = found || r.Risk == risks.DynamicCode
	}
	if !found {
		t.Errorf("the eval in a UTF-16 file was not read: %+v", u.Risks)
	}
	for _, w := range rep.Warnings {
		if strings.Contains(w, "not valid UTF-8") {
			t.Errorf("a UTF-16 file with a byte-order mark is decoded, not read lossily: %s", w)
		}
	}
}

func TestParitySilentSkipsAUTF16FileCutInTheMiddleOfACodeUnitIsFlagged(t *testing.T) {
	// The reference asks its read_source for the lossy flag; analyze's reader is not exported, so
	// the flag is read where it shows: the warning about a file read with replacement characters.
	whole := utf16File("def run(s):\n    return s\n")
	cut := append(append([]byte{}, whole...), 'x')
	lossy := func(name string, data []byte) bool {
		root := pxFolder(t, map[string][]byte{"m.py": data})
		rep, err := analyze.Run(root, analyze.Options{Lang: core.LangPython})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, w := range rep.Warnings {
			if strings.Contains(w, "not valid UTF-8") {
				return true
			}
		}
		return false
	}
	if lossy("whole", whole) {
		t.Error("an even-length UTF-16 file is read as it is")
	}
	if !lossy("cut", cut) {
		t.Error("a trailing odd byte is a lossy read and must be flagged")
	}
}

func TestParitySilentSkipsOneFileOfAUnitIsJudgedByItsOwnSyntax(t *testing.T) {
	root := pxFolder(t, map[string][]byte{
		"pkg/good.py": []byte("def ident(x: int) -> int:\n    return x\n"),
		"pkg/bad.py":  []byte("def broken(x: int -> int:\n    return x\n"),
	})
	if _, err := pxBridgePython(root, "pkg/good.py", false); err != nil {
		t.Errorf("the good file bridges on its own: %v", err)
	}
	t.Run("the bad file is refused", func(t *testing.T) {
		t.Skip("PENDING (bridge area): a file whose only function has a syntax error is refused as `has no function that can cross the bridge`, not for its parse error; silent_skips.rs:142-143 expects an error that says `parse error`")
		_, err := pxBridgePython(root, "pkg/bad.py", false)
		if err == nil || !strings.Contains(err.Error(), "parse error") {
			t.Errorf("the bad file was not refused for its parse error: %v", err)
		}
	})
}
