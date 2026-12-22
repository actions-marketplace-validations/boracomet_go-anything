package loop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/boracomet/go-anything/internal/agentruns"
	"github.com/boracomet/go-anything/internal/process"
)

// AgentCommand is the agent's command line: `claude` and `codex` run headless with edits allowed
// in the port module, and report their usage as JSON; anything else runs as given, reading the
// prompt on stdin.
func AgentCommand(agent string) (*exec.Cmd, error) {
	words := strings.Fields(agent)
	if len(words) == 0 {
		return nil, errors.New("--agent is empty")
	}
	program, args := words[0], words[1:]
	switch agentName(agent) {
	case "claude":
		args = []string{"-p", "--permission-mode", "acceptEdits", "--output-format", "json", "--allowedTools", "Bash(go:*)", "Bash(go-anything:*)"}
	case "codex":
		// `--full-auto` stood for this sandbox; codex 0.177 no longer takes it.
		args = []string{"exec", "--json", "--sandbox", "workspace-write", "-"}
	}
	return exec.Command(program, args...), nil
}

// agentName is `claude` or `codex` when go-anything chose the arguments, else `other`.
func agentName(agent string) string {
	if words := strings.Fields(agent); len(words) == 1 && (words[0] == "claude" || words[0] == "codex") {
		return words[0]
	}
	return "other"
}

// handOver runs the agent once on the prompt in the module. The entry holds what it reported to
// have used, and is empty when the agent could not be started; progress gets what it said, as it does when no usage is asked for.
func handOver(agent, moduleDir, prompt string, progress io.Writer) (*os.ProcessState, agentruns.Entry, error) {
	e := agentruns.Entry{Agent: agentName(agent)}
	cmd, err := AgentCommand(agent)
	if err != nil {
		return nil, e, err
	}
	cmd.Dir = moduleDir
	if e.Agent != "other" { // its two streams are then copied side by side
		progress = &oneAtATime{to: progress}
	}
	cmd.Stdout, cmd.Stderr = progress, progress
	var finish func()
	switch e.Agent {
	case "claude":
		var out bytes.Buffer
		cmd.Stdout = &out
		finish = func() { readClaude(out.Bytes(), &e, progress) }
	case "codex":
		events := &codexEvents{entry: &e, to: progress}
		cmd.Stdout = events
		finish = events.close
	}
	if finish != nil {
		cmd.WaitDelay = 2 * time.Second // a server the agent left behind may hold the pipe
	}
	st, err := process.StatusWithInput(cmd, []byte(prompt), process.Tests)
	if cmd.Process == nil {
		return nil, agentruns.Entry{}, err
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if finish != nil {
		finish()
	}
	return st, e, err
}

// oneAtATime is a writer two goroutines may use.
type oneAtATime struct {
	mu sync.Mutex
	to io.Writer
}

func (w *oneAtATime) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.to.Write(p)
}

// readClaude reads the one JSON object of `claude -p --output-format json` and prints the answers
// in it. modelUsage counts subagents too; usage, all an older version has, does not.
func readClaude(out []byte, e *agentruns.Entry, to io.Writer) {
	var r struct {
		Type    string   `json:"type"`
		Result  string   `json:"result"`
		Earlier []string `json:"earlier_results"`
		Turns   int      `json:"num_turns"`
		Usage   *struct {
			Input      int64 `json:"input_tokens"`
			Output     int64 `json:"output_tokens"`
			CacheRead  int64 `json:"cache_read_input_tokens"`
			CacheWrite int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
		Models map[string]struct {
			Input      int64 `json:"inputTokens"`
			Output     int64 `json:"outputTokens"`
			CacheRead  int64 `json:"cacheReadInputTokens"`
			CacheWrite int64 `json:"cacheCreationInputTokens"`
		} `json:"modelUsage"`
	}
	if json.Unmarshal(out, &r) != nil || r.Type != "result" {
		to.Write(out)
		return
	}
	for _, text := range append(r.Earlier, r.Result) {
		if text != "" {
			fmt.Fprintln(to, text)
		}
	}
	e.Turns = r.Turns
	var t agentruns.Tokens
	for _, name := range slices.Sorted(maps.Keys(r.Models)) {
		m := r.Models[name]
		e.Models = append(e.Models, name)
		t.Input += m.Input
		t.Output += m.Output
		t.CacheRead += m.CacheRead
		t.CacheWrite += m.CacheWrite
	}
	if len(r.Models) == 0 && r.Usage != nil {
		t = agentruns.Tokens{Input: r.Usage.Input, Output: r.Usage.Output, CacheRead: r.Usage.CacheRead, CacheWrite: r.Usage.CacheWrite}
	}
	if t != (agentruns.Tokens{}) {
		e.Tokens = &t
	}
}

// codexEvents reads the JSON lines of `codex exec --json` as they come: it prints what the agent
// says and runs, and adds up the usage of its turns. Any other line is printed as it is.
type codexEvents struct {
	entry *agentruns.Entry
	to    io.Writer
	rest  []byte
}

func (c *codexEvents) Write(p []byte) (int, error) {
	c.rest = append(c.rest, p...)
	for {
		i := bytes.IndexByte(c.rest, '\n')
		if i < 0 {
			return len(p), nil
		}
		c.line(c.rest[:i])
		c.rest = c.rest[i+1:]
	}
}

func (c *codexEvents) close() {
	if len(c.rest) > 0 {
		c.line(c.rest)
		c.rest = nil
	}
}

func (c *codexEvents) line(line []byte) {
	var ev struct {
		Type    string `json:"type"`
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
		Item struct {
			Type    string `json:"type"`
			Text    string `json:"text"`
			Command string `json:"command"`
		} `json:"item"`
		Usage *struct {
			Input  int64 `json:"input_tokens"` // the cached ones included
			Cached int64 `json:"cached_input_tokens"`
			Output int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(line, &ev) != nil || ev.Type == "" {
		fmt.Fprintf(c.to, "%s\n", line)
		return
	}
	switch {
	case ev.Type == "item.completed" && ev.Item.Type == "agent_message":
		fmt.Fprintln(c.to, ev.Item.Text)
	case ev.Type == "item.started" && ev.Item.Type == "command_execution":
		fmt.Fprintln(c.to, "$ "+ev.Item.Command)
	case ev.Type == "error":
		fmt.Fprintln(c.to, "error: "+ev.Message)
	case ev.Type == "turn.failed":
		fmt.Fprintln(c.to, "error: "+ev.Error.Message)
	case ev.Type == "turn.completed" && ev.Usage != nil:
		if c.entry.Tokens == nil {
			c.entry.Tokens = &agentruns.Tokens{}
		}
		t := c.entry.Tokens
		t.Input += max(ev.Usage.Input-ev.Usage.Cached, 0)
		t.CacheRead += ev.Usage.Cached
		t.Output += ev.Usage.Output
	}
}
