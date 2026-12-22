package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// line is the command line a call makes, or why it is refused.
func line(t *testing.T, tool, raw string) (string, error) {
	t.Helper()
	found, ok := New(Config{}).tool(tool)
	if !ok {
		t.Fatalf("no tool %s", tool)
	}
	args, err := parseArguments(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := validateToolArgs(tool, args); err != nil {
		return "", err
	}
	argv, err := commandLine(found, args)
	return strings.Join(argv, " "), err
}

func TestTheMeasuringToolsMakeTheirCommandLines(t *testing.T) {
	for _, c := range []struct{ tool, args, want string }{
		{"equiv", `{"module":"go/x-go","base":"main","cases":5}`, "equiv go/x-go --base=main --cases=5 --json"},
		{"mutate", `{"module":"go/x-go","hunt":true}`, "mutate go/x-go --hunt --json"},
		{"profile", `{"root":"go/x-go","hotpath":true}`, "profile go/x-go --hotpath --json"},
		{"worth_it", `{"root":".","target":1.5,"command":["node","b.mjs"]}`, "worth-it . --target=1.5 --json -- node b.mjs"},
	} {
		got, err := line(t, c.tool, c.args)
		if err != nil {
			t.Errorf("%s: %v", c.tool, err)
			continue
		}
		have, want := strings.Fields(got), strings.Fields(c.want)
		for _, w := range want {
			found := false
			for _, h := range have {
				found = found || h == w
			}
			if !found {
				t.Errorf("%s: %q has no %s", c.tool, got, w)
			}
		}
	}
	for _, bad := range []string{`{"root":".","hotpath":true,"command":["node","x"]}`, `{"root":".","hotpath":true,"lang":"ts"}`, `{"root":".","hotpath":true,"pprof":"cpu.pb"}`, `{"root":".","hotpath":false}`} {
		if got, err := line(t, "profile", bad); err == nil {
			t.Errorf("%s was accepted: %s", bad, got)
		}
	}
}

func TestADifferenceFromTheReferencePortIsAFailedVerdict(t *testing.T) {
	for text, want := range map[string]bool{`{"passed":false,"differ":1}`: true, `{"passed":true,"differ":0}`: false} {
		v, err := jsonv.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if failed, has := verdictFailed("equiv", v); !has || failed != want {
			t.Errorf("%s: %v %v", text, failed, has)
		}
	}
}
