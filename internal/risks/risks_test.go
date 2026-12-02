package risks

import (
	"reflect"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func TestThirtySixRisksWithDistinctTitles(t *testing.T) {
	seen := map[string]Risk{}
	for _, r := range All() {
		if r.Name() == "" || r.Title() == "" || r.Guidance() == "" {
			t.Errorf("risk %d has no name, title or guidance", r)
		}
		if prev, dup := seen[r.Title()]; dup {
			t.Errorf("%s and %s share the title %q", prev.Name(), r.Name(), r.Title())
		}
		seen[r.Title()] = r
	}
	if len(seen) != 36 {
		t.Errorf("%d risks, want 36", len(seen))
	}
}

func TestSeverityWeights(t *testing.T) {
	if Low.Weight() != 1 || Medium.Weight() != 3 || High.Weight() != 6 {
		t.Error("weights must be 1, 3 and 6")
	}
	if StringOffsets.Severity() != High || Exceptions.Severity() != Low || Async.Severity() != Medium {
		t.Error("a severity changed")
	}
}

func TestDetectsCaseFoldsGoWidens(t *testing.T) {
	for _, c := range []struct {
		p, f string
		want bool
	}{
		{"^(ms|secs?)$", "i", true}, {"K", "gi", true}, {"secs?", "iu", false},
		{"secs?", "g", false}, {`\s+\d`, "i", false}, {"abc", "i", false},
	} {
		if got := RegexFoldsDifferently(c.p, c.f); got != c.want {
			t.Errorf("RegexFoldsDifferently(%q, %q) = %v", c.p, c.f, got)
		}
	}
}

func TestFindsRegexUse(t *testing.T) {
	yes := map[core.Lang]string{
		core.LangTS:     "const re = /\\w+/gu;",
		core.LangPython: "import re\n\ndef f(s):\n    return re.sub('a', 'b', s)\n",
	}
	for l, src := range yes {
		if !UsesRegex(l, src) {
			t.Errorf("%s: %q not seen as a regex use", l, src)
		}
	}
	for _, src := range []string{"return s.replace(/[^a-z]/g, '')", "new RegExp(p, 'i')"} {
		if !UsesRegex(core.LangTS, src) {
			t.Errorf("ts: %q", src)
		}
	}
	if UsesRegex(core.LangTS, "const half = a / b / 2;") || UsesRegex(core.LangTS, "// a comment\nconst x = 1;") {
		t.Error("division or a comment read as a regex")
	}
	if UsesRegex(core.LangPython, "import requests\n") {
		t.Error("requests is not re")
	}
}

func TestFindsCompiledPython(t *testing.T) {
	for dec, want := range map[string]string{
		"@njit": "numba", "@numba.jit(nopython=True, cache=True)": "numba",
		"@nb.vectorize(['f8(f8)'])": "numba", "@cuda.jit": "numba", "@cython.cfunc": "Cython",
		"@jax.jit": "JAX", "@functools.lru_cache": "", "@app.jit_route": "",
	} {
		if got := CompiledBy(dec); got != want {
			t.Errorf("CompiledBy(%q) = %q, want %q", dec, got, want)
		}
	}
	src := "import numba\n\n@numba.njit(\n    cache=True,\n)\ndef step(x, dt):\n    return x + dt\n\n@staticmethod\ndef plain():\n    pass\n\n@property\n@njit\ndef energy(s):\n    return s\n"
	want := []CompiledFn{{"step", 6, "numba"}, {"energy", 15, "numba"}}
	if got := PythonCompiled(src); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestClassesThatDifferBetweenEngines(t *testing.T) {
	if !RegexClassesDifferUnicode(`^\d+$`) || !RegexClassesDifferUnicode(`[\w-]+`) || !RegexClassesDifferUnicode(`\bword\b`) {
		t.Error("a Unicode class was missed")
	}
	if RegexClassesDifferUnicode(`\\d`) || RegexClassesDifferUnicode(`[a-z]+\.`) {
		t.Error("an escaped backslash or a plain class was flagged")
	}
	// JS \d \w \b are ASCII, like Go's: only \s differs.
	if RegexClassesDifferJS(`^\d+$`) || RegexClassesDifferJS(`\bword\b`) || !RegexClassesDifferJS(`\s+`) {
		t.Error("JS classes: only \\s differs from Go")
	}
}

func TestUnsupportedRegexFeatures(t *testing.T) {
	for _, c := range []struct {
		p, f string
		want bool
	}{
		{"(?<=a)b", "", true}, {`(a)\1`, "", true}, {"a", "y", true},
		{`[\w\d]+?`, "g", false}, {"(?<name>x)", "d", false}, {`[\1]`, "", false},
	} {
		if got := RegexNeedsFancy(c.p, c.f); got != c.want {
			t.Errorf("RegexNeedsFancy(%q, %q) = %v", c.p, c.f, got)
		}
	}
}
