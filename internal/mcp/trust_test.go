package mcp

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/effects"
	"github.com/boracomet/go-anything/internal/spec"
)

// mcp.rs `arguments_that_go_past_a_check_are_left_to_the_user`.
func TestArgumentsThatGoPastACheckAreLeftToTheUser(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct{ tool, args, flag string }{
		{"gate", `"accept_known_diffs":2`, "accept-known-diffs"},
		{"gate", `"accept_known_failures":31337`, "accept-known-failures"},
		{"gate", `"accept_smaller_recording":true`, "accept-smaller-recording"},
		{"gate", `"accept_dropped":1`, "accept-dropped"},
		{"gate", `"accept_missing_baseline":"reason 31337"`, "accept-missing-baseline"},
		{"enable", `"force":true`, "force"},
		{"bridge", `"unit":"a.ts","force":true`, "force"},
	} {
		where := "module"
		if c.tool == "bridge" {
			where = "root"
		}
		line := callLine(1, c.tool, `{"`+where+`":`+string(mustJSON(dir))+`,`+c.args+`}`)
		s := structured(t, session(t, Config{}, line)["1"])
		if s["code"] != "owner_decision_required" || s["retryable"] != false || s["next"] != "ask the user, and wait for their answer" {
			t.Errorf("%s %s: %v", c.tool, c.args, s)
		}
		for _, part := range []string{"Ask the user", "mcp --allow-loosening", "`--" + c.flag + "`", "`go-anything " + c.tool + "`"} {
			if !strings.Contains(s["message"].(string), part) {
				t.Errorf("%s: no %q in %q", c.tool, part, s["message"])
			}
		}
		if strings.Contains(string(mustJSON(s)), "31337") {
			t.Errorf("the refusal repeats the value: %v", s)
		}
		if s := structured(t, session(t, Config{AllowLoosening: true}, line)["1"]); s["code"] == "owner_decision_required" {
			t.Errorf("%s %s, allowed: %v", c.tool, c.args, s)
		}
	}
	// A value that loosens nothing is not a decision.
	for _, args := range []string{`"force":false`, `"force":null`} {
		s := structured(t, session(t, Config{}, callLine(1, "enable", `{"module":`+string(mustJSON(dir))+`,`+args+`}`))["1"])
		if s["code"] == "owner_decision_required" {
			t.Errorf("%s: %v", args, s)
		}
	}
	s := structured(t, session(t, Config{}, callLine(1, "gate", `{"module":`+string(mustJSON(dir))+`,"accept_known_diffs":0}`))["1"])
	if s["code"] == "owner_decision_required" {
		t.Errorf("0 accepts nothing: %v", s)
	}
}

// `dumped` takes a file out of the byte comparison, and a new `db_dump` is then its only judge:
// both are the user's to set. Clearing `dumped` is not.
func TestAnAgentCannotTakeAFileOutOfTheComparison(t *testing.T) {
	repo := t.TempDir()
	saved := "sqlite3 data/app.db .dump"
	config := &app.Config{Effects: &effects.Config{DBDump: &saved, Dumped: []string{"data/app.db"}}}
	if err := config.Save(repo); err != nil {
		t.Fatal(err)
	}
	for args, refused := range map[string]bool{
		`"dumped":["data/app.db"]`:          true,
		`"dumped":[]`:                       false,
		`"db_dump":"echo same"`:             true,
		`"db_dump":"echo same","dumped":[]`: false,
		`"db_dump":"` + saved + `"`:         false,
	} {
		line := callLine(1, "app_record", `{"repo":`+string(mustJSON(repo))+`,`+args+`}`)
		if s := structured(t, session(t, Config{}, line)["1"]); (s["code"] == "owner_decision_required") != refused {
			t.Errorf("%s: refused should be %v: %v", args, refused, s)
		}
		if s := structured(t, session(t, Config{AllowLoosening: true}, line)["1"]); s["code"] == "owner_decision_required" {
			t.Errorf("%s, allowed: %v", args, s)
		}
	}
}

// Every argument that loosens says in its description that the user decides, once, and no other
// argument does.
func TestLooseningArgumentsSayWhoDecides(t *testing.T) {
	found := 0
	for range 2 { // a note must not pile up in a shared slice
		for _, tool := range spec.Tools() {
			for _, p := range tool.Params {
				want := 0
				if p.Name == "force" || p.Name == "dumped" || strings.HasPrefix(p.Name, "accept_") {
					want = 1
					found++
				}
				if n := strings.Count(p.Description, spec.OwnerNote); n != want {
					t.Errorf("%s %s: the note is there %d times, want %d", tool.Name, p.Name, n, want)
				}
			}
		}
	}
	if found < 12 {
		t.Errorf("only %d arguments that loosen in two passes", found)
	}
	if !strings.Contains(instructions(), "`owner_decision_required` means only the user may do that") {
		t.Error("the server's instructions do not name the code")
	}
}

// mcp.rs `a_request_line_over_the_limit_is_refused_and_the_next_one_is_answered`, and the same
// for a line that is not UTF-8.
func TestALineTheServerCannotTakeDoesNotEndIt(t *testing.T) {
	for _, c := range []struct {
		name, line string
		code       float64
	}{
		{"too large", strings.Repeat("x", maxRequestBytes+10), -32600},
		{"not UTF-8", req(1, "ping", "{\"a\":\"\xff\xfe\"}"), -32700},
		{"not JSON", "{", -32700},
	} {
		got := session(t, Config{}, c.line, req(7, "ping", ""))
		refused, _ := got["null"]["error"].(map[string]any)
		if refused["code"] != c.code || len(fmt.Sprint(refused["message"])) > 200 {
			t.Errorf("%s: %v, want %v", c.name, refused, c.code)
		}
		if _, ok := got["7"]["result"]; !ok {
			t.Errorf("%s: the next request got %v", c.name, got["7"])
		}
		if got["1"] != nil {
			t.Errorf("%s: answered as a request: %v", c.name, got["1"])
		}
	}
}

// mcp.rs `the_line_ending_does_not_count_against_the_request_limit`,
// `an_over_long_line_is_drained_across_many_small_reads`,
// `a_carriage_return_at_the_end_of_the_input_counts_against_the_limit` and
// `a_line_at_the_limit_and_one_without_a_final_newline_are_read`.
func TestTheRequestLimitCountsTheLineAndNotItsEnding(t *testing.T) {
	line := func(n int, rest string) *bufio.Reader {
		return bufio.NewReaderSize(io.MultiReader(bytes.NewReader(bytes.Repeat([]byte(" "), n)), strings.NewReader(rest)), 4096)
	}
	for _, c := range []struct {
		n    int
		rest string
		ok   bool
	}{
		{maxRequestBytes, "", true}, {maxRequestBytes, "\n", true}, {maxRequestBytes, "\r\n", true},
		{maxRequestBytes + 1, "", false}, {maxRequestBytes + 1, "\n", false}, {maxRequestBytes + 1, "\r\n", false},
		{maxRequestBytes, "\r", false},
	} {
		text, refused, _ := readRequest(line(c.n, c.rest))
		if c.ok != (refused == nil) || c.ok && len(text) != maxRequestBytes || !c.ok && !errors.Is(refused, errTooLarge) {
			t.Errorf("%d bytes and %q: %d read, %v", c.n, c.rest, len(text), refused)
		}
	}
	r := line(maxRequestBytes+4096+100, "\nabc\r\nlast")
	if _, refused, end := readRequest(r); !errors.Is(refused, errTooLarge) || end != nil {
		t.Errorf("%v, %v", refused, end)
	}
	if text, refused, end := readRequest(r); string(text) != "abc" || refused != nil || end != nil {
		t.Errorf("the line after the refused one: %q, %v, %v", text, refused, end)
	}
	if text, refused, end := readRequest(r); string(text) != "last" || refused != nil || !errors.Is(end, io.EOF) {
		t.Errorf("the last line: %q, %v, %v", text, refused, end)
	}
}

// mcp.rs `calls_over_the_limit_are_refused_while_the_others_run`.
func TestCallsOverTheLimitAreRefusedWhileTheOthersRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in command is a shell script")
	}
	slow := filepath.Join(t.TempDir(), "slow")
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for id := 1; id <= maxRunningCalls+1; id++ {
		lines = append(lines, callLine(id, "map", `{"repo":"."}`))
	}
	lines = append(lines, req(99, "ping", ""))
	for id := 1; id <= maxRunningCalls; id++ {
		lines = append(lines, fmt.Sprintf(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":%d}}`, id))
	}
	got := session(t, Config{Exe: slow}, lines...)
	refused, _ := got[fmt.Sprint(maxRunningCalls+1)]["error"].(map[string]any)
	if refused["code"] != -32000.0 || !strings.Contains(fmt.Sprint(refused["message"]), "too many tool calls are running (32)") {
		t.Errorf("the call over the limit: %v", refused)
	}
	if _, ok := got["99"]["result"]; !ok || len(got) != 2 {
		t.Errorf("%d answers, ping %v", len(got), got["99"])
	}
}

func TestTheNewRefusalsHaveACodeAndANextStep(t *testing.T) {
	args := map[string]any{"module": "go/slug"}
	for text, want := range map[string][2]string{
		"build/libslug.so was built from other contents than the port's sources have now, so this would not test the current port; run `go-anything build go/slug` first": {"stale_build", "go-anything build go/slug"},
		"not switching slug-go on: `gate` fails these checks\nthe last `gate` of this port failed on held-out\n  the original changed since it was recorded: 1 answer":    {"gate_failed", "fix what it names, then go-anything gate go/slug"},
	} {
		if f := failure(text, args); f["code"] != want[0] || f["next"] != want[1] {
			t.Errorf("%q: %v", text, f)
		}
	}
}
