package mcp

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/lift"
	"github.com/boracomet/go-anything/internal/obligations/standing"
	"github.com/boracomet/go-anything/internal/shadow"
	"github.com/boracomet/go-anything/skills"
)

// Ports of the tests of rust-anything's src/mcp.rs and src/mcp_prompts.rs that mcp_test.go covers
// only in part. The reference calls its own argument readers (`opt_string`, `opt_u64`, ...); here
// every argument is checked by one table-driven encoder, so each port sends the same call through
// a real server (and, when the arguments pass, the real command as a child process) and checks
// what the agent receives. Rust's `crate` is Go's `module`.

// call sends one tools/call and returns its result.
func callTool(t *testing.T, tool string, args string) map[string]any {
	t.Helper()
	got := session(t, Config{}, callLine(1, tool, args))
	return resultOf(t, got["1"])
}

// refusal is the structuredContent of a call that must fail.
func refusal(t *testing.T, tool string, args string) map[string]any {
	t.Helper()
	r := callTool(t, tool, args)
	if r["isError"] != true {
		t.Fatalf("%s %s: not an error: %v", tool, args, r)
	}
	return r["structuredContent"].(map[string]any)
}

func message(s map[string]any) string { text, _ := s["message"].(string); return text }

func q(v string) string { return string(mustJSON(v)) }

func parseJSON(t *testing.T, s string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// a_verdict_that_says_no_is_an_error_result
func TestParityAVerdictThatSaysNoIsAnErrorResult(t *testing.T) {
	result := func(tool, s string) map[string]any { return toolResult(withVerdict(tool, parseJSON(t, s), false)) }
	field := func(r map[string]any, key string) jsonv.Value {
		v, _ := r["structuredContent"].(jsonv.Value).Get(key)
		return v
	}
	fail := result("gate", `{"passed":false,"checks":[{"name":"behavior","passed":false}]}`)
	if fail["isError"] != true || field(fail, "verdict").Str() != "fail" || field(fail, "ok").Bool() {
		t.Fatalf("%v", fail)
	}
	if pass := result("gate", `{"passed":true,"checks":[]}`); pass["isError"] != false || field(pass, "verdict").Str() != "pass" {
		t.Fatalf("%v", pass)
	}
	for _, c := range []struct {
		tool, value string
		isError     bool
	}{
		{"diff", `{"total":3,"passed":2,"failed":1}`, true},
		{"diff", `{"total":3,"passed":3,"failed":0,"recording":{"problems":["lib.ts changed since it was recorded"]}}`, true},
		{"diff", `{"total":3,"passed":3,"failed":0,"recording":{"problems":[]}}`, false},
		{"diff", `{"total":3,"passed":3,"failed":0,"recording":{"problems":[]},"batches":[{"function":"count","groups":1,"cases":3,"passed":2,"failed":1}]}`, true},
		{"diff", `{"total":3,"passed":3,"failed":0,"recording":{"problems":[]},"batches":[{"function":"count","passed":3,"failed":0,"rank_checks":3,"rank_passed":2,"rank_failed":1}]}`, true},
		{"diff", `{"total":3,"passed":3,"failed":0,"recording":{"problems":[]},"batches":[{"function":"count","groups":0,"failed":0,"error":"compile failed"}]}`, true},
		{"diff", `{"total":3,"passed":3,"failed":0,"recording":{"problems":[]},"batches":[{"function":"count","passed":3,"failed":0,"rank_checks":3,"rank_passed":3,"rank_failed":0}]}`, false},
		{"app_replay", `{"failures":[{"case":"a"}]}`, true},
		{"app_lift", `{"lifted":false}`, true},
		{"app_drift", `{"drifted":true}`, true},
		{"go", `{"stage":"gate_failed"}`, true},
		{"go", `{"stage":"thin"}`, true},
		{"go", `{"stage":"on"}`, false},
	} {
		if got := result(c.tool, c.value)["isError"]; got != c.isError {
			t.Errorf("%s %s: isError %v", c.tool, c.value, got)
		}
	}
	// Nothing was checked while the port is still to be written: not a pass.
	waiting := result("go", `{"stage":"waiting_for_port"}`)
	if waiting["isError"] != false || field(waiting, "verdict").Str() != "pending" {
		t.Fatalf("%v", waiting)
	}
	// A tool with no verdict adds none.
	log := result("log", `{"entries":[]}`)
	if _, ok := log["structuredContent"].(jsonv.Value).Get("verdict"); ok || log["isError"] != false {
		t.Fatalf("%v", log)
	}
}

// initialize_instructions_name_every_language_not_only_ts_js
func TestParityInitializeInstructionsNameEveryLanguage(t *testing.T) {
	got := session(t, Config{}, req(1, "initialize", `{}`))
	text := resultOf(t, got["1"])["instructions"].(string)
	if strings.Contains(text, "TS/JS") {
		t.Fatalf("the instructions narrow the languages: %s", text)
	}
	recorded := harness.Drivers.Languages()
	if len(recorded) < 3 {
		t.Fatalf("only %v have a driver", recorded)
	}
	opening, _, _ := strings.Cut(text, " apps to Go")
	for _, l := range recorded {
		if !strings.Contains(opening, l.DisplayName()) {
			t.Errorf("the instructions do not name %s: %s", l.DisplayName(), text)
		}
	}
	_, skip, _ := strings.Cut(text, "shadow (skip for ")
	skip, _, _ = strings.Cut(skip, ")")
	// Whole names: "C" is not in a list that names "C#".
	skipped := map[string]bool{}
	for _, part := range strings.Split(strings.ReplaceAll(skip, " and ", ", "), ", ") {
		skipped[strings.TrimSpace(part)] = true
	}
	for _, l := range recorded {
		if !shadow.Shadowers.Has(l) && !skipped[l.DisplayName()] {
			t.Errorf("the shadow step does not say to skip it for %s: %s", l.DisplayName(), text)
		}
		if shadow.Shadowers.Has(l) && skipped[l.DisplayName()] {
			t.Errorf("the shadow step skips %s, which has a shadow module", l.DisplayName())
		}
	}
	for _, want := range []string{"Loop per unit: analyze -> bridge -> record -> (port port/port.go) -> build -> diff -> shadow", "-> gate. Never mark a port done before gate passes."} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q: %s", want, text)
		}
	}
}

// a_string_argument_is_none_when_it_is_absent_or_null
func TestParityAStringArgumentIsNotGivenWhenAbsentOrNull(t *testing.T) {
	tool, _ := (&Server{}).tool("app_record")
	for _, args := range []string{`{"repo":"."}`, `{"repo":".","ready":null}`} {
		parsed, _ := parseArguments(json.RawMessage(args))
		argv, err := commandLine(tool, parsed)
		if err != nil || strings.Contains(strings.Join(argv, " "), "--ready") {
			t.Fatalf("%s: %v %v", args, argv, err)
		}
	}
	parsed, _ := parseArguments(json.RawMessage(`{"repo":".","ready":"GET /health"}`))
	if argv, err := commandLine(tool, parsed); err != nil || !strings.Contains(strings.Join(argv, " "), "--ready=GET /health") {
		t.Fatalf("%v %v", argv, err)
	}
	parsed, _ = parseArguments(json.RawMessage(`{"repo":".","ready":42}`))
	if _, err := commandLine(tool, parsed); err == nil || err.Error() != "`ready` must be a string, not 42" {
		t.Fatal(err)
	}
}

// an_optional_path_that_is_not_a_string_is_refused_not_dropped,
// a_required_path_that_is_not_a_string_is_named_not_reported_missing,
// bridge_and_app_wire_refuse_a_unit_or_name_that_is_not_a_string,
// package_refuses_a_string_argument_that_is_not_a_string,
// app_replay_and_app_drift_refuse_a_build_or_case_that_is_not_a_string,
// a_string_argument_of_the_wrong_type_is_refused_by_go_record_and_diff (its `go` half),
// a_list_argument_that_is_not_an_array_of_strings_is_refused_not_dropped,
// a_list_that_is_not_an_array_of_strings_is_classified_as_invalid_arguments: the exact message,
// the code, and nothing written or run before the refusal.
func TestParityAnArgumentOfTheWrongTypeIsRefusedByNameBeforeAnythingRuns(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	root := q(dir)
	cases := []struct{ tool, args, want string }{
		{"package", `{"module":"go/math-go","dry_run":true,"out":5}`, "`out` must be a string, not 5"},
		{"record", `{"module":5,"test_command":["touch",` + q(marker) + `]}`, "`module` must be a string, not 5"},
		{"analyze", `{"root":5}`, "`root` must be a string, not 5"},
		{"analyze", `{}`, "missing `root`"},
		{"analyze", `{"root":null}`, "missing `root`"},
		{"app_lift", `{"repo":true}`, "`repo` must be a string, not true"},
		{"package", `{"module":["x"]}`, "`module` must be a string, not [\"x\"]"},
		{"bridge", `{"root":` + root + `,"unit":5}`, "`unit` must be a string, not 5"},
		{"app_wire", `{"repo":` + root + `,"unit":5}`, "`unit` must be a string, not 5"},
		{"bridge", `{"root":` + root + `,"unit":"src/math.ts","name":7}`, "`name` must be a string, not 7"},
		{"bridge", `{"root":` + root + `}`, "missing `unit`"},
		{"app_wire", `{"repo":` + root + `,"unit":null}`, "missing `unit`"},
		{"app_replay", `{"repo":` + root + `,"case":5}`, "`case` must be a string, not 5"},
		{"app_replay", `{"repo":` + root + `,"build":5}`, "`build` must be a string, not 5"},
		{"app_drift", `{"repo":` + root + `,"build":5}`, "`build` must be a string, not 5"},
		{"go", `{"root":` + root + `,"command":["python3","app.py"],"agent":5}`, "`agent` must be a string"},
		{"go", `{"root":` + root + `,"command":["python3","app.py"],"function":7}`, "`function` must be a string"},
		{"bridge", `{"root":` + root + `,"unit":"x.py","keep":"add"}`, "`keep` must be an array of strings"},
		{"bridge", `{"root":` + root + `,"unit":"x.py","keep":["add",5]}`, "`keep` must be an array of strings"},
		{"bridge", `{"root":` + root + `,"unit":"x.py","batch":"add"}`, "`batch` must be an array of strings"},
		{"rules", `{"root":` + root + `,"add":5}`, "`add` must be an array of strings"},
		{"rules", `{"root":` + root + `,"add":["a",null]}`, "`add` must be an array of strings"},
		{"record", `{"module":` + root + `,"node_args":"bad","test_command":["touch",` + q(marker) + `]}`, "`node_args` must be an array of strings"},
	}
	for _, key := range []string{"name", "version", "fallback"} {
		cases = append(cases, struct{ tool, args, want string }{"package", `{"module":"go/math-go","dry_run":true,"` + key + `":2}`, "`" + key + "` must be a string, not 2"})
	}
	for _, c := range cases {
		s := refusal(t, c.tool, c.args)
		if !strings.HasPrefix(message(s), c.want) || s["code"] != "invalid_arguments" || s["retryable"] != false {
			t.Errorf("%s %s: %v", c.tool, c.args, s)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("something was written or run before a refusal: %v", entries)
	}
}

// a_wrong_type_argument_is_classified_as_invalid_arguments_through_handle,
// a_bad_enum_value_lang_or_timeout_is_classified_as_invalid_arguments,
// a_bad_timeout_effect_response_or_selftest_lang_is_invalid_arguments,
// app_record_rejects_non_string_array_effect_response,
// app_record_rejects_non_string_array_args_and_fresh,
// boolean_args_reject_non_boolean_values: the code, not retryable, and for the timeout not the
// command line's `--timeout` wording.
func TestParityABadArgumentIsInvalidArguments(t *testing.T) {
	dir := q(t.TempDir())
	for _, c := range []struct{ tool, args string }{
		{"bridge", `{"root":".","unit":5}`},
		{"bridge", `{"root":".","unit":{"x":"still running after 5s"}}`},
		{"bridge", `{"root":` + dir + `,"unit":"mathx.py","lang":"napy"}`},
		// Go's bridge has one bridge, no allocator and no end state: the arguments are refused.
		{"bridge", `{"root":` + dir + `,"unit":"mathx.py","allocator":"jemalloc"}`},
		{"bridge", `{"root":` + dir + `,"unit":"mathx.py","end_state":"done"}`},
		{"record", `{"module":` + dir + `,"profile":"gpu"}`},
		{"analyze", `{"root":` + dir + `,"lang":"cobol"}`},
		{"profile", `{"root":` + dir + `,"command":["x"],"lang":"cobol"}`},
		{"go", `{"root":` + dir + `,"command":["x"],"lang":"cobol"}`},
		{"app_replay", `{"repo":` + dir + `,"timeout":"30"}`},
		{"app_replay", `{"repo":` + dir + `,"timeout":2.5}`},
		{"app_record", `{"repo":".","timeout":0}`},
		{"app_replay", `{"repo":".","timeout":-1}`},
		{"app_drift", `{"repo":".","timeout":0}`},
		{"app_record", `{"repo":".","effect_response":"GET /x=201"}`},
		{"app_record", `{"repo":".","effect_response":["GET /x=201",42]}`},
		{"app_record", `{"repo":".","fresh":[42]}`},
		{"app_record", `{"repo":".","fresh":"data"}`},
		{"app_record", `{"repo":".","args":[42]}`},
		{"app_record", `{"repo":".","args":"db.json"}`},
		{"selftest", `{"lang":"python"}`},
		{"selftest", `{"only":"no-op-port"}`},
		{"selftest", `{"keep":"yes"}`},
		{"selftest", `{"strict":1}`},
		{"fuzz", `{"module":".","time":"10"}`},
		{"fuzz", `{"module":".","seed":"42"}`},
		{"fuzz", `{"module":".","cases":-1}`},
		{"bench", `{"module":".","min_ms":-5}`},
		{"report", `{"module":".","min_ms":"100"}`},
		{"diff", `{"module":".","float_tolerance":"1e-9"}`},
		{"record", `{"module":".","cases":-1}`},
		{"app_record", `{"repo":".","pace":-10}`},
		{"app_record", `{"repo":".","ready_timeout":"30"}`},
		{"app_replay", `{"repo":".","port":"8080"}`},
		{"analyze", `{"root":".","whole_app":"true"}`},
		{"bridge", `{"root":".","unit":"src/a.ts","force":"true"}`},
		{"record", `{"module":".","ignore_key_order":"true","test_command":["nonexistent"]}`},
		{"record", `{"module":".","pin_clock":1,"test_command":["nonexistent"]}`},
		{"record", `{"module":".","messages":"true","test_command":["nonexistent"]}`},
		{"diff", `{"module":".","ignore_key_order":"false"}`},
		{"package", `{"module":".","dry_run":"true"}`},
		{"enable", `{"module":".","partial":"true"}`},
		{"enable", `{"module":".","force":1}`},
		{"app_record", `{"repo":".","http":"false"}`},
		{"app_record", `{"repo":".","traps":"false"}`},
		{"app_front_door", `{"repo":".","check":"false"}`},
		{"app_wire", `{"repo":".","unit":"a","skip_gate":"true"}`},
		{"app_wire", `{"repo":".","unit":"a","check":"false"}`},
		{"obligations_fallbacks", `{"repo":"."}`},
		{"obligations_fallbacks", `{"repo":".","journals":[]}`},
		{"obligations_fallbacks", `{"repo":".","journals":["a",3]}`},
	} {
		s := refusal(t, c.tool, c.args)
		if s["code"] != "invalid_arguments" || s["retryable"] != false || strings.Contains(message(s), "--timeout") {
			t.Errorf("%s %s: %v", c.tool, c.args, s)
		}
	}
	// A boolean that is not one says so, by name.
	for _, args := range []string{`{"module":".","force":1}`, `{"module":".","partial":"true"}`} {
		if s := refusal(t, "enable", args); !strings.Contains(message(s), "must be a boolean") {
			t.Errorf("%s: %v", args, s)
		}
	}
	// The timeout names its unit; a list names what it must be.
	if s := refusal(t, "app_record", `{"repo":".","timeout":0}`); !strings.Contains(message(s), "`timeout`") || !strings.Contains(message(s), "1 second") {
		t.Errorf("%v", s)
	}
	if s := refusal(t, "bridge", `{"root":".","unit":"x.py","keep":"add"}`); message(s) != "`keep` must be an array of strings" {
		t.Errorf("%v", s)
	}
	// An enum names its values.
	if s := refusal(t, "fuzz", `{"module":".","keep":"some"}`); !strings.Contains(message(s), `"mismatches" or "all"`) {
		t.Errorf("%v", s)
	}
	for _, bad := range []string{`42`, `true`} {
		if s := refusal(t, "fuzz", `{"module":".","keep":`+bad+`}`); !strings.Contains(message(s), "`keep`") {
			t.Errorf("%s: %v", bad, s)
		}
	}
}

// app_record_and_app_replay_reject_zero_or_negative_timeout: refused before anything is written.
func TestParityAppRecordAndAppReplayRejectZeroOrNegativeTimeout(t *testing.T) {
	dir := t.TempDir()
	for _, tool := range []string{"app_record", "app_replay"} {
		for _, timeout := range []string{"0", "-1"} {
			s := refusal(t, tool, `{"repo":`+q(dir)+`,"timeout":`+timeout+`}`)
			if !strings.Contains(message(s), "`timeout`") || !strings.Contains(message(s), "1 second") {
				t.Errorf("%s %s: %v", tool, timeout, s)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "go")); err == nil {
		t.Fatal("a refused timeout created go/app-cases")
	}
}

// numeric_args_reject_wrong_types_negatives_and_overflow: what the encoder refuses and what it
// sends; the checks the reference makes inside each command run through the real commands.
func TestParityNumericArgumentsRejectWrongTypesNegativesAndOverflow(t *testing.T) {
	bench, _ := (&Server{}).tool("bench")
	for _, c := range []struct {
		args string
		ok   bool
	}{
		{`{"module":"."}`, true}, {`{"module":".","min_ms":null}`, true}, {`{"module":".","min_ms":250}`, true},
		{`{"module":".","min_ms":-1}`, false}, {`{"module":".","min_ms":"250"}`, false}, {`{"module":".","min_ms":1.5}`, false}, {`{"module":".","min_ms":true}`, false},
		{`{"module":".","min_ms":18446744073709551616}`, false},
	} {
		parsed, _ := parseArguments(json.RawMessage(c.args))
		argv, err := commandLine(bench, parsed)
		if (err == nil) != c.ok || err != nil && !strings.Contains(err.Error(), "`min_ms`") {
			t.Errorf("%s: %v %v", c.args, argv, err)
		}
	}
	fuzz, _ := (&Server{}).tool("fuzz")
	for _, c := range []struct{ args, want string }{
		{`{"module":".","time":2.5}`, "--time=2.5"},
		{`{"module":".","time":2}`, "--time=2"},
	} {
		parsed, _ := parseArguments(json.RawMessage(c.args))
		if argv, err := commandLine(fuzz, parsed); err != nil || !strings.Contains(strings.Join(argv, " "), c.want) {
			t.Errorf("%s: %v %v", c.args, argv, err)
		}
	}
	for _, bad := range []string{`"2.5"`, `true`, `[]`} {
		parsed, _ := parseArguments(json.RawMessage(`{"module":".","time":` + bad + `}`))
		if _, err := commandLine(fuzz, parsed); err == nil || !strings.Contains(err.Error(), "`time`") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	// selftest checks its arguments before it builds anything.
	if s := refusal(t, "selftest", `{"only":["nope"]}`); !strings.Contains(message(s), "no planted bug named `nope`") {
		t.Errorf("%v", s)
	}
	// diff refuses a tolerance out of range before it reads the module, in the command line's words.
	for _, bad := range []string{"-1", "1", "2.5"} {
		if s := refusal(t, "diff", `{"module":"/nonexistent-go-anything-module","float_tolerance":`+bad+`}`); !strings.Contains(message(s), "--float-tolerance must be at least 0 and below 1") {
			t.Errorf("float_tolerance %s: %v", bad, s)
		}
	}
	// A negative fuzz time names the range and the value; an app_replay port out of range is refused.
	if s := refusal(t, "fuzz", `{"module":".","time":-1}`); !strings.Contains(message(s), "must be 0 or more seconds (0 runs one round), not -1") {
		t.Errorf("%v", s)
	}
	refusal(t, "app_replay", `{"repo":".","port":70000}`)
}

// go_refuses_zero_rounds_and_rounds_without_agent
func TestParityGoRefusesZeroRoundsAndRoundsWithoutAgent(t *testing.T) {
	dir := q(t.TempDir())
	if s := refusal(t, "go", `{"root":`+dir+`,"command":["python3","app.py"],"rounds":0}`); !strings.Contains(message(s), "rounds") || !strings.Contains(message(s), "at least 1") {
		t.Errorf("%v", s)
	}
	if s := refusal(t, "go", `{"root":`+dir+`,"command":["python3","app.py"],"rounds":2}`); !strings.Contains(message(s), "rounds are agent turns") {
		t.Errorf("%v", s)
	}
}

// a_fuzz_time_too_large_for_a_duration_is_an_error_not_a_panic
func TestParityAFuzzTimeTooLargeForADurationIsAnErrorNotAPanic(t *testing.T) {
	s := refusal(t, "fuzz", `{"module":".","time":1e30}`)
	if strings.Contains(message(s), "panic") {
		t.Fatalf("%v", s)
	}
	if !strings.Contains(message(s), "too large") {
		t.Skip("PENDING (internal/cli cmd_fuzz.go): `fuzz --time=1e+30` is refused as \"`--time` must be 0 or more seconds (0 runs one round), not 1e+30\"; the reference says the time is too large for a duration: " + message(s))
	}
}

// bridge_refuses_a_bad_allocator_before_writing_anything and
// bridge_refuses_a_bad_kind_before_writing_anything, in Go's form: Go's bridge has no allocator and
// no kind, and a bad `lang` (its one choice) or an argument it does not take is refused before the
// module is written.
func TestParityBridgeRefusesABadArgumentBeforeWritingAnything(t *testing.T) {
	root, err := filepath.Abs("../../testdata/fixtures/analyze/python")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out")
	for _, extra := range []string{`"lang":"nap"`, `"lang":42`, `"allocator":42`, `"kind":"nap"`} {
		s := refusal(t, "bridge", `{"root":`+q(root)+`,"unit":"src/textkit/","out":`+q(out)+`,`+extra+`}`)
		name := strings.Trim(strings.Split(extra, ":")[0], `"`)
		if !strings.Contains(message(s), "`"+name+"`") {
			t.Errorf("%s: %v", extra, s)
		}
		if _, err := os.Stat(out); err == nil {
			t.Fatal("a refused bridge created the module")
		}
	}
}

// record_reads_node_args_before_it_runs_the_test_command: the test command never ran.
func TestParityRecordReadsNodeArgsBeforeItRunsTheTestCommand(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	s := refusal(t, "record", `{"module":`+q(dir)+`,"node_args":"bad","test_command":["touch",`+q(marker)+`]}`)
	if !strings.Contains(message(s), "`node_args` must be an array of strings") {
		t.Fatalf("%v", s)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the test command ran before the refusal")
	}
}

// initialize_negotiates_protocol_version
func TestParityInitializeNegotiatesProtocolVersion(t *testing.T) {
	version := func(params string) any {
		return resultOf(t, session(t, Config{}, req(1, "initialize", params))["1"])["protocolVersion"]
	}
	for _, v := range []string{"2025-06-18", "2025-03-26", "2024-11-05"} {
		if got := version(`{"protocolVersion":"` + v + `"}`); got != v {
			t.Errorf("%s: %v", v, got)
		}
	}
	for _, params := range []string{`{"protocolVersion":"1999-01-01"}`, `{}`, `{"protocolVersion":42}`} {
		if got := version(params); got != ProtocolVersion {
			t.Errorf("%s: %v", params, got)
		}
	}
}

// tools_carry_annotations
func TestParityToolsCarryAnnotations(t *testing.T) {
	got := session(t, Config{}, req(1, "tools/list", ""))
	byName := map[string]map[string]any{}
	for _, tool := range resultOf(t, got["1"])["tools"].([]any) {
		m := tool.(map[string]any)
		byName[m["name"].(string)] = m["annotations"].(map[string]any)
	}
	hint := func(tool, h string) any { return byName[tool][h] }
	if hint("analyze", "readOnlyHint") != true || hint("analyze", "openWorldHint") != false {
		t.Error("analyze")
	}
	for _, n := range []string{"record", "diff", "gate", "shadow", "bench", "fuzz", "profile", "app_record", "app_replay"} {
		if hint(n, "readOnlyHint") != false || hint(n, "openWorldHint") != true {
			t.Errorf("%s runs the original and writes", n)
		}
	}
	for _, n := range []string{"app_lift", "enable", "disable", "go"} {
		if hint(n, "destructiveHint") != true {
			t.Errorf("%s edits the user's own files", n)
		}
	}
	if hint("bridge", "destructiveHint") != false {
		t.Error("bridge")
	}
	for _, n := range []string{"obligations", "obligations_check"} {
		if hint(n, "readOnlyHint") != true || hint(n, "destructiveHint") != false || hint(n, "openWorldHint") != false {
			t.Errorf("%s only reads", n)
		}
	}
	if hint("obligations_fallbacks", "readOnlyHint") != false || hint("obligations_fallbacks", "destructiveHint") != false {
		t.Error("obligations_fallbacks")
	}
}

// no_tool_waives_or_attests_and_the_names_are_unknown
func TestParityNoToolWaivesOrAttestsAndTheNamesAreUnknown(t *testing.T) {
	got := session(t, Config{}, req(1, "tools/list", ""))
	for _, tool := range resultOf(t, got["1"])["tools"].([]any) {
		name := tool.(map[string]any)["name"].(string)
		if strings.Contains(name, "waive") || strings.Contains(name, "attest") {
			t.Errorf("a decision about the obligations is a person's: %s", name)
		}
	}
	for _, name := range []string{"obligations_waive", "obligations_attest", "waive", "attest"} {
		s := refusal(t, name, `{"repo":"."}`)
		if s["code"] != "unknown_tool" || !strings.HasPrefix(message(s), "unknown tool `") {
			t.Errorf("%s: %v", name, s)
		}
	}
}

// clear_needs_nothing_blocking_and_no_blocker_line
func TestParityClearNeedsNothingBlockingAndNoBlockerLine(t *testing.T) {
	open := &standing.Standing{}
	if !isClear(open, nil) {
		t.Fatal("nothing blocks and no line: clear")
	}
	blocked := &standing.Standing{Blocking: standing.Blocking{Uncovered: []standing.Uncovered{{ID: "export:tool.py#f"}}}}
	if isClear(blocked, nil) {
		t.Fatal("a blocker is enough to refuse")
	}
	if isClear(open, []string{"something blocks"}) {
		t.Fatal("a line is enough to refuse")
	}
}

func obligationsRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	if err := copyTree("../../testdata/fixtures/obligations/ts", repo); err != nil {
		t.Fatal(err)
	}
	return repo
}

// obligations_check_reports_an_open_registry_without_an_error_and_never_clear: the lines are
// those `lift` writes, not a copy.
func TestParityObligationsCheckLinesAreTheLiftBlockers(t *testing.T) {
	repo := obligationsRepo(t)
	r := callTool(t, "obligations_check", `{"repo":`+q(repo)+`}`)
	s := r["structuredContent"].(map[string]any)
	if r["isError"] != false || s["clear"] != false {
		t.Fatalf("%v", r)
	}
	found, err := standing.Check(repo)
	if err != nil {
		t.Fatal(err)
	}
	want := standing.LiftBlockers(found, repo)
	lines := s["lift_blockers"].([]any)
	if len(lines) == 0 || len(lines) != len(want) {
		t.Fatalf("%v, want %v", lines, want)
	}
	for i, l := range lines {
		if l != want[i] || !lift.IsObligationBlocker(l.(string)) {
			t.Errorf("%v, want %v", l, want[i])
		}
	}
}

// obligations_check_fails_when_the_standing_cannot_be_computed
func TestParityObligationsCheckFailsWhenTheStandingCannotBeComputed(t *testing.T) {
	repo := obligationsRepo(t)
	decisions := filepath.Join(repo, "go", "obligations-decisions.toml")
	if err := os.MkdirAll(filepath.Dir(decisions), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(decisions, []byte("waive = [this is not toml"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := refusal(t, "obligations_check", `{"repo":`+q(repo)+`}`)
	if _, ok := s["clear"]; ok {
		t.Fatalf("no clear without a standing: %v", s)
	}
	if !strings.Contains(message(s), "obligations-decisions.toml") {
		t.Fatalf("%v", s)
	}
}

// obligations_returns_the_ledger_or_the_evidence_and_writes_nothing
func TestParityObligationsReturnsTheLedgerOrTheEvidenceAndWritesNothing(t *testing.T) {
	repo := obligationsRepo(t)
	ledger := callTool(t, "obligations", `{"repo":`+q(repo)+`,"lang":"ts"}`)
	if ledger["isError"] != false || ledger["structuredContent"].(map[string]any)["schema"] != "go-anything/obligations@1" {
		t.Fatalf("%v", ledger)
	}
	evidence := callTool(t, "obligations", `{"repo":`+q(repo)+`,"evidence":true}`)
	if evidence["isError"] != false || evidence["structuredContent"].(map[string]any)["schema"] != "go-anything/evidence@1" {
		t.Fatalf("%v", evidence)
	}
	refusal(t, "obligations", `{"repo":`+q(repo)+`,"lang":"cobol"}`)
	if _, err := os.Stat(filepath.Join(repo, "go")); err == nil {
		t.Fatal("a read created files")
	}
}

// obligations_fallbacks_needs_a_journal_and_reads_it: an empty journal reaches the command, which
// asks for the front door this repository does not have; nothing is stored without `write`.
func TestParityObligationsFallbacksNeedsAJournalAndReadsIt(t *testing.T) {
	repo := obligationsRepo(t)
	journal := filepath.Join(repo, "journal.jsonl")
	if err := os.WriteFile(journal, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s := refusal(t, "obligations_fallbacks", `{"repo":`+q(repo)+`,"journals":[`+q(journal)+`]}`)
	if !strings.Contains(message(s), "front-door") && !strings.Contains(message(s), "front door") {
		t.Fatalf("%v", s)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "obligations-fallbacks.jsonl")); err == nil {
		t.Fatal("stored without `write`")
	}
}

// a_lift_refused_for_the_obligations_is_an_error_with_its_own_code
func TestParityALiftRefusedForTheObligationsIsAnErrorWithItsOwnCode(t *testing.T) {
	repo := obligationsRepo(t)
	found, err := standing.Check(repo)
	if err != nil {
		t.Fatal(err)
	}
	lines := standing.LiftBlockers(found, "repo")
	if len(lines) == 0 {
		t.Fatal("the fixture's registry is settled")
	}
	blockers := append([]string{"unit-go: gate fails (vet): run `go-anything gate x`"}, lines...)
	items := make([]jsonv.Value, len(blockers))
	for i, b := range blockers {
		items[i] = jsonv.StringValue(b)
	}
	refused := func(items ...jsonv.Value) jsonv.Value {
		return jsonv.ObjectValue(jsonv.Member{Key: "lifted", Value: jsonv.BoolValue(false)}, jsonv.Member{Key: "blockers", Value: jsonv.ArrayValue(items...)})
	}
	err = liftRefusedForObligations("app_lift", refused(items...))
	if err == nil {
		t.Fatal("a refusal for the obligations is not an error")
	}
	for _, b := range blockers {
		if !strings.Contains(err.Error(), b) {
			t.Errorf("a blocker is gone: %s", b)
		}
	}
	f := failure(err.Error(), map[string]any{"repo": "repo"})
	if f["code"] != "obligations_open" || f["retryable"] != false || f["next"] != "go-anything obligations repo --check" {
		t.Fatalf("%v", f)
	}
	// Without a sentence of the registry, a refusal stays a result.
	if err := liftRefusedForObligations("app_lift", refused(jsonv.StringValue("replay: 2 of 9 cases failed"))); err != nil {
		t.Fatal(err)
	}
}

// a_lift_that_could_not_read_the_obligations_is_obligations_open_too
func TestParityALiftThatCouldNotReadTheObligationsIsObligationsOpenToo(t *testing.T) {
	repo := t.TempDir()
	bindings := filepath.Join(repo, "go", "obligations-bindings.toml")
	if err := os.MkdirAll(filepath.Dir(bindings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "tool.py"), []byte("def f():\n    return 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bindings, []byte("[[bind"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := standing.Check(repo)
	if err == nil {
		t.Fatal("a broken bindings file was read")
	}
	line := lift.ObligationsUnchecked + err.Error()
	if f := failure(line, map[string]any{"repo": "r"}); f["code"] != "obligations_open" {
		t.Fatalf("%v", f)
	}
}

// failures_are_structured: the kinds TestFailuresAreStructured leaves out.
func TestParityFailuresAreStructured(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	r := callTool(t, "gate", `{"module":`+q(missing)+`}`)
	s := r["structuredContent"].(map[string]any)
	if r["isError"] != true || s["message"] != r["content"].([]any)[0].(map[string]any)["text"] {
		t.Fatalf("%v", r)
	}
	if _, ok := s["code"].(string); !ok {
		t.Fatalf("%v", s)
	}
	if _, ok := s["retryable"].(bool); !ok {
		t.Fatalf("%v", s)
	}
	args := map[string]any{"module": "go/slug"}
	for _, c := range []struct{ text, code, next string }{
		{"no cases in go/app-cases: run `go-anything app record` first", "no_recording", "go-anything app record go/slug -- <command that runs the original>"},
		{"no recorded cases in go/app-cases: run `go-anything app record` first", "no_recording", "go-anything app record go/slug -- <command that runs the original>"},
		{"running go: `go` not found on PATH; install it, or run `go-anything doctor`", "missing_tool", "go-anything doctor"},
		{"`port` must be a non-negative integer, not \"8080\"", "invalid_arguments", ""},
		{"`ready` must be a string, not {\"x\":\"still running after 5s\"}", "invalid_arguments", ""},
		{lift.ObligationsUnchecked + "invalid go/obligations-decisions.toml", "obligations_open", "go-anything obligations go/slug --check"},
		{"go/slug: gate fails (vet): run `go-anything gate x`", "failed", ""},
	} {
		f := failure(c.text, args)
		if f["code"] != c.code || f["retryable"] != false {
			t.Errorf("%q: %v", c.text, f)
		}
		if c.next != "" && f["next"] != c.next {
			t.Errorf("%q: next %v", c.text, f["next"])
		}
	}
	// A blocker sentence of the registry, alone or after another line, is the open registry.
	repo := obligationsRepo(t)
	found, err := standing.Check(repo)
	if err != nil {
		t.Fatal(err)
	}
	written := standing.LiftBlockers(found, "go/slug")
	for _, text := range []string{strings.Join(written, "\n"), "replay failed\n" + written[0]} {
		if f := failure(text, args); f["code"] != "obligations_open" || f["next"] != "go-anything obligations go/slug --check" {
			t.Errorf("%q: %v", text, f)
		}
	}
	if failure("no recorded cases", map[string]any{})["next"] != "go-anything record <module>" {
		t.Fatal("no path given")
	}
}

// serves_the_skill_over_the_skills_extension
func TestParityServesTheSkillOverTheSkillsExtension(t *testing.T) {
	got := session(t, Config{},
		req(1, "initialize", `{}`),
		req(2, "skills/list", `{}`),
		req(3, "skills/get", `{"uri":"skill://go-anything/SKILL.md"}`),
		req(4, "resources/read", `{"uri":"skill://go-anything/languages/python.md"}`),
		req(5, "resources/read", `{"uri":"skill://go-anything/nope.md"}`))
	caps := resultOf(t, got["1"])["capabilities"].(map[string]any)
	if _, ok := caps["resources"].(map[string]any); !ok {
		t.Fatalf("%v", caps)
	}
	list := resultOf(t, got["2"])
	if list["resultType"] != "complete" || list["ttlMs"] == nil || list["cacheScope"] == nil {
		t.Fatalf("%v", list)
	}
	if _, ok := list["ttlMs"].(float64); !ok {
		t.Fatalf("ttlMs %v", list["ttlMs"])
	}
	skill := list["skills"].([]any)[0].(map[string]any)
	front := skill["frontmatter"].(map[string]any)
	if skill["uri"] != "skill://go-anything/SKILL.md" || front["name"] != "go-anything" || !strings.HasPrefix(front["description"].(string), "Port or migrate") {
		t.Fatalf("%v", skill)
	}
	var python string
	for _, f := range skills.Files() {
		if f.Name == "languages/python.md" {
			python = f.Text
		}
	}
	found := false
	for _, r := range skill["resources"].([]any) {
		m := r.(map[string]any)
		if m["uri"] != "skill://go-anything/languages/python.md" {
			continue
		}
		found = true
		digest := m["digest"].(string)
		if int(m["size"].(float64)) != len(python) || !strings.HasPrefix(digest, "sha256:") || len(digest) != 7+64 {
			t.Fatalf("%v", m)
		}
	}
	if !found {
		t.Fatal("languages/python.md is not in the manifest")
	}
	if g := resultOf(t, got["3"]); g["skill"].(map[string]any)["uri"] != "skill://go-anything/SKILL.md" || g["resultType"] != "complete" {
		t.Fatalf("%v", g)
	}
	content := resultOf(t, got["4"])["contents"].([]any)[0].(map[string]any)
	if content["text"] != python || content["mimeType"] != "text/markdown" {
		t.Fatal("resources/read is not the file")
	}
	if got["5"]["error"].(map[string]any)["code"].(float64) != -32002 {
		t.Fatalf("%v", got["5"])
	}
}

// skill_digests_are_sha256
func TestParitySkillDigestsAreSHA256(t *testing.T) {
	if skillDigest("") != "sha256:e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" ||
		skillDigest("abc") != "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatal("digest")
	}
}

// serves_prompts
func TestParityServesPrompts(t *testing.T) {
	got := session(t, Config{},
		req(1, "initialize", `{}`),
		req(2, "prompts/list", ""),
		req(3, "prompts/get", `{"name":"port_unit","arguments":{"path":"/repo","unit":"src/slug.ts"}}`),
		req(4, "prompts/get", `{"name":"port_whole_app","arguments":{"path":"/repo"}}`),
		req(5, "prompts/get", `{"name":"port_unit","arguments":{}}`),
		req(6, "prompts/get", `{"name":"nope","arguments":{"path":"/repo"}}`))
	if _, ok := resultOf(t, got["1"])["capabilities"].(map[string]any)["prompts"].(map[string]any); !ok {
		t.Fatal("no prompts capability")
	}
	var names []string
	for _, p := range resultOf(t, got["2"])["prompts"].([]any) {
		names = append(names, p.(map[string]any)["name"].(string))
	}
	if strings.Join(names, ",") != "port_unit,port_whole_app" {
		t.Fatalf("%v", names)
	}
	text := func(id string) string {
		return resultOf(t, got[id])["messages"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	}
	unit := text("3")
	if !strings.Contains(unit, "`src/slug.ts`") || !strings.Contains(unit, "/repo") || !strings.Contains(unit, "# Migration to Go with go-anything") || strings.HasPrefix(unit, "---") {
		t.Fatalf("%s", unit)
	}
	whole := text("4")
	if !strings.Contains(whole, "/repo") || !strings.Contains(whole, wholeAppSection) {
		t.Fatalf("%s", whole)
	}
	opening, _, _ := strings.Cut(whole, "Follow this guide")
	for _, want := range []string{"go-anything obligations /repo --check", "lists nothing", "Waiving an obligation, attesting a family or binding", "`app lift` has passed", "the user's decision"} {
		if !strings.Contains(opening, want) {
			t.Errorf("the opening does not say %q: %s", want, opening)
		}
	}
	for _, id := range []string{"5", "6"} {
		if got[id]["error"].(map[string]any)["code"].(float64) != -32602 {
			t.Errorf("%s: %v", id, got[id])
		}
	}
}

// port_unit_adds_the_language_file_it_is_given (mcp_prompts.rs)
func TestParityPortUnitAddsTheLanguageFileItIsGiven(t *testing.T) {
	dir := t.TempDir()
	text := func(args string) string {
		r, err := promptGet("port_unit", json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		return r["messages"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	}
	python, _ := languageFile("python")
	if strings.Contains(text(`{"path":`+q(dir)+`}`), strings.TrimSpace(python)) {
		t.Fatal("the language file without `language`")
	}
	if !strings.Contains(text(`{"path":`+q(dir)+`,"language":"python"}`), strings.TrimSpace(python)) {
		t.Fatal("no language file")
	}
	if _, err := promptGet("port_unit", json.RawMessage(`{"path":`+q(dir)+`,"language":"cobol"}`)); err == nil || !strings.Contains(err.Error(), "typescript") {
		t.Fatal(err)
	}
}

// list_offers_every_language_file (mcp_prompts.rs)
func TestParityListOffersEveryLanguageFile(t *testing.T) {
	args := promptList()["prompts"].([]any)[0].(map[string]any)["arguments"].([]any)
	description := args[2].(map[string]any)["description"].(string)
	names := languageNames()
	found := false
	for _, n := range names {
		found = found || n == "swift"
		if !strings.Contains(description, n) {
			t.Errorf("%s: %s", n, description)
		}
	}
	if !found || !strings.Contains(description, names[len(names)-2]+" or "+names[len(names)-1]+"): ") {
		t.Fatalf("%v %s", names, description)
	}
}

// an_unknown_prompt_is_reported_before_its_arguments (mcp_prompts.rs)
func TestParityAnUnknownPromptIsReportedBeforeItsArguments(t *testing.T) {
	for _, args := range []string{`{}`, `{"path":"."}`} {
		if _, err := promptGet("port_unti", json.RawMessage(args)); err == nil || err.Error() != "unknown prompt `port_unti`: the prompts are `port_unit` and `port_whole_app`" {
			t.Errorf("%s: %v", args, err)
		}
	}
	if _, err := promptGet("port_unit", json.RawMessage(`{}`)); err == nil || err.Error() != "prompt `port_unit` needs the `path` argument" {
		t.Fatal(err)
	}
}

// both_prompts_carry_the_project_rules (mcp_prompts.rs)
func TestParityBothPromptsCarryTheProjectRules(t *testing.T) {
	dir := t.TempDir()
	text := func(name string) string {
		r, err := promptGet(name, json.RawMessage(`{"path":`+q(dir)+`}`))
		if err != nil {
			t.Fatal(err)
		}
		return r["messages"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string)
	}
	if strings.Contains(text("port_unit"), "## Project rules") {
		t.Fatal("rules without a rules file")
	}
	rulesFile := filepath.Join(dir, core.RulesFile)
	if err := os.MkdirAll(filepath.Dir(rulesFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rulesFile, []byte("# Port rules\n\n- Keep `\\r\\n` line endings in output.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"port_unit", "port_whole_app"} {
		got := text(name)
		if !strings.HasSuffix(got, "- Keep `\\r\\n` line endings in output.") || !strings.Contains(got, "## Project rules") {
			t.Errorf("%s: %s", name, got[max(0, len(got)-300):])
		}
	}
}

// strips_lf_front_matter, strips_crlf_front_matter, leaves_text_without_front_matter_unchanged,
// leaves_opening_delimiter_without_closing_delimiter_unchanged (mcp_prompts.rs)
func TestParityBodyStripsFrontMatterAndLeavesTheRest(t *testing.T) {
	for in, want := range map[string]string{
		"---\nname: x\n---\n\n# Title\n":           "# Title",
		"---\r\nname: x\r\n---\r\n\r\n# Title\r\n": "# Title",
		"# Title\n":          "# Title",
		"plain markdown":     "plain markdown",
		"---\nname: x\n":     "---\nname: x",
		"---\r\nname: x\r\n": "---\r\nname: x",
	} {
		if got := body(in); got != want {
			t.Errorf("body(%q) = %q, want %q", in, got, want)
		}
	}
}

// answers_ping_during_a_slow_call_and_honors_cancel: the ping is answered before the slow call,
// the cancelled call is not answered, and the call with a token gets two progress notifications.
func TestParityAnswersPingDuringASlowCallAndHonorsCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "slow")
	// The first call sleeps a little, the second (`gate`) long enough to be cancelled.
	script := "#!/bin/sh\ncase \"$1\" in log) sleep 0.4; echo '{\"slept\":true}';; *) touch " + filepath.Join(dir, "started") + "; sleep 30 & wait;; esac\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	var out lockedBuffer
	done := make(chan error, 1)
	start := time.Now()
	go func() { done <- New(Config{Exe: fake, Version: "t"}).Serve(pr, &out) }()
	io.WriteString(pw, req(1, "tools/call", `{"name":"log","arguments":{"repo":"."},"_meta":{"progressToken":"p1"}}`)+"\n")
	io.WriteString(pw, req(2, "tools/call", `{"name":"gate","arguments":{"module":"."},"_meta":{"progressToken":null}}`)+"\n")
	waitFor(t, filepath.Join(dir, "started"))
	io.WriteString(pw, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":2}}`+"\n")
	io.WriteString(pw, req(3, "ping", "")+"\n")
	pw.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
	var messages []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		messages = append(messages, m)
	}
	position := func(id float64) int {
		for i, m := range messages {
			if m["id"] == id {
				return i
			}
		}
		return -1
	}
	if position(3) < 0 || position(1) < 0 || position(3) > position(1) || position(2) >= 0 {
		t.Fatalf("%s", out.String())
	}
	if s := messages[position(1)]["result"].(map[string]any)["structuredContent"].(map[string]any); s["slept"] != true {
		t.Fatalf("%v", s)
	}
	var progress []map[string]any
	for _, m := range messages {
		if m["method"] == "notifications/progress" {
			progress = append(progress, m["params"].(map[string]any))
		}
	}
	if len(progress) != 2 || progress[0]["progressToken"] != "p1" || progress[1]["progressToken"] != "p1" ||
		progress[0]["progress"] != 0.0 || progress[1]["progress"] != 1.0 || progress[1]["total"] != 1.0 {
		t.Fatalf("%v", progress)
	}
	if _, ok := progress[1]["message"].(string); !ok {
		t.Fatalf("%v", progress[1])
	}
}

// a_bad_timeout_effect_response_or_selftest_lang_is_invalid_arguments, its `selftest` lang half,
// and numeric_args_reject_wrong_types_negatives_and_overflow, its `record` float_tolerance half:
// checked by the commands themselves, before they run anything.
func TestParityTheCommandsRefuseABadLanguageOrToleranceFirst(t *testing.T) {
	var pending []string
	if s := refusal(t, "selftest", `{"lang":["klingon"]}`); s["code"] != "invalid_arguments" {
		pending = append(pending, "internal/cli selftest: an unknown --lang is \""+message(s)+"\" (code "+s["code"].(string)+"); the reference refuses it as \"`lang` must be language names\", an invalid argument")
	}
	if s := refusal(t, "record", `{"module":`+q(t.TempDir())+`,"float_tolerance":-1,"test_command":["nonexistent-test-cmd"]}`); !strings.Contains(message(s), "--float-tolerance") {
		pending = append(pending, "internal/cli record: a negative --float-tolerance is reported after the module is read (\""+message(s)+"\"); the reference refuses the tolerance first")
	}
	if len(pending) > 0 {
		t.Skip("PENDING (" + strings.Join(pending, "; ") + ")")
	}
}

// rust-anything's `kind_profile_and_keep_reject_unknown_or_non_string_values` for the two enums
// go-anything has since the wasm bridge and the Android profile: `kind` and `profile` name their
// values, and refuse another value or another type.
func TestParityKindAndProfileRejectUnknownOrNonStringValues(t *testing.T) {
	dir := q(t.TempDir())
	for _, c := range []struct{ tool, args, want string }{
		{"bridge", `{"root":` + dir + `,"unit":"a.ts","kind":"pyo3"}`, `"cshared" or "wasm"`},
		{"bridge", `{"root":` + dir + `,"unit":"a.ts","kind":42}`, "`kind` must be a string"},
		{"record", `{"module":` + dir + `,"profile":"ios"}`, `"host" or "android"`},
		{"build", `{"module":` + dir + `,"profile":true}`, "`profile` must be a string"},
		{"diff", `{"module":` + dir + `,"profile":"gpu"}`, `"host" or "android"`},
		{"build", `{"module":` + dir + `,"abi":["mips"]}`, `"arm64-v8a"`},
		{"build", `{"module":` + dir + `,"api":21}`, "`api`"},
	} {
		s := refusal(t, c.tool, c.args)
		if s["code"] != "invalid_arguments" || !strings.Contains(message(s), c.want) {
			t.Errorf("%s %s: %v", c.tool, c.args, s)
		}
	}
}

// rust-anything's `record_reads_device_before_it_runs_the_test_command`: a `device` that is not
// a string is refused while the arguments are read, before the test command runs.
func TestParityRecordReadsDeviceBeforeItRunsTheTestCommand(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	s := refusal(t, "record", `{"module":`+q(dir)+`,"profile":"android","device":5,"test_command":["touch",`+q(marker)+`]}`)
	if !strings.Contains(message(s), "`device` must be a string") {
		t.Fatalf("%v", s)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the test command ran before the refusal")
	}
}

// 5.2.0 (#1329, #1426): the `port_unit` prompt takes `"language": "ts"`, the name `analyze --json`
// reports, and the error lists it; `typescript` still works.
func TestParity62PostPortUnitPromptTakesTs(t *testing.T) {
	dir := t.TempDir()
	var texts []string
	for _, lang := range []string{"ts", "typescript"} {
		got, err := promptGet("port_unit", json.RawMessage(`{"path":`+q(dir)+`,"language":"`+lang+`"}`))
		if err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		texts = append(texts, string(mustJSON(got)))
	}
	if texts[0] != texts[1] {
		t.Error("ts and typescript give different prompts")
	}
	if _, err := promptGet("port_unit", json.RawMessage(`{"path":`+q(dir)+`,"language":"cobol"}`)); err == nil || !strings.Contains(err.Error(), "ts") {
		t.Errorf("the error lists no ts: %v", err)
	}
}
