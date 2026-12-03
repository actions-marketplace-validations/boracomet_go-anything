package ts

import (
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/syntax"
)

// The detector's rules, on inline code snippets: the Go counterpart of the reference's
// `ts/tests.rs` helpers.

func run(t *testing.T, source string) obligations.Surface {
	t.Helper()
	return runAt(t, "src/app.ts", source)
}

func runAt(t *testing.T, path, source string) obligations.Surface {
	t.Helper()
	g, ok := obligations.GrammarOf(path)
	if !ok {
		g = syntax.TypeScript
	}
	tree, err := syntax.Parse(g, []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	return detect(path, []byte(source), tree)
}

// items are the items of a family, sorted, as `scope/name` when the flag has a command.
func items(s obligations.Surface, f obligations.Family) []string {
	out := []string{}
	for _, x := range s.Found {
		if x.Family != f {
			continue
		}
		if x.Scope != "" {
			out = append(out, x.Scope+"/"+x.Name)
		} else {
			out = append(out, x.Name)
		}
	}
	sort.Strings(out)
	return out
}

func reasons(s obligations.Surface, f obligations.Family) []string {
	out := []string{}
	for _, u := range s.Unresolved {
		if u.Family == f {
			out = append(out, u.Reason)
		}
	}
	return out
}

func detail(s obligations.Surface, f obligations.Family, name string) (string, bool) {
	for _, x := range s.Found {
		if x.Family == f && x.Name == name {
			return x.Detail, x.Detail != ""
		}
	}
	return "", false
}

func nothingUnresolved(t *testing.T, s obligations.Surface) {
	t.Helper()
	if len(s.Unresolved) != 0 {
		t.Errorf("unresolved: %+v", s.Unresolved)
	}
}

func eq(t *testing.T, got, want []string, what string) {
	t.Helper()
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func has(s obligations.Surface, f obligations.Family, lib string) bool {
	for _, r := range s.Recognised {
		if r.Family == f && r.Name == lib {
			return true
		}
	}
	return false
}

var env = obligations.Env
