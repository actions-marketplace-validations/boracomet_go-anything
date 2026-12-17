package shadow_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/enabletest"
	"github.com/boracomet/go-anything/internal/shadow"
)

func shadowWith(t *testing.T, u *enabletest.Unit, l shadow.Limits) string {
	t.Helper()
	o, err := shadow.ShadowWith(u.Module, "", l)
	if err != nil {
		t.Fatal(err)
	}
	return o.Path
}

// --side-effects: the named export runs on the original alone, the port is never called for it
// (it is not even counted as a compared call), and the others are still compared.
func TestSideEffectsExportsRunOnTheOriginalAlone(t *testing.T) {
	eachLang(t, func(t *testing.T, u *enabletest.Unit) {
		path := shadowWith(t, u, shadow.Limits{SideEffects: []string{"side"}})
		r, out, err := run(t, u, path)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		// Seven calls compared without the limit, three of them differing; side() is one of both.
		if r.Out["side"] != "original" || r.Stats["calls"] != 6 || r.Stats["mismatches"] != 2 {
			t.Errorf("side %v, stats %v", r.Out["side"], r.Stats)
		}
		for _, m := range r.Seen {
			if m["fn"] == "side" {
				t.Errorf("side was compared: %+v", m)
			}
		}
	})
}

// --sample: a share of the calls is compared; 1 compares all of them.
func TestSampleComparesAShareOfTheCalls(t *testing.T) {
	eachLang(t, func(t *testing.T, u *enabletest.Unit) {
		all := shadowWith(t, u, shadow.Limits{Sample: 1})
		r, out, err := run(t, u, all)
		if err != nil || r.Stats["calls"] != 7 {
			t.Fatalf("sample 1: %v %v\n%s", err, r.Stats, out)
		}
		os.RemoveAll(filepath.Join(u.Module, "shadow"))
		few := shadowWith(t, u, shadow.Limits{Sample: 1e-9})
		r, out, err = run(t, u, few)
		if err != nil || r.Stats["calls"] != 0 || r.Out["side"] != "original" {
			t.Fatalf("sample 1e-9: %v %v %v\n%s", err, r.Stats, r.Out["side"], out)
		}
	})
}

// --until: after the instant the original runs alone. The generated module is written with an
// instant that has passed (the command refuses one), and with one far ahead for comparison.
func TestUntilStopsComparingAfterThatDay(t *testing.T) {
	eachLang(t, func(t *testing.T, u *enabletest.Unit) {
		future := shadowWith(t, u, shadow.Limits{Until: "2999-12-31"})
		if r, out, err := run(t, u, future); err != nil || r.Stats["calls"] != 7 {
			t.Fatalf("until 2999: %v %v\n%s", err, r.Stats, out)
		}
		expired := filepath.Join(u.Module, "shadow", "expired", filepath.Base(future))
		if err := shadow.WriteWithUntil(u.Module, expired, "1"); err != nil {
			t.Fatal(err)
		}
		r, out, err := run(t, u, expired)
		if err != nil || r.Stats["calls"] != 0 || r.Out["side"] != "original" {
			t.Fatalf("expired: %v %v %v\n%s", err, r.Stats, r.Out["side"], out)
		}
	})
}

func TestLimitsAreCheckedBeforeAnythingIsWritten(t *testing.T) {
	u := enabletest.New(t, core.LangPython)
	for _, c := range []struct {
		l    shadow.Limits
		want string
	}{
		{shadow.Limits{Sample: 1.5}, "above 0 and at most 1"},
		{shadow.Limits{Until: "31/12/2999"}, "YYYY-MM-DD"},
		{shadow.Limits{Until: "2001-01-01"}, "already past"},
		{shadow.Limits{SideEffects: []string{"sendmail"}}, "names no export or class"},
	} {
		if _, err := shadow.ShadowWith(u.Module, "", c.l); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.l, err, c.want)
		}
	}
	if _, err := os.Stat(filepath.Join(u.Module, "shadow")); err == nil {
		t.Error("a refused shadow wrote something")
	}
}

// GO_ANYTHING_SHADOW_JOURNAL: each mismatching function call is appended in record --inputs
// format; nothing is written without the variable, and a call that matches is not journaled.
func TestTheJournalHoldsTheMismatchingFunctionCalls(t *testing.T) {
	eachLang(t, func(t *testing.T, u *enabletest.Unit) {
		path := write(t, u)
		journal := filepath.Join(t.TempDir(), "j.jsonl")
		if _, out, err := run(t, u, path, "GO_ANYTHING_SHADOW_JOURNAL="+journal); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		data, err := os.ReadFile(journal)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		if len(lines) != 3 {
			t.Fatalf("%d lines:\n%s", len(lines), data)
		}
		got := strings.Join(lines, "\n")
		for _, want := range []string{`"fn":"side","args":[]`, `"fn":"refuse","args":[-3]`, `"fn":"loud","args":["x"]`} {
			if !strings.Contains(got, want) {
				t.Errorf("no line with %s:\n%s", want, got)
			}
		}
		// Without the variable there is no journal.
		if _, _, err := run(t, u, path); err != nil {
			t.Fatal(err)
		}
		again, _ := os.ReadFile(journal)
		if string(again) != string(data) {
			t.Error("the journal grew without the variable being set")
		}
	})
}

// A class named in --side-effects is never constructed or called on the port: nothing is
// reported even though this port answers everything wrong, and callers still get the original's
// answers.
func TestSideEffectsClassIsNeverCalledOnThePort(t *testing.T) {
	enabletest.Need(t, "python3")
	source := "class Stack:\n    def __init__(self, capacity: int = 8):\n        self._items: list[str] = []\n\n" +
		"    def push(self, item: str) -> int:\n        self._items.append(item)\n        return len(self._items)\n"
	root, dir, m := pshUnit(t, "stack.py", source)
	pshStandInPython(t, dir, m, "class Stack:\n    def __init__(self, capacity=8):\n        raise RuntimeError('the port was constructed')\n\n    def push(self, item):\n        return 99\n")
	script := `import json, sys
sys.path.insert(0, sys.argv[1])
import stack_shadow as s
seen = []
s.on_mismatch(seen.append)
st = s.Stack(3)
print(json.dumps({"seen": seen, "pushed": st.push('x'), "calls": s.stats["calls"]}))
`
	for _, c := range []struct {
		side  []string
		seen  int
		calls int
	}{{nil, 1, 0}, {[]string{"Stack"}, 0, 0}} {
		os.RemoveAll(filepath.Join(dir, "shadow"))
		o, err := shadow.ShadowWith(dir, "", shadow.Limits{SideEffects: c.side})
		if err != nil {
			t.Fatal(err)
		}
		out := pshJSON(t, pshRun(t, root, "python3", "-c", script, filepath.Dir(o.Path)))
		if seen, _ := out["seen"].([]any); len(seen) != c.seen || out["pushed"] != float64(1) || out["calls"] != float64(c.calls) {
			t.Errorf("side effects %v: %v", c.side, out)
		}
	}
}

// The journal holds real call arguments: it is created readable by its owner only, and a looser
// file left by an earlier run is tightened.
func TestTheJournalIsReadableByItsOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	eachLang(t, func(t *testing.T, u *enabletest.Unit) {
		path := write(t, u)
		fresh := filepath.Join(t.TempDir(), "fresh.jsonl")
		loose := filepath.Join(t.TempDir(), "loose.jsonl")
		if err := os.WriteFile(loose, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(loose, 0o644); err != nil {
			t.Fatal(err)
		}
		for _, j := range []string{fresh, loose} {
			if _, out, err := run(t, u, path, "GO_ANYTHING_SHADOW_JOURNAL="+j); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			info, err := os.Stat(j)
			if err != nil {
				t.Fatal(err)
			}
			if info.Size() == 0 {
				t.Fatalf("%s is empty", j)
			}
			if perm := info.Mode().Perm(); perm&0o077 != 0 {
				t.Errorf("%s has mode %o, want no group or other access", filepath.Base(j), perm)
			}
		}
	})
}
