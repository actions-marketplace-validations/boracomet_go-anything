package loop

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/python"
	_ "github.com/boracomet/go-anything/internal/lang/ts"
	"github.com/boracomet/go-anything/internal/profile"
)

// Ports of the unit tests of rust-anything's go.rs.

func strp(s string) *string { return &s }

func hot(name string, pct float64, unit bool, params []string, batch *string) profile.Hot {
	h := profile.Hot{
		Name: name, File: "app.py", Line: 1, Exported: true, SelfMs: 1, TotalMs: profile.Float(pct), TotalPct: profile.Float(pct),
		Callers: []profile.Caller{{Name: "main", File: "app.py", Line: 9, Ms: profile.Float(pct)}},
		Advice:  "Hot, outside the analyzed units.", Portable: unit, Params: params, Batch: batch,
	}
	if params == nil {
		h.Params = []string{}
	}
	if unit {
		h.Unit = strp("app.py")
	}
	return h
}

func report(hot ...profile.Hot) *profile.Report {
	return &profile.Report{Schema: profile.Schema, Language: core.LangPython, Command: []string{"python3", "app.py"}, TotalMs: 100, RepoPct: 100, Hot: hot}
}

func mustPick(t *testing.T, r *profile.Report, function string) *Pick {
	t.Helper()
	p, err := choose(r, function)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func pickErr(t *testing.T, r *profile.Report, function string) string {
	t.Helper()
	_, err := choose(r, function)
	if err == nil {
		t.Fatalf("picked from %+v", r.Hot)
	}
	return err.Error()
}

// go.rs `the_outermost_portable_function_with_arguments_wins`.
func TestTheOutermostPortableFunctionWithArgumentsWins(t *testing.T) {
	p := mustPick(t, report(
		hot("main", 99, true, nil, nil),
		hot("load", 95, false, []string{"path"}, nil),
		hot("dedupe", 90, true, []string{"names", "limit"}, nil),
		hot("levenshtein", 85, true, []string{"a", "b"}, strp("levenshtein:b")),
	), "")
	if p.Function != "dedupe" || p.Batch != nil || !strings.Contains(p.Why, "outermost") {
		t.Errorf("%+v", p)
	}
}

// go.rs `a_loop_the_profile_batches_is_bridged_with_its_batch`.
func TestALoopTheProfileBatchesKeepsItsBatchAdvice(t *testing.T) {
	p := mustPick(t, report(hot("main", 99, true, nil, nil), hot("levenshtein", 85, true, []string{"a", "b"}, strp("levenshtein:b"))), "")
	if p.Batch == nil || *p.Batch != "levenshtein:b" || !strings.Contains(p.Why, "so it is bridged with `--batch levenshtein:b`") {
		t.Errorf("%+v", p)
	}
}

// go.rs `a_named_function_must_be_portable`.
func TestANamedFunctionMustBePortable(t *testing.T) {
	r := report(hot("load", 95, false, []string{"path"}, nil))
	for _, name := range []string{"load", "missing", ""} {
		pickErr(t, r, name)
	}
}

// go.rs `a_function_that_mostly_waits_on_child_processes_is_passed_over`.
func TestAFunctionThatMostlyWaitsOnChildProcessesIsPassedOver(t *testing.T) {
	waits := hot("run_all", 40, true, []string{"n"}, nil)
	pct := profile.Float(95)
	waits.ChildPct = &pct
	r := report(waits, hot("main", 99, true, nil, nil))
	r.ChildPct = 38
	r.ChildProcesses = []profile.ChildProcess{{Command: strp("git"), File: "app.py", Line: 4, Function: "run_all", Ms: 38, Share: 38}}
	none := pickErr(t, r, "")
	if !strings.HasPrefix(none, "no hot function to port: the ones that could cross the bridge mostly wait on child processes. 38% of the run waits on child processes (`git` from `app.py:4`).") {
		t.Errorf("%s", none)
	}
	r.Hot = append(r.Hot, hot("parse", 30, true, []string{"text"}, nil))
	if p := mustPick(t, r, ""); p.Function != "parse" {
		t.Errorf("%s", p.Function)
	}
}

// go.rs `a_named_function_bridge_keeps_says_so_even_when_it_waits`.
func TestANamedFunctionBridgeKeepsSaysSoEvenWhenItWaits(t *testing.T) {
	h := hot("each", 80, true, []string{"items"}, nil)
	h.JSOnly = strp("takes or returns a function")
	pct := profile.Float(70)
	h.ChildPct = &pct
	if err := pickErr(t, report(h), "each"); !strings.Contains(err, "cannot be bridged") || !strings.Contains(err, "takes or returns a function") {
		t.Errorf("%s", err)
	}
}

// go.rs `empty_profile_suggests_a_workload_that_runs_repository_code`.
func TestAnEmptyProfileSuggestsAWorkloadThatRunsRepositoryCode(t *testing.T) {
	r := report()
	r.RepoPct = 0
	err := pickErr(t, r, "")
	if !strings.Contains(err, "the profile found no significant time in the repository's own code") || !strings.Contains(err, "Try a workload that spends more time in that code") {
		t.Errorf("%s", err)
	}
}

// go.rs `none_eligible_message_uses_singular_and_plural_count`.
func TestNoneEligibleCountsInTheSingularAndPlural(t *testing.T) {
	if err := pickErr(t, report(hot("main", 99, true, nil, nil)), ""); !strings.Contains(err, "none of the 1 hot function is exported") {
		t.Errorf("%s", err)
	}
	if err := pickErr(t, report(hot("main", 99, true, nil, nil), hot("cli", 80, true, nil, nil)), ""); !strings.Contains(err, "none of the 2 hot functions is exported") {
		t.Errorf("%s", err)
	}
}

// go.rs `a_named_function_bridge_keeps_says_why_and_yields_to_one_that_can_cross`.
func TestANamedFunctionBridgeKeepsSaysWhyAndYieldsToOneThatCanCross(t *testing.T) {
	kept := func() profile.Hot {
		h := hot("calc", 60, true, []string{"xs", "cb"}, nil)
		h.JSOnly = strp("takes or returns a function")
		return h
	}
	if err := pickErr(t, report(kept()), "calc"); !strings.Contains(err, "`bridge` keeps it in Python: takes or returns a function") {
		t.Errorf("%s", err)
	}
	if p := mustPick(t, report(kept(), hot("calc", 20, true, []string{"n"}, nil)), "calc"); p.TotalPct != 20 {
		t.Errorf("%v", p.TotalPct)
	}
}

// go.rs `functions_bridge_keeps_are_left_to_bridge_for_their_reason` and
// `the_other_functions_and_classes_of_the_file_stay_in_the_original`.
func TestTheOtherExportsOfTheFileStayInTheOriginal(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "lib.py"), []byte("def hot(xs):\n    return xs\n\n\ndef cold(x):\n    return x\n\n\nclass Table:\n    def __init__(self, n):\n        self.n = n\n\n    def render(self):\n        return str(self.n)\n"), 0o644)
	kept, err := others(root, core.LangPython, "lib.py", "hot")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, k := range kept {
		names = append(names, strings.SplitN(k, ":", 2)[0])
	}
	// The reference keeps `cold` and `Table`. Here the Python plugin already keeps `Table` in the
	// original for a reason of its own (a public attribute), so it is left to `bridge`.
	if !reflect.DeepEqual(names, []string{"cold"}) || !strings.HasSuffix(kept[0], ": not hot in the profiled run; `go` ports one function") {
		t.Errorf("%q", kept)
	}
	os.WriteFile(filepath.Join(root, "lib.py"), []byte("def hot(xs: list[int]) -> int:\n    return len(xs)\n\n\nclass Counter:\n    def __init__(self, start: int):\n        self._n = start\n\n    def bump(self) -> int:\n        self._n += 1\n        return self._n\n"), 0o644)
	kept, _ = others(root, core.LangPython, "lib.py", "hot")
	if !reflect.DeepEqual(kept, []string{"Counter: not hot in the profiled run; `go` ports one function"}) {
		t.Errorf("a class that can cross stays in the original: %q", kept)
	}
	os.WriteFile(filepath.Join(root, "plug.js"), []byte("export function each(items, visit) { for (const it of items) visit(it); }\nexport function half(n) { return n / 2; }\nexport function third(n) { return n / 3; }\n"), 0o644)
	os.WriteFile(filepath.Join(root, "plug.d.ts"), []byte("export declare function each<T>(items: T[], visit: (item: T) => void): void;\n"), 0o644)
	kept, err = others(root, core.LangTS, "plug.js", "half")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(kept, []string{"third: not hot in the profiled run; `go` ports one function"}) {
		t.Errorf("%q", kept)
	}
}

// go.rs `agents_run_headless_and_others_as_given`.
func TestAgentsRunHeadlessAndOthersAsGiven(t *testing.T) {
	claude, _ := AgentCommand("claude")
	if claude.Args[0] != "claude" || !reflect.DeepEqual(claude.Args[1:6], []string{"-p", "--permission-mode", "acceptEdits", "--output-format", "json"}) {
		t.Errorf("%q", claude.Args)
	}
	codex, _ := AgentCommand("codex")
	if !reflect.DeepEqual(codex.Args[1:], []string{"exec", "--json", "--sandbox", "workspace-write", "-"}) {
		t.Errorf("%q", codex.Args)
	}
	own, _ := AgentCommand("my-agent --fast")
	if !reflect.DeepEqual(own.Args, []string{"my-agent", "--fast"}) {
		t.Errorf("%q", own.Args)
	}
	if _, err := AgentCommand("  "); err == nil {
		t.Error("an empty agent was accepted")
	}
}

// go.rs `a_slower_port_stays_off_and_says_where_the_speed_is`.
func TestASlowerPortSaysWhereTheSpeedIs(t *testing.T) {
	batched := SlowerAdvice(mustPick(t, report(hot("score", 85, true, []string{"q", "text"}, strp("score:text"))), ""), 0.13)
	for _, want := range []string{"7.7x slower", "`ScoreBatch`", "`main` (app.py:9)"} {
		if !strings.Contains(batched, want) {
			t.Errorf("%q not in %s", want, batched)
		}
	}
	plain := SlowerAdvice(mustPick(t, report(hot("dedupe", 85, true, []string{"names"}, nil)), ""), 0.5)
	if !strings.Contains(plain, "2.0x slower") || !strings.Contains(plain, "--function") {
		t.Errorf("%s", plain)
	}
	for speedup, want := range map[float64]string{31.42: "31.4x faster", 1.04: "1.04x faster", 1.2: "1.2x faster", 0.97: "1.03x slower", 0.96: "1.04x slower", 0.9: "1.1x slower", 0.5: "2.0x slower"} {
		if got := harness.SpeedPhrase(speedup); got != want {
			t.Errorf("SpeedPhrase(%v) = %q", speedup, got)
		}
	}
}

// go.rs `a_crate_of_the_same_name_for_another_file_is_not_kept`.
func TestAModuleOfTheSameNameForAnotherFileIsNotKept(t *testing.T) {
	manifest := func(unit string) *core.Manifest {
		return &core.Manifest{Unit: unit, Language: core.LangPython, Exports: []core.Export{{Name: "score", File: unit}}}
	}
	p := &Pick{Function: "score", File: "pkg/b.py", Line: 1, TotalPct: 75}
	if err := checkKept("go/score-go", manifest("pkg/a.py"), p); err == nil || !strings.Contains(err.Error(), "ports pkg/a.py, not pkg/b.py") {
		t.Errorf("%v", err)
	}
	if checkKept("go/score-go", manifest("pkg/b.py"), p) != nil || checkKept("go/score-go", manifest("./pkg/b.py"), p) != nil {
		t.Error("the same file was not kept")
	}
	other := *p
	other.Function = "rank"
	if err := checkKept("go/score-go", manifest("pkg/b.py"), &other); err == nil || !strings.Contains(err.Error(), "exists for other functions") {
		t.Errorf("%v", err)
	}
}

// go.rs `the_diff_line_never_counts_an_accepted_case_as_a_match`: "13/13 cases match" was printed
// over eight wrong cases, each accepted by an entry the agent had written.
func TestTheDiffLineNeverCountsAnAcceptedCaseAsAMatch(t *testing.T) {
	d := &harness.Outcome{Total: 13, Passed: 13, Accepted: 8}
	if got := diffLine(d); got != "diff: 5/13 cases match exactly, 8 accepted as known differences (known-diffs.jsonl)" {
		t.Errorf("%s", got)
	}
	d.Accepted = 0
	if got := diffLine(d); got != "diff: 13/13 cases match" {
		t.Errorf("%s", got)
	}
}

// go.rs `a_kept_recording_reports_how_many_cases_threw`.
func TestAKeptRecordingReportsHowManyCasesThrew(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(`{"fn":"f","args":[1],"ok":1}`+"\n"+`{"fn":"f","args":[null],"error":"TypeError: x"}`+"\n\n"+`{"fn":"f","args":[2],"ok":2}`+"\n"), 0o644)
	f := keptFacts(dir)
	if f.Cases != 3 || f.Threw != 1 || f.Generated != nil || f.Captured != nil {
		t.Errorf("%+v", f)
	}
}

// go.rs `crate_names_follow_the_function`.
func TestModuleNamesFollowTheFunction(t *testing.T) {
	for in, want := range map[string]string{"fuzzyScore": "fuzzy-score-go", "dedupe_names": "dedupe-names-go", "count_primes": "count-primes-go", "parseHTML2": "parse-html2-go"} {
		if got := ModuleName(in); got != want {
			t.Errorf("ModuleName(%q) = %q", in, got)
		}
	}
}

// go.rs `waiting_for_the_port_after_agent_turns_does_not_ask_for_an_agent`.
func TestWaitingForThePortAfterAgentTurnsDoesNotAskForAnAgent(t *testing.T) {
	failed, next := waitingForPort("fx", "go/fx-go/port/port.go", "go/fx-go/TASK.md", "", 0)
	if len(failed) != 0 || !strings.Contains(next, "--agent claude") {
		t.Errorf("%q %s", failed, next)
	}
	failed, next = waitingForPort("fx", "go/fx-go/port/port.go", "go/fx-go/TASK.md", "claude", 3)
	if strings.Contains(next, "pass --agent") || !strings.Contains(next, "--rounds") || len(failed) != 1 || !strings.Contains(failed[0], "after 3 turns of `claude`") {
		t.Errorf("%q %s", failed, next)
	}
}

// go.rs `go_progress_formatting_uses_singular_and_plural_counts`.
func TestProgressLinesCountInTheSingularAndPlural(t *testing.T) {
	if capturedLine(1) != "captured 1 real call from the workload" || capturedLine(1000) != "captured 1000 real calls from the workload" {
		t.Error(capturedLine(1), capturedLine(1000))
	}
	n := func(v int) *int { return &v }
	for _, c := range []struct {
		f    RecordingFacts
		want string
	}{
		{RecordingFacts{Cases: 1}, "recorded 1 case (0 threw in the original)"},
		{RecordingFacts{Cases: 1013, Generated: n(13), Captured: n(1000), Threw: 2}, "recorded 1013 cases (13 generated, 1000 captured from the workload; 2 threw in the original)"},
		{RecordingFacts{Cases: 13, Generated: n(13), Threw: 5}, "recorded 13 cases (13 generated, none captured from the workload; 5 threw in the original)"},
	} {
		if got := recordedLine(c.f); got != c.want {
			t.Errorf("%q", got)
		}
	}
	if gateLine(0) != "gate passed" || gateLine(1) != "gate: 1 check fails" || gateLine(2) != "gate: 2 checks fail" {
		t.Error("gate lines")
	}
}

// The task names the repository's rules when it has some (rules.rs's section).
func TestTheTaskCarriesTheRepositorysRules(t *testing.T) {
	root := t.TempDir()
	p := &Pick{Function: "f", File: "m.py", Line: 3, TotalPct: 50}
	if strings.Contains(Task(root, "go/f-go", p, []string{"python3", "m.py"}), "## Project rules") {
		t.Error("a section without rules")
	}
	os.MkdirAll(filepath.Join(root, "go"), 0o755)
	os.WriteFile(filepath.Join(root, core.RulesFile), []byte("- round half to even\n"), 0o644)
	task := Task(root, "go/f-go", p, []string{"python3", "m.py"})
	if !strings.Contains(task, "## Project rules") || !strings.Contains(task, "round half to even") || !strings.Contains(task, "took 50% of `python3 m.py`") {
		t.Errorf("%s", task)
	}
}

func TestStubsFindsWhatBridgeWroteAndFunctionsThatOnlyPanic(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "port"), 0o755)
	write := func(src string) { os.WriteFile(filepath.Join(dir, core.PortFile), []byte(src), 0o644) }
	write("package port\n\nfunc F() int {\n\tpanic(\"go-anything: not ported: f\")\n}\n")
	if got := stubs(dir); len(got) != 1 || !strings.Contains(got[0], "port.go:3 F") {
		t.Errorf("%q", got)
	}
	write("package port\n\nfunc F() int {\n\tpanic(\"later\")\n}\n")
	if len(stubs(dir)) != 1 {
		t.Error("a function that only panics is a stub")
	}
	write("package port\n\nfunc F(n int) int {\n\tif n < 0 {\n\t\tpanic(\"negative\")\n\t}\n\treturn n\n}\n")
	if got := stubs(dir); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

func compiledReport() *profile.Report {
	r := report()
	r.SourceMaps = []profile.ScriptMap{{Script: "dist/score.js", Sources: []string{"src/score.ts"}}}
	return r
}

func TestAWorkloadThatRunsCompiledCodeSaysWhyItCapturedNothing(t *testing.T) {
	r := report()
	if why := compiledFrom(r, "src/score.ts"); why != "" {
		t.Errorf("no compiled script, nothing to say: %s", why)
	}
	r = compiledReport()
	why := compiledFrom(r, "src/score.ts")
	if !strings.HasPrefix(why, "the workload runs `dist/score.js`, compiled from `src/score.ts`") || !strings.Contains(why, "npx tsx") {
		t.Errorf("%s", why)
	}
	if why := compiledFrom(r, "src/other.ts"); why != "" {
		t.Errorf("another file: %s", why)
	}
}

func TestASourceNodeCannotLoadIsRecordedFromTheScriptTheWorkloadRan(t *testing.T) {
	r := compiledReport()
	failed := errors.New("node failed (exit status: 1):\nWarning: Failed to load the ES module: /repo/src/score.ts")
	root := filepath.FromSlash("/repo")
	hint := recordFromCompiled(r, "src/score.ts", "/repo/go/score-all", root, failed)
	if !strings.HasSuffix(hint, "record /repo/go/score-all --module "+filepath.FromSlash("/repo/dist/score.js")+"`") ||
		!strings.Contains(hint, core.Name+" record") {
		t.Errorf("%s", hint)
	}
	if got := recordFromCompiled(r, "src/score.ts", "/repo/go/score-all", root, errors.New("node failed: TypeError: x is not a function")); got != "" {
		t.Errorf("another error: %s", got)
	}
	if got := recordFromCompiled(report(), "src/score.ts", "/repo/go/score-all", root, failed); got != "" {
		t.Errorf("no compiled script, nothing to suggest: %s", got)
	}
}
