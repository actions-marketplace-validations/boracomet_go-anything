package loop

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/agentruns"
)

// stand puts a program of that name first on PATH: it prints the text and exits with the status.
// No coding agent is started by a test.
func stand(t *testing.T, name, prints, status string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "out"), []byte(prints), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\ncat > '" + dir + "/prompt'\ncat '" + dir + "/out'\necho working >&2\nexit " + status + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestClaudeCodesUsageIsReadWithItsSubagentsAndTheAnswerIsPrinted(t *testing.T) {
	need(t)
	stand(t, "claude", `{"type":"result","subtype":"success","is_error":false,"num_turns":7,"result":"Ported <slug>.","earlier_results":["Working on it."],
"usage":{"input_tokens":1,"output_tokens":2,"cache_read_input_tokens":3,"cache_creation_input_tokens":4},
"modelUsage":{"model-b":{"inputTokens":10,"outputTokens":20,"cacheReadInputTokens":300,"cacheCreationInputTokens":40,"costUSD":1.5},"model-a":{"inputTokens":1,"outputTokens":2,"cacheReadInputTokens":3,"cacheCreationInputTokens":4}}}`, "0")
	var said bytes.Buffer
	st, e, err := handOver("claude", t.TempDir(), "port it", &said)
	if err != nil || !st.Success() {
		t.Fatal(st, err)
	}
	want := agentruns.Entry{Agent: "claude", Turns: 7, Models: []string{"model-a", "model-b"}, Tokens: &agentruns.Tokens{Input: 11, Output: 22, CacheRead: 303, CacheWrite: 44}}
	if !reflect.DeepEqual(e, want) {
		t.Errorf("%+v %+v", e, e.Tokens)
	}
	if got := said.String(); !strings.Contains(got, "Working on it.\nPorted <slug>.\n") || strings.Contains(got, "modelUsage") {
		t.Errorf("%q", got)
	}
}

func TestAnAnswerWithoutUsageIsPrintedAsItIsAndTheTokensStayUnknown(t *testing.T) {
	need(t)
	for _, prints := range []string{"I ported it.\n", `{"type":"result","result":"I ported it."}`, `{"other":"I ported it."}`} {
		stand(t, "claude", prints, "0")
		var said bytes.Buffer
		_, e, err := handOver("claude", t.TempDir(), "port it", &said)
		if err != nil || e.Tokens != nil || !strings.Contains(said.String(), "I ported it.") {
			t.Errorf("%s: %+v %v %q", prints, e.Tokens, err, said.String())
		}
	}
	// A turn that failed was still paid for.
	stand(t, "claude", `{"type":"result","is_error":true,"result":"limit","usage":{"input_tokens":5,"output_tokens":6}}`, "1")
	st, e, err := handOver("claude", t.TempDir(), "port it", &bytes.Buffer{})
	if err != nil || st.Success() || e.Tokens == nil || *e.Tokens != (agentruns.Tokens{Input: 5, Output: 6}) {
		t.Errorf("%v %+v %v", st, e, err)
	}
}

func TestCodexIsReadLineByLine(t *testing.T) {
	need(t)
	stand(t, "codex", `{"type":"thread.started","thread_id":"x"}
{"type":"item.started","item":{"type":"command_execution","command":"go build ./..."}}
{"type":"item.completed","item":{"type":"agent_message","text":"Done."}}
{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":60,"output_tokens":9,"reasoning_output_tokens":4}}
a line that is no event
{"type":"turn.completed","usage":{"input_tokens":10,"cached_input_tokens":0,"output_tokens":1}}`, "0")
	var said bytes.Buffer
	_, e, err := handOver("codex", t.TempDir(), "port it", &said)
	if err != nil || e.Tokens == nil || *e.Tokens != (agentruns.Tokens{Input: 50, CacheRead: 60, Output: 10}) {
		t.Errorf("%+v %v", e, err)
	}
	for _, want := range []string{"$ go build ./...\n", "Done.\n", "a line that is no event\n"} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("%q is not in %q", want, said.String())
		}
	}
}

func TestAnAgentOfTheUsersOwnIsNotNamedAndOneThatIsNotThereIsNotRecorded(t *testing.T) {
	need(t)
	var said bytes.Buffer
	_, e, err := handOver("echo my secret agent", t.TempDir(), "port it", &said)
	if err != nil || !reflect.DeepEqual(e, agentruns.Entry{Agent: "other"}) || said.String() != "my secret agent\n" {
		t.Errorf("%+v %v %q", e, err, said.String())
	}
	if _, e, err := handOver("/no/such/agent", t.TempDir(), "port it", &said); err == nil || e.Agent != "" {
		t.Errorf("%+v %v", e, err)
	}
	// Own arguments: go-anything changes nothing about them, so it cannot read the usage.
	if got := agentName("claude --model x"); got != "other" {
		t.Error(got)
	}
}
