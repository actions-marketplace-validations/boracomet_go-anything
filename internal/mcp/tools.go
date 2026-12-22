package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/delivery"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/lift"
	"github.com/boracomet/go-anything/internal/spec"
)

// maxOutput caps what one tool call keeps of a command's output.
const maxOutput = 64 << 20

// offered is the tools of package spec whose command exists in this build.
func (s *Server) offered() []spec.Tool {
	var tools []spec.Tool
	for _, t := range spec.Tools() {
		if s.cfg.HasCommand == nil || s.cfg.HasCommand(t.Command) {
			tools = append(tools, t)
		}
	}
	return tools
}

func (s *Server) tool(name string) (spec.Tool, bool) {
	for _, t := range s.offered() {
		if t.Name == name {
			return t, true
		}
	}
	return spec.Tool{}, false
}

// field is one member of a JSON object whose order matters to the reader.
type field struct {
	Key   string
	Value any
}

// object is a JSON object that keeps the order its fields were written in: an agent reads a
// schema top to bottom, and the arguments come out in the order the command takes them.
type object []field

func (o object) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, f := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		key, err := json.Marshal(f.Key)
		if err != nil {
			return nil, err
		}
		buf.Write(key)
		buf.WriteByte(':')
		value, err := json.Marshal(f.Value)
		if err != nil {
			return nil, err
		}
		buf.Write(value)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// tools is the `tools/list` result: every offered tool with its schema and annotations.
func (s *Server) tools() []any {
	list := make([]any, 0)
	for _, t := range s.offered() {
		list = append(list, toolEntry(t))
	}
	return list
}

func toolEntry(t spec.Tool) object {
	return object{
		{"name", t.Name},
		{"title", t.Title},
		{"description", t.Description},
		{"inputSchema", inputSchema(t)},
		{"annotations", object{
			{"title", t.Title},
			{"readOnlyHint", t.Hints.ReadOnly},
			{"destructiveHint", t.Hints.Destructive},
			{"idempotentHint", t.Hints.Idempotent},
			{"openWorldHint", t.Hints.OpenWorld},
		}},
	}
}

// InputSchema is a tool's JSON schema, as `tools/list` gives it.
func inputSchema(t spec.Tool) object {
	props := object{}
	for _, p := range t.Params {
		props = append(props, field{p.Name, paramSchema(p)})
	}
	schema := object{{"type", "object"}, {"properties", props}}
	if required := t.Required(); len(required) > 0 {
		schema = append(schema, field{"required", required})
	}
	return schema
}

func paramSchema(p spec.Param) object {
	var s object
	switch p.Kind {
	case spec.Strings:
		items := object{{"type", "string"}}
		if len(p.Enum) > 0 {
			items = append(items, field{"enum", p.Enum})
		}
		s = object{{"type", "array"}, {"items", items}}
	case spec.Object:
		s = object{{"type", "object"}, {"additionalProperties", object{{"type", []string{"string", "number", "boolean", "null"}}}}}
	default:
		s = object{{"type", string(p.Kind)}}
	}
	if len(p.Enum) > 0 && p.Kind != spec.Strings {
		s = append(s, field{"enum", p.Enum})
	}
	if p.Kind == spec.Integer {
		s = append(s, field{"minimum", p.Min})
	}
	if p.Description != "" {
		s = append(s, field{"description", p.Description})
	}
	return s
}

// callTool runs one tool and returns the `tools/call` result: the answer, or an error result
// with a stable code (see failure).
func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) map[string]any {
	args, err := parseArguments(rawArgs)
	if err == nil {
		var value jsonv.Value
		value, err = s.run(ctx, name, args)
		if err == nil {
			// What the delivery budget measured is what the model reads: compact JSON, not indented.
			return toolResultAs(value, delivery.HasSummary(name) || name == "result")
		}
	}
	return errorResult(err.Error(), args)
}

func errorResult(text string, args map[string]any) map[string]any {
	return map[string]any{
		"content":           []any{map[string]any{"type": "text", "text": text}},
		"structuredContent": failure(text, args),
		"isError":           true,
	}
}

// parseArguments reads a call's `arguments`: an object, absent, or null. Numbers stay numbers
// with their written text, so a seed beyond 2^53 reaches the command as written.
func parseArguments(raw json.RawMessage) (map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var args map[string]any
	if err := dec.Decode(&args); err != nil {
		return map[string]any{}, fmt.Errorf("`arguments` must be an object, not %s", abbreviate(string(raw)))
	}
	if args == nil {
		args = map[string]any{}
	}
	return args, nil
}

// run checks a call's arguments against the tool, runs the command and shapes its answer.
func (s *Server) run(ctx context.Context, name string, args map[string]any) (jsonv.Value, error) {
	tool, ok := s.tool(name)
	if !ok {
		return jsonv.Value{}, fmt.Errorf("unknown tool `%s`", name)
	}
	if name == "result" {
		return readResult(tool, args)
	}
	if _, has := tool.Param("detail"); has {
		// A tool answers with its summary view when the complete result is over the budget; the
		// command line's own default is the complete result.
		if v, given := args["detail"]; !given || v == nil {
			args = withDetail(args, string(delivery.Auto))
		}
	}
	argv, err := commandLine(tool, args)
	if err != nil {
		return jsonv.Value{}, err
	}
	if err := validateToolArgs(name, args); err != nil {
		return jsonv.Value{}, err
	}
	if err := s.refuseLoosening(tool, args); err != nil {
		return jsonv.Value{}, err
	}
	if name == "obligations_check" {
		// An open registry is the normal answer, not an error (the command exits 1 for it), and the
		// answer carries more than the command prints: read in-process.
		repo, _ := args["repo"].(string)
		value, err := obligationsCheck(repo)
		if err != nil {
			return jsonv.Value{}, err
		}
		detail, _ := args["detail"].(string)
		return delivery.Deliver(name, value, delivery.Detail(detail), delivery.BudgetFromEnv()), nil
	}
	if name == "skills" {
		return skillsTool(args)
	}
	res, err := s.execute(ctx, argv)
	if err != nil {
		return jsonv.Value{}, err
	}
	return shape(tool, res)
}

// commandLine turns a call's arguments into the command line the tool stands for: the command,
// its options, and `--` before its positional arguments so a path that starts with a dash is a
// path. A wrong argument is refused here, by name, before anything runs: dropping it silently
// would run the tool without it.
func commandLine(tool spec.Tool, args map[string]any) ([]string, error) {
	for _, key := range sortedKeys(args) {
		if _, ok := tool.Param(key); !ok {
			var names []string
			for _, p := range tool.Params {
				names = append(names, p.Name)
			}
			return nil, fmt.Errorf("`%s` is not an argument of `%s`; its arguments are %s", key, tool.Name, strings.Join(names, ", "))
		}
	}
	argv := append(append([]string(nil), tool.Command...), tool.Fixed...)
	positional := make([]string, 0, 2)
	var rest []string
	hasRest := false
	for _, p := range tool.Params {
		v, given := args[p.Name]
		if v == nil {
			given = false
		}
		if !given {
			if p.Required {
				return nil, fmt.Errorf("missing `%s`", p.Name)
			}
			continue
		}
		if p.Rest {
			words, err := restWords(p, v)
			if err != nil {
				return nil, err
			}
			if len(words) > 0 {
				// An option that takes the words switches on with them (`record --from-tests -- jest`);
				// without one, the words are the command's own (`go . -- python3 app.py`).
				if p.Flag != "" {
					argv = append(argv, "--"+p.Flag)
				}
				rest = words
			}
			hasRest = true
			continue
		}
		flags, err := encode(p, v)
		if err != nil {
			return nil, err
		}
		if p.Pos > 0 {
			positional = append(positional, flags...)
		} else {
			argv = append(argv, flags...)
		}
	}
	if tool.JSON {
		argv = append(argv, "--json")
	}
	if !hasRest && !toolHasRest(tool) {
		// `--` first, so a positional argument that starts with a dash is not read as an option.
		if len(positional) > 0 {
			argv = append(argv, "--")
			argv = append(argv, positional...)
		}
		return argv, nil
	}
	// This command gives `--` a meaning of its own (what follows is a command to run), so its
	// positional arguments go before it. They are paths: one that starts with a dash is written
	// `./-name`, which names the same file and cannot be read as an option.
	for _, word := range positional {
		if strings.HasPrefix(word, "-") {
			word = "./" + word
		}
		argv = append(argv, word)
	}
	if len(rest) > 0 {
		argv = append(argv, "--")
		argv = append(argv, rest...)
	}
	return argv, nil
}

func toolHasRest(tool spec.Tool) bool {
	for _, p := range tool.Params {
		if p.Rest {
			return true
		}
	}
	return false
}

// restWords checks the words that go after `--`: an array of strings, none empty.
func restWords(p spec.Param, v any) ([]string, error) {
	items, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("`%s` must be an array of strings", p.Name)
	}
	words := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || text == "" {
			return nil, fmt.Errorf("`%s` must be an array of non-empty strings", p.Name)
		}
		words = append(words, text)
	}
	return words, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// Insertion order is lost in a map; sort so the first refused argument is the same every time.
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

// encode is one argument as the words of the command line, after checking its type.
func encode(p spec.Param, v any) ([]string, error) {
	flag := "--" + p.Flag
	switch p.Kind {
	case spec.String:
		text, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("`%s` must be a string, not %s", p.Name, abbreviate(show(v)))
		}
		if len(p.Enum) > 0 && !contains(p.Enum, text) {
			return nil, fmt.Errorf("`%s` must be %s, not %s", p.Name, oneOf(p.Enum), show(v))
		}
		if p.Pos > 0 {
			return []string{text}, nil
		}
		// `--flag=value`, so a value that starts with a dash is not read as another flag.
		return []string{flag + "=" + text}, nil
	case spec.Boolean:
		on, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("`%s` must be a boolean, not %s", p.Name, abbreviate(show(v)))
		}
		if on {
			return []string{flag}, nil
		}
		if p.Negatable {
			return []string{"--no-" + p.Flag}, nil
		}
		return nil, nil
	case spec.Integer:
		n, ok := v.(json.Number)
		// Seeds are unsigned 64-bit: parse as written, not through a float or a signed integer.
		u, err := strconv.ParseUint(n.String(), 10, 64)
		if !ok || err != nil || u < uint64(p.Min) {
			return nil, fmt.Errorf("`%s` must be %s, not %s", p.Name, integerKind(p.Min, p.Unit), abbreviate(show(v)))
		}
		return []string{flag + "=" + n.String()}, nil
	case spec.Number:
		n, ok := v.(json.Number)
		f, err := strconv.ParseFloat(n.String(), 64)
		if !ok || err != nil {
			return nil, fmt.Errorf("`%s` must be a number, not %s", p.Name, abbreviate(show(v)))
		}
		return []string{flag + "=" + strconv.FormatFloat(f, 'g', -1, 64)}, nil
	case spec.Strings:
		items, ok := v.([]any)
		if !ok {
			return nil, fmt.Errorf("`%s` must be an array of strings", p.Name)
		}
		var words []string
		for _, item := range items {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("`%s` must be an array of strings", p.Name)
			}
			if len(p.Enum) > 0 && !contains(p.Enum, text) {
				return nil, fmt.Errorf("`%s` must be an array of %s, not %s", p.Name, oneOf(p.Enum), abbreviate(show(v)))
			}
			if p.Pos > 0 {
				words = append(words, text)
			} else {
				words = append(words, flag+"="+text)
			}
		}
		if p.Required && len(words) == 0 {
			return nil, fmt.Errorf("`%s` must be a non-empty array of strings", p.Name)
		}
		if p.Negatable && len(words) == 0 {
			return []string{"--no-" + p.Flag}, nil // `[]` clears what is saved
		}
		return words, nil
	}
	return nil, fmt.Errorf("`%s` has a type this server cannot send", p.Name)
}

func integerKind(min int, unit string) string {
	if min > 0 {
		if unit != "" {
			if min != 1 {
				unit += "s"
			}
			return fmt.Sprintf("an integer of at least %d %s", min, unit)
		}
		return fmt.Sprintf("an integer of at least %d", min)
	}
	return "a non-negative integer"
}

// oneOf writes the values of an enum the way a person lists them: "a" or "b", "a", "b" or "c".
func oneOf(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = strconv.Quote(v)
	}
	if len(quoted) == 1 {
		return quoted[0]
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + " or " + quoted[len(quoted)-1]
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// show is a JSON value as it was sent.
func show(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(data)
}

func abbreviate(text string) string {
	const limit = 80
	if len(text) <= limit {
		return text
	}
	return text[:limit] + "..."
}

// result is what a command did.
type result struct {
	stdout, stderr string
	exit           int
}

// execute runs `go-anything <argv>` as a child process in its own process group, so a cancelled
// call (or one past its timeout) takes the programs the command started with it.
func (s *Server) execute(ctx context.Context, argv []string) (result, error) {
	exe := s.cfg.Exe
	if exe == "" {
		path, err := os.Executable()
		if err != nil {
			return result{}, fmt.Errorf("finding the %s executable: %w", core.Name, err)
		}
		exe = path
	}
	runCtx := ctx
	if s.cfg.Timeout > 0 {
		var stop context.CancelFunc
		runCtx, stop = context.WithTimeout(ctx, s.cfg.Timeout)
		defer stop()
	}
	cmd := exec.CommandContext(runCtx, exe, argv...)
	prepare(cmd)
	var stdout, stderr limitedBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	res := result{stdout: stdout.String(), stderr: stderr.String()}
	if runCtx.Err() != nil && ctx.Err() == nil {
		return res, fmt.Errorf("`%s %s` was still running after %.0fs and was stopped",
			core.Name, strings.Join(argv, " "), s.cfg.Timeout.Seconds())
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		res.exit = exit.ExitCode()
	default:
		return res, fmt.Errorf("running %s: %w", core.Name, err)
	}
	return res, nil
}

// limitedBuffer keeps the first maxOutput bytes written to it.
type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := maxOutput - b.Len(); room > 0 {
		if len(p) > room {
			b.Buffer.Write(p[:room])
		} else {
			b.Buffer.Write(p)
		}
	}
	return len(p), nil
}

// shape turns what a command printed into the tool's answer, an object. A tool that asked for
// `--json` answers with the JSON; any other answers with the text it printed, and `build` adds
// the artifact it names. A command that exited non-zero is an error: with its JSON when it
// printed a verdict (gate, diff, fuzz, selftest print the report and then exit 1), with its
// message otherwise.
func shape(tool spec.Tool, res result) (jsonv.Value, error) {
	if res.exit != 0 {
		if tool.JSON {
			if value, err := jsonv.Parse([]byte(res.stdout)); err == nil && value.Kind() == jsonv.Object && !isErrorJSON(value) {
				if err := liftRefusedForObligations(tool.Name, value); err != nil {
					return jsonv.Value{}, err
				}
				return withVerdict(tool.Name, value, true), nil
			}
		}
		return jsonv.Value{}, fmt.Errorf("%s", failureText(tool, res))
	}
	if tool.JSON {
		value, err := jsonv.Parse([]byte(res.stdout))
		if err != nil {
			return jsonv.Value{}, fmt.Errorf("`%s %s` printed something that is not JSON: %v",
				core.Name, strings.Join(tool.Command, " "), err)
		}
		if value.Kind() == jsonv.Array && (tool.Name == "bench" || tool.Name == "app_client_check") {
			value = jsonv.ObjectValue(jsonv.Member{Key: "rows", Value: value})
		}
		if value.Kind() != jsonv.Object {
			return jsonv.Value{}, fmt.Errorf("`%s %s` printed JSON that is not an object", core.Name, strings.Join(tool.Command, " "))
		}
		if err := liftRefusedForObligations(tool.Name, value); err != nil {
			return jsonv.Value{}, err
		}
		return withVerdict(tool.Name, value, false), nil
	}
	members := []jsonv.Member{{Key: "output", Value: jsonv.StringValue(strings.TrimRight(res.stdout, "\n"))}}
	if tool.Name == "build" {
		// One library is the artifact; the Android build prints a line per ABI and has none.
		if path, ok := strings.CutPrefix(strings.TrimSpace(res.stdout), "Built "); ok && !strings.Contains(path, "\n") {
			members = append([]jsonv.Member{{Key: "artifact", Value: jsonv.StringValue(path)}}, members...)
		}
	}
	return jsonv.ObjectValue(members...), nil
}

// liftRefusedForObligations is the error of an `app_lift` refused while a sentence of the
// obligation registry is among its blockers: an error, so the agent receives the code
// `obligations_open` and the command that says what to do, instead of a `lifted: false` it can
// read as one more step. Every blocker stays in the text (rust-anything's `lift_result`).
func liftRefusedForObligations(name string, value jsonv.Value) error {
	if name != "app_lift" {
		return nil
	}
	if lifted, ok := value.Get("lifted"); ok && lifted.Kind() == jsonv.Bool && lifted.Bool() {
		return nil
	}
	blockers, _ := value.Get("blockers")
	var lines []string
	open := false
	for _, b := range blockers.Items() {
		lines = append(lines, b.Str())
		open = open || lift.IsObligationBlocker(b.Str())
	}
	if !open {
		return nil
	}
	return fmt.Errorf("app lift is refused, the obligations are not settled; every blocker:\n%s", strings.Join(lines, "\n"))
}

// isErrorJSON says whether a command's JSON is the failure it printed under --json
// (go-anything/error@1), not its answer: the failure is then said by its message.
func isErrorJSON(value jsonv.Value) bool {
	schema, ok := value.Get("schema")
	return ok && schema.Kind() == jsonv.String && schema.Str() == core.Name+"/error@1"
}

// failureText is what a failed command said, without the "go-anything: " the command line puts
// in front of an error, so the text matches the same error read anywhere else.
func failureText(tool spec.Tool, res result) string {
	text := strings.TrimSpace(res.stderr)
	if text == "" {
		text = strings.TrimSpace(res.stdout)
	}
	text = strings.TrimPrefix(strings.TrimPrefix(text, core.Name+": "), "error: ")
	if text == "" {
		text = fmt.Sprintf("`%s %s` exited with status %d", core.Name, strings.Join(tool.Command, " "), res.exit)
	}
	return text
}

// verdictFailed says whether a tool that gives a verdict said no: a failed gate, a diff with
// failing cases, a failing batch or an untrustworthy recording, a fuzz run that found a
// difference, a selftest that did not pass, a replay with failures, a refused lift, drift, a `go`
// that stopped short of switching on (rust-anything's `verdict_failed`, mcp.rs). The second
// result is false for a tool with no verdict.
func verdictFailed(name string, value jsonv.Value) (failed, has bool) {
	number := func(v jsonv.Value, key string) int64 {
		field, _ := v.Get(key)
		n, _ := field.Int()
		return n
	}
	boolean := func(key string, want bool) bool {
		v, ok := value.Get(key)
		return ok && v.Kind() == jsonv.Bool && v.Bool() == want
	}
	switch name {
	case "gate", "selftest", "mutate", "equiv":
		// A gate that passed only with known failures reports `passed: false` so nothing reads
		// it as done, but it is not a failed gate: `result` says what it is.
		if r, ok := value.Get("result"); ok && strings.HasPrefix(r.Str(), "passed with ") {
			return false, true
		}
		return boolean("passed", false), true
	case "diff":
		recording, _ := value.Get("recording")
		problems, _ := recording.Get("problems")
		batches, _ := value.Get("batches")
		for _, b := range batches.Items() {
			if e, ok := b.Get("error"); ok && e.Kind() == jsonv.String || number(b, "failed") > 0 || number(b, "rank_failed") > 0 {
				return true, true
			}
		}
		return number(value, "failed") > 0 || len(problems.Items()) > 0, true
	case "fuzz":
		return number(value, "failed") > 0, true
	case "app_replay":
		failures, _ := value.Get("failures")
		return len(failures.Items()) > 0, true
	case "app_lift":
		return boolean("lifted", false), true
	case "app_drift":
		return boolean("drifted", true), true
	case "drift":
		return boolean("drifted", true) || number(value, "unstable") > 0, true
	case "go":
		stage, _ := value.Get("stage")
		switch stage.Str() {
		case "mismatch", "gate_failed", "slower", "thin":
			return true, true
		}
		return false, true
	}
	return verdictFailedAppHTTP(name, value)
}

// withVerdict adds `verdict` ("pass" or "fail") and `ok` to the answer of a tool that has a
// verdict, as rust-anything does: a verdict that says no is a failed call, not a successful one
// with passed: false inside. A command that exited non-zero is a failure whatever its report says.
func withVerdict(name string, value jsonv.Value, exitedNonZero bool) jsonv.Value {
	failed, has := verdictFailed(name, value)
	if !has && !exitedNonZero {
		return value
	}
	failed = failed || exitedNonZero
	verdict := "pass"
	if r, ok := value.Get("result"); ok && name == "gate" && strings.HasPrefix(r.Str(), "passed with ") && !failed {
		verdict = r.Str() // not "pass": the port still has known failures
	}
	if failed {
		verdict = "fail"
	} else if stage, _ := value.Get("stage"); name == "go" && stage.Str() == "waiting_for_port" {
		// Nothing was checked yet: the port is still to be written.
		verdict = "pending"
	}
	members := append([]jsonv.Member(nil), value.Members()...)
	members = append(members,
		jsonv.Member{Key: "verdict", Value: jsonv.StringValue(verdict)},
		jsonv.Member{Key: "ok", Value: jsonv.BoolValue(!failed)})
	return jsonv.ObjectValue(members...)
}

// toolResult is the `tools/call` result of a tool that ran.
func toolResult(value jsonv.Value) map[string]any { return toolResultAs(value, false) }

// toolResultAs is toolResult with the text indented, or compact: the tools held to the delivery
// budget send the compact JSON the budget measured.
func toolResultAs(value jsonv.Value, compact bool) map[string]any {
	failed := false
	if verdict, ok := value.Get("verdict"); ok {
		failed = verdict.Str() == "fail"
	}
	text := value.String()
	if !compact {
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, []byte(text), "", "  "); err == nil {
			text = pretty.String()
		}
	}
	return map[string]any{
		"content":           []any{map[string]any{"type": "text", "text": text}},
		"structuredContent": value,
		"isError":           failed,
	}
}

// withDetail is args with `detail` set.
func withDetail(args map[string]any, detail string) map[string]any {
	out := make(map[string]any, len(args)+1)
	for k, v := range args {
		out[k] = v
	}
	out["detail"] = detail
	return out
}

// readResult is the `result` tool: a part of a complete result the budget kept (package
// delivery). It runs in this process, as `match` is an object and the command takes `--match`
// once per field.
func readResult(tool spec.Tool, args map[string]any) (jsonv.Value, error) {
	for _, key := range sortedKeys(args) {
		if _, ok := tool.Param(key); !ok {
			return jsonv.Value{}, fmt.Errorf("`%s` is not an argument of `result`; its arguments are id, pointer, match, offset, limit", key)
		}
	}
	text := func(key string) (string, bool, error) {
		v, given := args[key]
		if !given || v == nil {
			return "", false, nil
		}
		s, ok := v.(string)
		if !ok {
			return "", true, fmt.Errorf("`%s` must be a string, not %s", key, abbreviate(show(v)))
		}
		return s, true, nil
	}
	count := func(key string, min uint64) (int, bool, error) {
		v, given := args[key]
		if !given || v == nil {
			return 0, false, nil
		}
		n, ok := v.(json.Number)
		u, err := strconv.ParseUint(n.String(), 10, 31)
		if !ok || err != nil || u < min {
			if min > 0 {
				return 0, true, fmt.Errorf("`%s` must be an integer of at least %d, not %s", key, min, abbreviate(show(v)))
			}
			return 0, true, fmt.Errorf("`%s` must be a non-negative integer, not %s", key, abbreviate(show(v)))
		}
		return int(u), true, nil
	}
	id, given, err := text("id")
	if err == nil && !given {
		err = fmt.Errorf("missing `id`")
	}
	if err != nil {
		return jsonv.Value{}, err
	}
	sel := delivery.Selection{ID: id}
	if sel.Pointer, _, err = text("pointer"); err != nil {
		return jsonv.Value{}, err
	}
	if sel.Offset, _, err = count("offset", 0); err != nil {
		return jsonv.Value{}, err
	}
	if sel.Limit, _, err = count("limit", 1); err != nil {
		return jsonv.Value{}, err
	}
	switch fields := args["match"].(type) {
	case nil:
	case map[string]any:
		for _, key := range sortedKeys(fields) {
			value, err := scalar(fields[key])
			if err != nil {
				return jsonv.Value{}, fmt.Errorf("`match` must map each field to a string, a number, a boolean or null, not %s for `%s`", abbreviate(show(fields[key])), key)
			}
			sel.Matches = append(sel.Matches, delivery.Match{Key: key, Value: value})
		}
	default:
		return jsonv.Value{}, fmt.Errorf("`match` must be an object of field values, not %s", abbreviate(show(fields)))
	}
	return delivery.Select(sel, delivery.BudgetFromEnv())
}

// scalar is a decoded JSON string, number, boolean or null as a value.
func scalar(v any) (jsonv.Value, error) {
	switch v := v.(type) {
	case nil:
		return jsonv.NullValue(), nil
	case string:
		return jsonv.StringValue(v), nil
	case bool:
		return jsonv.BoolValue(v), nil
	case json.Number:
		return jsonv.NumberLiteral(v.String())
	}
	return jsonv.Value{}, fmt.Errorf("not a scalar")
}
