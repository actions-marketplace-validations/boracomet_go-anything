package block

import (
	"strings"
	"testing"
)

const sample = "# >>> go-anything: fuzzy-go is on. `go-anything disable x` removes this block.\nx = 1\n# <<< go-anything: fuzzy-go\n"

func named(module string) string { return strings.ReplaceAll(sample, "fuzzy-go", module) }

func TestPythonGoesBeforeTheMainGuardAndComesOutByteForByte(t *testing.T) {
	text := "def f(a):\n    return a\n\nif __name__ == \"__main__\":\n    print(f(1))\n"
	on := Insert(text, sample, Python)
	if strings.Index(on, "x = 1") > strings.Index(on, "if __name__") {
		t.Fatalf("the block is after the guard:\n%s", on)
	}
	if got, ok := Remove(on, "fuzzy-go"); !ok || got != text {
		t.Fatalf("Remove = %q, %v", got, ok)
	}
	if _, ok := Remove(text, "fuzzy-go"); ok {
		t.Fatal("Remove found a block in a file without one")
	}
}

func TestFilesComeBackTheSameWhateverTheirEnds(t *testing.T) {
	for name, text := range map[string]string{
		"no final newline": "def f(a):\n    return a",
		"final newline":    "def f(a):\n    return a\n",
		"two newlines":     "def f(a):\n    return a\n\n",
		"CRLF":             "def f(a):\r\n    return a\r\n",
		"CRLF, no newline": "def f(a):\r\n    return a",
		"empty":            "",
		"one line":         "x",
		"only newlines":    "\n\n",
		"CR alone":         "a\rb\r",
	} {
		for lang, spelled := range map[Lang]string{Python: "python", JS: "js"} {
			on := Insert(text, sample, lang)
			if text != "" && on == text {
				t.Errorf("%s/%s: nothing was inserted", name, spelled)
			}
			if got, ok := Remove(on, "fuzzy-go"); !ok || got != text {
				t.Errorf("%s/%s: Remove = %q, want %q", name, spelled, got, text)
			}
			if got := Original(on); got != text {
				t.Errorf("%s/%s: Original = %q, want %q", name, spelled, got, text)
			}
		}
	}
}

func TestAFileWithoutAFinalNewlineGetsItBackTheSame(t *testing.T) {
	text := "def f(a):\n    return a"
	on := Insert(text, sample, Python)
	if !strings.Contains(on, EOFNote) {
		t.Fatalf("the added newline is not marked:\n%s", on)
	}
	if got, _ := Remove(on, "fuzzy-go"); got != text {
		t.Fatalf("Remove = %q", got)
	}
}

func TestBlocksSwitchedOffInEitherOrderGiveTheFileBack(t *testing.T) {
	for _, text := range []string{"def f(a):\n    return a\n\ndef g(a):\n    return a", "def f(a):\n    return a\n"} {
		other := named("other-go")
		both := Insert(Insert(text, sample, Python), other, Python)
		for _, order := range [][2]string{{"fuzzy-go", "other-go"}, {"other-go", "fuzzy-go"}} {
			one, ok := Remove(both, order[0])
			if !ok {
				t.Fatalf("no block of %s", order[0])
			}
			got, ok := Remove(one, order[1])
			if !ok || got != text {
				t.Errorf("remove %v: %q, want %q", order, got, text)
			}
		}
		if got := Original(both); got != text {
			t.Errorf("Original of two blocks = %q, want %q", got, text)
		}
	}
}

func TestJSGoesAfterTheShebangAndUseStrict(t *testing.T) {
	text := "#!/usr/bin/env node\n'use strict'\nfunction f(a) { return a }\nmodule.exports = { f }\n"
	blk := strings.ReplaceAll(sample, "#", "//")
	on := Insert(text, blk, JS)
	if !strings.HasPrefix(on, "#!/usr/bin/env node\n'use strict'\n// >>>") {
		t.Fatalf("the block is in the wrong place:\n%s", on)
	}
	if got, _ := Remove(on, "fuzzy-go"); got != text {
		t.Fatalf("Remove = %q", got)
	}
}

func TestLineStartsLeavesOutTheEndOfAFinalNewline(t *testing.T) {
	for text, want := range map[string][]int{"": nil, "a": {0}, "a\nbc": {0, 2}, "a\nbc\n": {0, 2}, "\n\n": {0, 1}} {
		got := lineStarts(text)
		if len(got) != len(want) {
			t.Errorf("lineStarts(%q) = %v, want %v", text, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("lineStarts(%q) = %v, want %v", text, got, want)
			}
		}
	}
}

func TestFindSpansTheStartLineToTheEndOfTheEndLine(t *testing.T) {
	text := "a = 0\n" + sample + "b = 2\n"
	at := len("a = 0\n")
	start, end, added, ok := Find(text, "fuzzy-go")
	if !ok || start != at || end != at+len(sample) || added {
		t.Fatalf("Find = %d, %d, %v, %v", start, end, added, ok)
	}
	if got, _ := Remove(text, "fuzzy-go"); got != "a = 0\nb = 2\n" {
		t.Fatalf("Remove = %q", got)
	}
}

func TestFindAtTheEndWithoutAFinalNewlineReportsTheNote(t *testing.T) {
	start := strings.Replace(sample, "block.\n", "block."+EOFNote+"\n", 1)
	text := "a = 0\n" + strings.TrimSuffix(start, "\n")
	s, e, added, ok := Find(text, "fuzzy-go")
	if !ok || s != len("a = 0\n") || e != len(text) || !added {
		t.Fatalf("Find = %d, %d, %v, %v", s, e, added, ok)
	}
}

func TestFindNeedsThisModuleAndBothEnds(t *testing.T) {
	if _, _, _, ok := Find(named("other-go"), "fuzzy-go"); ok {
		t.Error("found fuzzy-go in other-go's block")
	}
	if _, _, _, ok := Find(named("other-go"), "other-go"); !ok {
		t.Error("did not find other-go's block")
	}
	if _, _, _, ok := Find(strings.SplitAfter(sample, "\n")[0]+"x = 1\n", "fuzzy-go"); ok {
		t.Error("found a block without an end line")
	}
	if _, _, _, ok := Find("x = 1\n", "fuzzy-go"); ok {
		t.Error("found a block in a file without one")
	}
	// A longer module name does not stand for a shorter one.
	if _, _, _, ok := Find(named("my-fuzzy-go"), "fuzzy-go"); ok {
		t.Error("found fuzzy-go in my-fuzzy-go's block")
	}
}

func TestTheKillSwitchIsTheModuleNameInUpperCase(t *testing.T) {
	for module, want := range map[string]string{
		"textkit-go":  "GO_ANYTHING_UNIT_TEXTKIT",
		"dedupe-go":   "GO_ANYTHING_UNIT_DEDUPE",
		"my.pkg-go":   "GO_ANYTHING_UNIT_MY_PKG",
		"plain":       "GO_ANYTHING_UNIT_PLAIN",
		"unit_x-go":   "GO_ANYTHING_UNIT_UNIT_X",
		"9lives-go":   "GO_ANYTHING_UNIT_9LIVES",
		"Mixed_Go-go": "GO_ANYTHING_UNIT_MIXED_GO",
	} {
		if got := KillSwitch(module); got != want {
			t.Errorf("KillSwitch(%q) = %q, want %q", module, got, want)
		}
	}
}
