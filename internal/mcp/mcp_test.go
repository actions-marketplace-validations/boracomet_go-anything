package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// exe is the real go-anything binary, built once: the tools run it, as they do in production.
var exe string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "go-anything-mcp-test")
	if err != nil {
		panic(err)
	}
	exe = filepath.Join(dir, "go-anything")
	build := exec.Command("go", "build", "-o", exe, "../../cmd/go-anything")
	if out, err := build.CombinedOutput(); err != nil {
		os.Stderr.Write(out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// lockedBuffer is an output two goroutines write to.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// session sends the lines to a server over a pipe and returns every message it answered, by id
// (progress notifications under "").
func session(t *testing.T, cfg Config, lines ...string) map[string]map[string]any {
	t.Helper()
	if cfg.Exe == "" {
		cfg.Exe = exe
	}
	if cfg.Version == "" {
		cfg.Version = "test"
	}
	var out lockedBuffer
	if err := New(cfg).Serve(strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		key := ""
		if id, ok := m["id"]; ok {
			key = string(mustJSON(id))
		}
		got[key] = m
	}
	return got
}

func mustJSON(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

func req(id int, method, params string) string {
	if params == "" {
		params = "{}"
	}
	return `{"jsonrpc":"2.0","id":` + string(mustJSON(id)) + `,"method":"` + method + `","params":` + params + `}`
}

func callLine(id int, tool string, args string) string {
	return req(id, "tools/call", `{"name":"`+tool+`","arguments":`+args+`}`)
}

func resultOf(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	r, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", m)
	}
	return r
}

func structured(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	s, ok := resultOf(t, m)["structuredContent"].(map[string]any)
	if !ok {
		t.Fatalf("no structuredContent: %v", m)
	}
	return s
}

var wantTools = []string{"analyze", "bridge", "refresh", "record", "explore", "build", "diff", "profile", "go", "enable", "disable", "report",
	"bench", "fuzz", "shadow", "map", "result", "obligations", "obligations_check", "obligations_fallbacks", "log", "rules", "package", "gate", "selftest", "app_record", "app_replay",
	"app_lift", "app_drift", "app_front_door", "app_wire", "new", "spec_check",
	"skills", "deps", "security", "app_capture", "app_inspect", "app_shadow", "app_shadow_replay", "app_client_check",
	"mutate", "equiv", "worth_it", "confidence", "next", "app_report", "explain", "cases", "contract", "projects", "coverage", "drift"}

func TestInitializeAndToolList(t *testing.T) {
	got := session(t, Config{},
		req(1, "initialize", `{"protocolVersion":"2025-03-26"}`),
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		req(2, "tools/list", ""),
		req(3, "ping", ""),
		req(4, "nope", ""),
		req(5, "initialize", `{"protocolVersion":"1999-01-01"}`))
	init := resultOf(t, got["1"])
	if init["protocolVersion"] != "2025-03-26" || resultOf(t, got["5"])["protocolVersion"] != ProtocolVersion {
		t.Fatalf("version negotiation: %v", init)
	}
	if init["serverInfo"].(map[string]any)["name"] != "go-anything" {
		t.Fatalf("%v", init["serverInfo"])
	}
	caps := init["capabilities"].(map[string]any)
	if _, ok := caps["extensions"].(map[string]any)["io.modelcontextprotocol/skills"]; !ok || caps["resources"] == nil || caps["prompts"] == nil {
		t.Fatalf("%v", caps)
	}
	var names []string
	byName := map[string]map[string]any{}
	for _, tool := range resultOf(t, got["2"])["tools"].([]any) {
		m := tool.(map[string]any)
		names = append(names, m["name"].(string))
		byName[m["name"].(string)] = m
		if m["title"] == nil || m["description"] == "" {
			t.Fatalf("%v", m)
		}
		a := m["annotations"].(map[string]any)
		for _, hint := range []string{"readOnlyHint", "destructiveHint", "idempotentHint", "openWorldHint"} {
			if _, ok := a[hint].(bool); !ok {
				t.Fatalf("%s %s", m["name"], hint)
			}
		}
	}
	if strings.Join(names, ",") != strings.Join(wantTools, ",") {
		t.Fatalf("tools %v", names)
	}
	// What reads and what writes.
	hint := func(tool, h string) bool { return byName[tool]["annotations"].(map[string]any)[h].(bool) }
	for _, n := range []string{"analyze", "map", "log", "projects"} {
		if !hint(n, "readOnlyHint") || hint(n, "openWorldHint") {
			t.Fatalf("%s should only read", n)
		}
	}
	for _, n := range []string{"record", "diff", "gate", "shadow", "bench", "fuzz", "build"} {
		if hint(n, "readOnlyHint") || !hint(n, "openWorldHint") {
			t.Fatalf("%s should run the original", n)
		}
	}
	for _, n := range []string{"enable", "disable"} {
		if !hint(n, "destructiveHint") {
			t.Fatalf("%s edits the user's sources", n)
		}
	}
	if hint("bridge", "destructiveHint") {
		t.Fatal("bridge is not destructive")
	}
	if got["3"]["result"] == nil || got["4"]["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("%v %v", got["3"], got["4"])
	}
	// The schema keeps the order of the command's arguments and lists the required ones.
	schema := byName["bridge"]["inputSchema"].(map[string]any)
	if r := schema["required"].([]any); len(r) != 2 || r[0] != "root" || r[1] != "unit" {
		t.Fatalf("%v", r)
	}
	bridge, _ := (&Server{}).tool("bridge")
	if !strings.Contains(string(mustJSON(toolEntry(bridge))), `"properties":{"root":{"type":"string"`) {
		t.Fatal("property order lost")
	}
}

func TestOnlyToolsWhoseCommandExistAreOffered(t *testing.T) {
	got := session(t, Config{HasCommand: func(p []string) bool { return p[0] == "gate" || p[0] == "log" }}, req(1, "tools/list", ""))
	tools := resultOf(t, got["1"])["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("%v", tools)
	}
	bad := session(t, Config{HasCommand: func([]string) bool { return false }}, callLine(2, "gate", `{"module":"."}`))
	if s := structured(t, bad["2"]); s["code"] != "unknown_tool" {
		t.Fatalf("%v", s)
	}
}

func TestBadArgumentsAreRefusedByName(t *testing.T) {
	cases := []struct{ tool, args, text string }{
		{"gate", `{}`, "missing `module`"},
		{"gate", `{"module":null}`, "missing `module`"},
		{"bridge", `{"root":".","unit":5}`, "`unit` must be a string, not 5"},
		{"gate", `{"module":".","held_out_cases":-1}`, "`held_out_cases` must be a non-negative integer, not -1"},
		{"gate", `{"module":".","held_out_cases":"50"}`, "`held_out_cases` must be a non-negative integer"},
		{"fuzz", `{"module":".","seed":1.5}`, "`seed` must be a non-negative integer"},
		{"fuzz", `{"module":".","time":"10"}`, "`time` must be a number"},
		{"fuzz", `{"module":".","keep":"some"}`, "`keep` must be \"mismatches\" or \"all\", not \"some\""},
		{"analyze", `{"root":".","lang":"cobol"}`, "`lang` must be \"python\" or \"ts\""},
		{"gate", `{"module":".","accept_smaller_recording":"yes"}`, "`accept_smaller_recording` must be a boolean"},
		{"bridge", `{"root":".","unit":"x","keep":"add"}`, "`keep` must be an array of strings"},
		{"rules", `{"root":".","add":["a",null]}`, "`add` must be an array of strings"},
		{"gate", `{"module":".","float_tolerance":1}`, "`float_tolerance` is not an argument of `gate`"},
	}
	for i, c := range cases {
		got := session(t, Config{}, callLine(i+1, c.tool, c.args))
		m := got[string(mustJSON(i+1))]
		r := resultOf(t, m)
		if r["isError"] != true {
			t.Fatalf("%s %s: %v", c.tool, c.args, r)
		}
		s := structured(t, m)
		if !strings.Contains(s["message"].(string), c.text) || s["code"] != "invalid_arguments" || s["retryable"] != false {
			t.Fatalf("%s %s: %v", c.tool, c.args, s)
		}
		if r["content"].([]any)[0].(map[string]any)["text"] != s["message"] {
			t.Fatal("message differs from text")
		}
	}
	got := session(t, Config{}, callLine(1, "nope", `{}`))
	if s := structured(t, got["1"]); s["code"] != "unknown_tool" || s["next"] != "call tools/list for the tool names" {
		t.Fatalf("%v", s)
	}
	got = session(t, Config{}, req(1, "tools/call", `{"name":"gate","arguments":"x"}`))
	if s := structured(t, got["1"]); s["code"] != "invalid_arguments" {
		t.Fatalf("%v", s)
	}
}

func TestCommandLineEncoding(t *testing.T) {
	s := &Server{}
	tool, _ := s.tool("record")
	args, _ := parseArguments(json.RawMessage(`{"module":"-odd dir","cases":7,"float_tolerance":1e-9,"ignore_key_order":false,"messages":true,"node_args":["--a","--b"],"inputs":"-x.jsonl"}`))
	got, err := commandLine(tool, args)
	if err != nil {
		t.Fatal(err)
	}
	// `record` gives `--` its own meaning (the test command follows it), so the module goes
	// before it, and a module path that starts with a dash is written so it stays a path.
	want := "record --cases=7 --inputs=-x.jsonl --float-tolerance=1e-09 --no-ignore-key-order --messages --node-arg=--a --node-arg=--b ./-odd dir"
	if strings.Join(got, " ") != want {
		t.Fatalf("\n got %s\nwant %s", strings.Join(got, " "), want)
	}
	args, _ = parseArguments(json.RawMessage(`{"module":"go/m-go","test_command":["npx","jest","--runInBand"],"pin_clock":false,"sandbox":true}`))
	got, err = commandLine(tool, args)
	if err != nil {
		t.Fatal(err)
	}
	want = "record --from-tests --no-pin-clock --sandbox go/m-go -- npx jest --runInBand"
	if strings.Join(got, " ") != want {
		t.Fatalf("\n got %s\nwant %s", strings.Join(got, " "), want)
	}
	for _, bad := range []string{`{"module":"m","test_command":"pytest"}`, `{"module":"m","test_command":["pytest",""]}`, `{"module":"m","test_command":[1]}`} {
		args, _ = parseArguments(json.RawMessage(bad))
		if _, err := commandLine(tool, args); err == nil || !strings.Contains(err.Error(), "`test_command` must be an array") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	// `go` and `profile` take their workload after `--` with no option before it.
	goTool, _ := s.tool("go")
	args, _ = parseArguments(json.RawMessage(`{"root":".","command":["python3","app.py"],"agent":"claude","rounds":2}`))
	got, err = commandLine(goTool, args)
	if err != nil {
		t.Fatal(err)
	}
	if want = "go --agent=claude --rounds=2 --json . -- python3 app.py"; strings.Join(got, " ") != want {
		t.Fatalf("\n got %s\nwant %s", strings.Join(got, " "), want)
	}
	pkg, _ := s.tool("package")
	args, _ = parseArguments(json.RawMessage(`{"module":"go/m-go","name":"m-fast","version":"2.0.0","out":"dist/m","dry_run":true}`))
	got, err = commandLine(pkg, args)
	if err != nil || strings.Join(got, " ") != "package --name=m-fast --version=2.0.0 --out=dist/m --dry-run --json -- go/m-go" {
		t.Fatalf("%v %v", got, err)
	}
	gate, _ := s.tool("gate")
	args, _ = parseArguments(json.RawMessage(`{"module":"m","held_out_seed":18446744073709551615}`))
	got, err = commandLine(gate, args)
	if err != nil || strings.Join(got, " ") != "gate --held-out-seed=18446744073709551615 --json -- m" {
		t.Fatalf("%v %v", got, err)
	}
}

func TestAnEmptyListClearsASettingThatHasANoOption(t *testing.T) {
	s := &Server{}
	tool, _ := s.tool("app_record")
	for arguments, want := range map[string]string{
		`{"repo":"r","dumped":["data/app.db"]}`: "app record --dumped=data/app.db --json r",
		`{"repo":"r","dumped":[]}`:              "app record --no-dumped --json r",
		`{"repo":"r","normalize":[]}`:           "app record --json r",
	} {
		args, err := parseArguments(json.RawMessage(arguments))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := commandLine(tool, args); err != nil || strings.Join(got, " ") != want {
			t.Errorf("%s: %q, %v, want %q", arguments, got, err, want)
		}
	}
}

func TestAVerdictThatSaysNoIsAnErrorResult(t *testing.T) {
	parse := func(s string) jsonv.Value {
		v, err := jsonv.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	isError := func(tool, s string, exit bool) bool {
		return toolResult(withVerdict(tool, parse(s), exit))["isError"] == true
	}
	if !isError("gate", `{"passed":false,"checks":[]}`, false) || isError("gate", `{"passed":true}`, false) {
		t.Fatal("gate")
	}
	r := toolResult(withVerdict("gate", parse(`{"passed":false}`), false))
	s := r["structuredContent"].(jsonv.Value)
	if v, _ := s.Get("verdict"); v.Str() != "fail" {
		t.Fatalf("%s", s)
	}
	if v, _ := s.Get("ok"); v.Bool() {
		t.Fatal("ok")
	}
	if !isError("diff", `{"total":3,"passed":2,"failed":1}`, false) ||
		!isError("diff", `{"total":3,"passed":3,"failed":0,"recording":{"problems":["lib.py changed since it was recorded"]}}`, false) ||
		isError("diff", `{"total":3,"passed":3,"failed":0,"recording":{"problems":[]}}`, false) {
		t.Fatal("diff: a stale recording is not a green diff")
	}
	if !isError("fuzz", `{"failed":2}`, false) || isError("fuzz", `{"failed":0}`, false) {
		t.Fatal("fuzz")
	}
	if !isError("selftest", `{"passed":false}`, false) {
		t.Fatal("selftest")
	}
	// A tool with no verdict is not an error, unless the command exited non-zero.
	if isError("map", `{"ports":[]}`, false) || !isError("map", `{"ports":[]}`, true) {
		t.Fatal("map")
	}
}

func TestFailuresAreStructured(t *testing.T) {
	args := map[string]any{"module": "go/slug"}
	cases := []struct {
		text, code string
		retry      bool
		next       string
	}{
		{"no recorded cases: run `go-anything record` first", "no_recording", false, "go-anything record go/slug"},
		{"cases.jsonl holds no recorded case: run x", "no_recording", false, "go-anything record go/slug"},
		{"slug changed since it was recorded: re-run `go-anything record go/slug`", "stale_recording", false, "go-anything record go/slug"},
		{"src/pkg changed since it was recorded (changed: util.py (imported); added: src/pkg/c.py; removed: src/pkg/b.py): re-run `go-anything record go/slug` so the port is checked", "stale_recording", false, "go-anything record go/slug"},
		{"`gofmt` not found on PATH; run `go-anything doctor`", "missing_tool", false, "go-anything doctor"},
		{"go build failed (exit status 1):\nmain.go:1", "build_failed", false, "fix the compiler errors in the message, then go-anything build go/slug"},
		{"`go-anything gate .` was still running after 600s and was stopped", "timed_out", true, "retry; if it times out again, restart the MCP server with GO_ANYTHING_COMMAND_TIMEOUT set higher"},
		{"missing `module`", "invalid_arguments", false, ""},
		{"`unit` must be a string, not 5", "invalid_arguments", false, ""},
		{"`generator` must be a string, not {\"x\":\"still running after 5s\"}", "invalid_arguments", false, ""},
		{"`--device` needs `--profile android`", "invalid_arguments", false, ""},
		{"`--abi`, `--api`, `--ndk` and `--jni-libs` need `--profile android`", "invalid_arguments", false, ""},
		{"something else broke", "failed", false, ""},
	}
	for _, c := range cases {
		f := failure(c.text, args)
		if f["code"] != c.code || f["retryable"] != c.retry {
			t.Fatalf("%q: %v", c.text, f)
		}
		if c.next != "" && f["next"] != c.next {
			t.Fatalf("%q: next %v", c.text, f["next"])
		}
		if c.next == "" && f["next"] != nil {
			t.Fatalf("%q: next %v", c.text, f["next"])
		}
	}
	if got := failure("no recorded cases", map[string]any{"module": "my app/go/slug"})["next"]; got != cliPath("my app/go/slug")+"" && !strings.HasPrefix(got.(string), "go-anything record ") {
		t.Fatal(got)
	}
	if runtime.GOOS != "windows" && cliPath("my app/it's") != `'my app/it'\''s'` {
		t.Fatal(cliPath("my app/it's"))
	}
	if failure("no recorded cases", map[string]any{})["next"] != "go-anything record <module>" {
		t.Fatal("no path given")
	}
}

func TestReadAndWriteToolsOnARealPortModule(t *testing.T) {
	for _, tool := range []string{"python3", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	repo := t.TempDir()
	if err := copyTree("../../testdata/fixtures/analyze/python", repo); err != nil {
		t.Fatal(err)
	}
	q := func(v string) string { return string(mustJSON(v)) }
	got := session(t, Config{},
		callLine(1, "analyze", `{"root":`+q(repo)+`}`),
		callLine(2, "rules", `{"root":`+q(repo)+`,"add":["Keep line endings."]}`),
		callLine(3, "bridge", `{"root":`+q(repo)+`,"unit":"src/textkit/"}`))
	analyze := structured(t, got["1"])
	if analyze["schema"] != "go-anything/analyze@1" || resultOf(t, got["1"])["isError"] != false {
		t.Fatalf("%v", analyze)
	}
	if rules := structured(t, got["2"])["added"].([]any); len(rules) != 1 {
		t.Fatalf("%v", structured(t, got["2"]))
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "RULES.md")); err != nil {
		t.Fatal("the write tool wrote nothing: ", err)
	}
	bridged := structured(t, got["3"])
	if !strings.Contains(bridged["output"].(string), "Bridged") {
		t.Fatalf("%v", bridged)
	}
	module := filepath.Join(repo, "go", "textkit-go")
	if _, err := os.Stat(filepath.Join(module, "go-anything.json")); err != nil {
		t.Fatal(err)
	}
	// A second bridge refuses to overwrite: the error is the command's own.
	got = session(t, Config{},
		callLine(4, "bridge", `{"root":`+q(repo)+`,"unit":"src/textkit/"}`),
		callLine(5, "map", `{"repo":`+q(repo)+`}`),
		callLine(6, "gate", `{"module":`+q(module)+`}`),
		callLine(7, "log", `{"repo":`+q(repo)+`}`))
	if resultOf(t, got["4"])["isError"] != true {
		t.Fatalf("%v", got["4"])
	}
	if ports := structured(t, got["5"])["ports"].([]any); len(ports) != 1 {
		t.Fatalf("%v", structured(t, got["5"]))
	}
	// The stubs are not ported and nothing was recorded: gate says no, as an error result.
	gate := structured(t, got["6"])
	if resultOf(t, got["6"])["isError"] != true || gate["verdict"] != "fail" || gate["ok"] != false || gate["passed"] != false {
		t.Fatalf("%v", gate)
	}
	if resultOf(t, got["7"])["isError"] != false {
		t.Fatalf("%v", got["7"])
	}
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		defer out.Close()
		_, err = io.Copy(out, in)
		return err
	})
}

func TestPromptsAndSkillResources(t *testing.T) {
	repo := t.TempDir()
	rulesFile := filepath.Join(repo, "go", "RULES.md")
	if err := os.MkdirAll(filepath.Dir(rulesFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rulesFile, []byte("# Port rules\n\n- Keep `\\r\\n` line endings in output.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	q := string(mustJSON(repo))
	got := session(t, Config{},
		req(1, "prompts/list", ""),
		req(2, "prompts/get", `{"name":"port_unit","arguments":{"path":`+q+`,"unit":"src/slug.py","language":"python"}}`),
		req(3, "prompts/get", `{"name":"port_unit","arguments":{}}`),
		req(4, "prompts/get", `{"name":"port_unti","arguments":{"path":"."}}`),
		req(5, "prompts/get", `{"name":"port_unit","arguments":{"path":".","language":"cobol"}}`),
		req(6, "skills/list", ""),
		req(7, "skills/get", `{"uri":"skill://go-anything/SKILL.md"}`),
		req(8, "resources/list", ""),
		req(9, "resources/read", `{"uri":"skill://go-anything/languages/python.md"}`),
		req(10, "resources/read", `{"uri":"skill://go-anything/nope.md"}`))
	prompts := resultOf(t, got["1"])["prompts"].([]any)
	if len(prompts) != 2 || prompts[0].(map[string]any)["name"] != "port_unit" || prompts[1].(map[string]any)["name"] != "port_whole_app" {
		t.Fatalf("%v", prompts)
	}
	text := resultOf(t, got["2"])["messages"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	if !strings.Contains(text, "`src/slug.py`") || !strings.Contains(text, "# Migration to Go") || strings.HasPrefix(text, "---") ||
		!strings.HasSuffix(text, "- Keep `\\r\\n` line endings in output.") || !strings.Contains(text, "## Project rules") {
		t.Fatalf("%s", text)
	}
	if got["3"]["error"].(map[string]any)["code"].(float64) != -32602 ||
		got["4"]["error"].(map[string]any)["message"] != "unknown prompt `port_unti`: the prompts are `port_unit` and `port_whole_app`" ||
		got["5"]["error"].(map[string]any)["code"].(float64) != -32602 {
		t.Fatalf("%v %v %v", got["3"], got["4"], got["5"])
	}
	list := resultOf(t, got["6"])
	skill := list["skills"].([]any)[0].(map[string]any)
	if list["resultType"] != "complete" || skill["uri"] != "skill://go-anything/SKILL.md" || skill["frontmatter"].(map[string]any)["name"] != "go-anything" {
		t.Fatalf("%v", skill)
	}
	if resultOf(t, got["7"])["skill"] == nil || len(resultOf(t, got["8"])["resources"].([]any)) < 3 {
		t.Fatal("skills/get or resources/list")
	}
	content := resultOf(t, got["9"])["contents"].([]any)[0].(map[string]any)
	if content["mimeType"] != "text/markdown" || !strings.Contains(content["text"].(string), "Python") {
		t.Fatalf("%v", content)
	}
	if got["10"]["error"].(map[string]any)["code"].(float64) != -32002 {
		t.Fatal(got["10"])
	}
	if skillDigest("abc") != "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatal("digest")
	}
	if body("---\r\nname: x\r\n---\r\n\r\n# Title\r\n") != "# Title" || body("---\nname: x\n") != "---\nname: x" {
		t.Fatal("front matter")
	}
}

// slow is a stand-in executable that sleeps, for the tests of how the server treats a call that
// does not end: those are about the server's process handling, not about a command.
func slow(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "slow")
	script := "#!/bin/sh\ntouch " + filepath.Join(dir, "started") + "\nsleep 30 &\nwait\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestACancelledCallIsKilledAndAnswersNothing(t *testing.T) {
	fake := slow(t)
	pr, pw := io.Pipe()
	var out lockedBuffer
	done := make(chan error, 1)
	go func() { done <- New(Config{Exe: fake, Version: "t"}).Serve(pr, &out) }()
	start := time.Now()
	io.WriteString(pw, callLine(1, "log", `{"repo":"."}`)+"\n")
	waitFor(t, filepath.Join(filepath.Dir(fake), "started"))
	io.WriteString(pw, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`+"\n")
	io.WriteString(pw, req(2, "ping", "")+"\n")
	pw.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("took %v: the child was not killed", time.Since(start))
	}
	if strings.Contains(out.String(), `"id":1`) || !strings.Contains(out.String(), `"id":2`) {
		t.Fatalf("%s", out.String())
	}
}

func waitFor(t *testing.T, path string) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s never appeared", path)
}

func TestACallPastTheTimeoutIsStoppedAndSaysSo(t *testing.T) {
	got := session(t, Config{Exe: slow(t), Timeout: time.Second}, callLine(1, "log", `{"repo":"."}`))
	s := structured(t, got["1"])
	if s["code"] != "timed_out" || s["retryable"] != true {
		t.Fatalf("%v", s)
	}
}

func TestProgressIsReportedForACallWithAToken(t *testing.T) {
	got := session(t, Config{}, req(1, "tools/call", `{"name":"gate","arguments":{},"_meta":{"progressToken":"p1"}}`))
	if got[""]["method"] != "notifications/progress" {
		t.Fatalf("%v", got)
	}
}

func TestTheServerSpeaksOverARealPipe(t *testing.T) {
	cmd := exec.Command(exe, "mcp")
	cmd.Stdin = strings.NewReader(req(1, "initialize", "") + "\n" + req(2, "tools/list", "") + "\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], `"name":"analyze"`) {
		t.Fatalf("%s", out)
	}
}

func TestObligationsToolsOnARealRepository(t *testing.T) {
	repo := t.TempDir()
	if err := copyTree("../../testdata/fixtures/obligations/ts", repo); err != nil {
		t.Fatal(err)
	}
	q := func(v string) string { return string(mustJSON(v)) }
	journal := filepath.Join(t.TempDir(), "journal.jsonl")
	if err := os.WriteFile(journal, []byte("{\"v\":1,\"kind\":\"cli\",\"args\":[\"build\",\"--out\",\"d\"],\"status\":0}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "go", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go", "app", "go-anything.json"), []byte(`{"schema":"t","name":"t","commands":[],"kind":"cli"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got := session(t, Config{},
		callLine(1, "obligations", `{"repo":`+q(repo)+`,"evidence":true}`),
		callLine(2, "obligations_check", `{"repo":`+q(repo)+`}`),
		callLine(3, "obligations_fallbacks", `{"repo":`+q(repo)+`,"journals":[`+q(journal)+`]}`),
		callLine(4, "obligations_check", `{"repo":`+q(repo)+`,"waive":["x"]}`),
		callLine(5, "obligations_fallbacks", `{"repo":`+q(repo)+`}`))
	if ev := structured(t, got["1"]); ev["schema"] != "go-anything/evidence@1" || resultOf(t, got["1"])["isError"] != false {
		t.Fatalf("evidence: %v", got["1"])
	}
	// An open registry is the normal answer, not an error.
	check := structured(t, got["2"])
	if resultOf(t, got["2"])["isError"] != false || check["schema"] != "go-anything/standing@1" || check["clear"] != false {
		t.Fatalf("check: %v", got["2"])
	}
	if lines, ok := check["lift_blockers"].([]any); !ok || len(lines) == 0 || !strings.Contains(lines[0].(string), "obligations waive") {
		t.Fatalf("lift_blockers: %v", check["lift_blockers"])
	}
	if _, ok := check["closed_by_binding"].([]any); !ok {
		t.Fatalf("closed_by_binding: %v", check)
	}
	// The journal is read; nothing is written without `write` and `inputs`.
	if fb := structured(t, got["3"]); fb["schema"] != "go-anything/fallbacks@1" || resultOf(t, got["3"])["isError"] != false {
		t.Fatalf("fallbacks: %v", got["3"])
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "obligations-fallbacks.jsonl")); err == nil {
		t.Fatal("the fallbacks tool wrote without `write`")
	}
	// Wrong arguments are refused by name, and no tool waives or attests.
	if resultOf(t, got["4"])["isError"] != true || resultOf(t, got["5"])["isError"] != true {
		t.Fatalf("%v %v", got["4"], got["5"])
	}
	for _, name := range []string{"obligations_waive", "obligations_attest", "waive", "attest"} {
		if _, ok := New(Config{}).tool(name); ok {
			t.Errorf("there is a tool named %s", name)
		}
	}
}
