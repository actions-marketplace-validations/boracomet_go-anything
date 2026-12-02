package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/doctor"
)

// runRoot runs the command line with args and returns what it printed.
func runRoot(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestRulesCommandAddsAndLists(t *testing.T) {
	repo := t.TempDir()
	out, err := runRoot(t, "rules", repo, "--add", "keep key order")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "has 1 rule.") {
		t.Errorf("add output = %q", out)
	}
	out, err = runRoot(t, "rules", repo, "--add", "keep key order")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Already a rule: keep key order") {
		t.Errorf("duplicate output = %q", out)
	}
	out, err = runRoot(t, "rules", repo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "- keep key order") {
		t.Errorf("list output = %q", out)
	}
}

func TestRulesCommandHintsWhenEmpty(t *testing.T) {
	repo := t.TempDir()
	out, err := runRoot(t, "rules", repo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "No port rules yet in ") || !strings.Contains(out, "--add") {
		t.Errorf("hint = %q", out)
	}
}

func TestRulesCommandRefusesAMissingFolder(t *testing.T) {
	if _, err := runRoot(t, "rules", t.TempDir()+"/missing", "--add", "x"); err == nil {
		t.Error("a missing folder was accepted")
	}
}

// The reference's `rules_are_added_once_and_listed`, through the command line: a rule already in
// the file is skipped, `--json` reports what was added, the file has its header and the rule once,
// and listing shows the rule.
func TestRulesCommandAddsOnceAndListsAsJSON(t *testing.T) {
	repo := t.TempDir()
	const first = "Dates print in the user's local time zone."
	const second = "Empty input prints nothing, not a blank line."
	if out, err := runRoot(t, "rules", repo, "--add", first, "--add", first); err != nil {
		t.Fatal(err)
	} else if !strings.Contains(out, "Added: "+first+"\n") || !strings.Contains(out, "Already a rule: "+first+"\n") ||
		!strings.Contains(out, " has 1 rule.\n") {
		t.Errorf("two equal rules in one call:\n%s", out)
	}
	out, err := runRoot(t, "rules", "--add", first, "--add", second, "--json", repo)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		File    string   `json:"file"`
		Rules   []string `json:"rules"`
		Added   []string `json:"added"`
		Skipped []string `json:"skipped"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if !reflect.DeepEqual(report.Added, []string{second}) || len(report.Rules) != 2 || !reflect.DeepEqual(report.Skipped, []string{first}) {
		t.Errorf("report = %+v", report)
	}
	text, err := os.ReadFile(filepath.Join(repo, "go", "RULES.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(text), "# Port rules\n") || strings.Count(string(text), "- Dates print") != 1 {
		t.Errorf("file:\n%s", text)
	}
	shown, err := runRoot(t, "rules", repo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(shown, "- "+second) {
		t.Errorf("listing:\n%s", shown)
	}
}

// `rules --json` on a repository without rules prints empty lists, as the reference's serde does:
// a consumer must not meet `null`.
func TestRulesCommandJSONHasEmptyListsNotNull(t *testing.T) {
	out, err := runRoot(t, "rules", "--json", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if !reflect.DeepEqual(report["rules"], []any{}) || !reflect.DeepEqual(report["added"], []any{}) {
		t.Errorf("report = %v", report)
	}
	if _, has := report["skipped"]; has {
		t.Errorf("skipped is printed when empty: %v", report)
	}
}

// `rules --json` prints `<`, `>` and `&` as written.
func TestRulesCommandJSONDoesNotEscapeMarkup(t *testing.T) {
	out, err := runRoot(t, "rules", "--json", "--add", "keep a && b < c", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `keep a && b < c`) {
		t.Errorf("markup was escaped:\n%s", out)
	}
}

// The reference's `a_missing_folder_is_named_and_nothing_is_created`, through the command line:
// the error names the folder as given, for a listing and for an add, and nothing is created.
func TestRulesCommandNamesAMissingFolderAndCreatesNothing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-repo")
	for _, args := range [][]string{{"rules", missing}, {"rules", "--add", "keep NaN as null", missing}} {
		_, err := runRoot(t, args...)
		if err == nil || !strings.Contains(err.Error(), "no folder "+missing) {
			t.Errorf("%v: %v", args, err)
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Errorf("%v created the missing root (%v)", args, err)
		}
	}
}

// The reference's `empty_rules_hint_includes_passed_folder_unless_dot`: the hint names the folder
// as it was given (quoted when it needs it), and for `.` it says only `rules --add`.
func TestRulesCommandHintNamesTheFolderUnlessDot(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "empty hint")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := runRoot(t, "rules", repo)
	if err != nil {
		t.Fatal(err)
	}
	want := "go-anything rules " + miscCLIWord(repo, miscNativeWindows(), miscQuotedPath) + " --add"
	if !strings.Contains(out, want) {
		t.Errorf("hint lacks %q:\n%s", want, out)
	}
	if runtime.GOOS != "windows" && !strings.Contains(out, "rules '"+repo+"' --add") {
		t.Errorf("a folder with a space is not quoted:\n%s", out)
	}
	t.Chdir(repo)
	out, err = runRoot(t, "rules", ".")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Add one with `go-anything rules --add \"...\"`.") {
		t.Errorf("hint for the current folder:\n%s", out)
	}
}

// The reference's `rules_empty_hint_omits_dot_and_quotes_spaces` (src/main.rs).
func TestRulesEmptyHintOmitsDotAndQuotesSpaces(t *testing.T) {
	if got, want := miscRulesEmptyHint(".", "./go/RULES.md"),
		"No port rules yet in ./go/RULES.md. Add one with `go-anything rules --add \"...\"`."; got != want {
		t.Errorf("dot: %q, want %q", got, want)
	}
	if got, want := miscRulesEmptyHint("tests/fixtures/mini", "tests/fixtures/mini/go/RULES.md"),
		"No port rules yet in tests/fixtures/mini/go/RULES.md. Add one with `go-anything rules tests/fixtures/mini --add \"...\"`."; got != want {
		t.Errorf("folder: %q, want %q", got, want)
	}
	quoted := "'my repo'"
	if miscNativeWindows() {
		quoted = `"my repo"`
	}
	if got, want := miscRulesEmptyHint("my repo", "my repo/go/RULES.md"),
		"No port rules yet in my repo/go/RULES.md. Add one with `go-anything rules "+quoted+" --add \"...\"`."; got != want {
		t.Errorf("space: %q, want %q", got, want)
	}
}

// The reference's `shell_quote_leaves_plain_words_and_quotes_the_rest` (src/app.rs).
func TestMiscShellQuote(t *testing.T) {
	for _, plain := range []string{"cargo", "./target/release/app", "a=b", "--flag", "user@host:1,2+3%", "caf\u00e9"} {
		if got := miscShellQuote(plain); got != plain {
			t.Errorf("%q -> %q", plain, got)
		}
	}
	for word, want := range map[string]string{
		"":                           "''",
		"my app/bin":                 "'my app/bin'",
		"it's":                       `'it'\''s'`,
		"$HOME":                      "'$HOME'",
		"*.go":                       "'*.go'",
		"a;b":                        "'a;b'",
		"a&b":                        "'a&b'",
		"~/x":                        "'~/x'",
		"$(x)":                       "'$(x)'",
		"--node-arg=--import=tsx":    "--node-arg=--import=tsx",
		"line\nbreak":                "'line\nbreak'",
		`back\slash`:                 `'back\slash'`,
		"tab\there":                  "'tab\there'",
		"a\"b":                       `'a"b'`,
		"a`b":                        "'a`b'",
		"a(b)":                       "'a(b)'",
		"a#b":                        "'a#b'",
		"a!b":                        "'a!b'",
		"a|b":                        "'a|b'",
		"a<b>":                       "'a<b>'",
		"\u0915\u093f":               "\u0915\u093f", // a letter and a vowel sign: alphabetic, so plain
		"C:\\Projects\\demo":         `'C:\Projects\demo'`,
		`\\server\share`:             `'\\server\share'`,
		"/home/me/my project/rust/x": "'/home/me/my project/rust/x'",
	} {
		if got := miscShellQuote(word); got != want {
			t.Errorf("miscShellQuote(%q) = %q, want %q", word, got, want)
		}
	}
}

// The reference's `a_path_in_a_hint_survives_being_pasted` (src/app.rs), the quoting half.
func TestMiscCLIWordQuotesForEachShell(t *testing.T) {
	word := func(w string, windows bool) string { return miscCLIWord(w, windows, miscBarePath) }
	for _, c := range []struct {
		word    string
		windows bool
		want    string
	}{
		{"go/slug-go", false, "go/slug-go"},
		{"/home/me/my project/go/slug-go", false, "'/home/me/my project/go/slug-go'"},
		{`C:\Users\me\AppData\Local\Temp\x-go`, true, `"C:\Users\me\AppData\Local\Temp\x-go"`},
		{"go/slug-go", true, "go/slug-go"},
		{`C:\Users\First Last\My Projects\go\slug-go`, true, `"C:\Users\First Last\My Projects\go\slug-go"`},
		{`C:\pay$\x`, true, `C:\pay$"\x"`},
		{`C:\100%\x`, true, `"C:\100%\x"`},
		{`C:\it's $tax\x`, true, `C:\it"'s "$"tax\x"`},
		{`C:\ notes$team`, true, `C:"\ notes"$"team"`},
		{`\ notes$team`, true, `\."\ notes"$"team"`},
		{`C:\Projects\demo`, false, `'C:\Projects\demo'`},
		{`\\server\share`, false, `'\\server\share'`},
		{`C:\my dir\`, true, `"C:\my dir\."`},
		{`C:\it's here\x`, true, `"C:\it's here\x"`},
		// Backtick and typographic quotes: bare when nothing else needs quoting.
		{"C:\\repo\\version`2", true, "C:\\repo\\version`2"},
		{`C:\repo\“Beta”`, true, `C:\repo\“Beta”`},
		{"C:\\my docs\\version`2", true, "'C:\\my docs\\version`2'"},
		{`C:\docs&notes\“Beta”`, true, `'C:\docs&notes\“Beta”'`},
		{`C:\$repo\“Beta”`, true, `'C:\$repo\“Beta”'`},
	} {
		if got := word(c.word, c.windows); got != c.want {
			t.Errorf("cliWord(%q, windows=%v) = %q, want %q", c.word, c.windows, got, c.want)
		}
	}
	for _, plain := range []string{"C:\\repo\\version`2", `C:\repo\“Beta”`} {
		if got, want := miscCLIWord(plain, true, miscQuotedPath), "'"+plain+"'"; got != want {
			t.Errorf("quoted path %q -> %q, want %q", plain, got, want)
		}
	}
	if got, want := miscCLIWord("$math.ts", true, miscArgument), `$"math.ts"`; got != want {
		t.Errorf("argument: %q, want %q", got, want)
	}
	if got, want := miscCLIWord(" math$team.ts", true, miscArgument), "' math$team.ts'"; got != want {
		t.Errorf("argument: %q, want %q", got, want)
	}
}

// The folders the reference's `a_native_shell_can_run_the_printed_rule_command` uses (Windows
// only, run by cmd.exe and PowerShell): what the hint prints for each must keep its `$` outside
// the quotes. Here the words are only checked; the shells are not run.
func TestMiscCLIWordForTheFoldersOfTheWindowsShellTest(t *testing.T) {
	for word, want := range map[string]string{
		`base\ notes$team`: `base"\ notes"$"team"`,
		` notes$team`:      `./" notes"$"team"`,
		`O'Brien $team`:    `O"'Brien "$"team"`,
	} {
		if got := miscCLIWord(word, true, miscQuotedPath); got != want {
			t.Errorf("%q -> %q, want %q", word, got, want)
		}
	}
}

// A fake health report for the doctor command.
func miscFakeDoctorHost(checks ...doctor.Check) func() doctor.Report {
	return func() doctor.Report { return doctor.Report{Checks: checks} }
}

// miscStubDoctor replaces the checks `doctor` runs and what a failing report does, and returns the
// exit codes asked for.
func miscStubDoctor(t *testing.T, host func() doctor.Report) *[]int {
	t.Helper()
	oldHost, oldExit := miscDoctorHost, miscExit
	var codes []int
	miscDoctorHost = host
	miscExit = func(code int) { codes = append(codes, code) }
	t.Cleanup(func() { miscDoctorHost, miscExit = oldHost, oldExit })
	return &codes
}

// A required check that is not ok exits 1 after the report is printed, with nothing more on the
// error stream; an optional one does not.
func TestDoctorCommandExitsOneOnlyForARequiredProblem(t *testing.T) {
	codes := miscStubDoctor(t, miscFakeDoctorHost(
		doctor.Check{Name: "go", Status: doctor.OK, Required: true, Detail: "go version go1.25.0"},
		doctor.Check{Name: "node", Status: doctor.Missing, Detail: "`node` not found or did not run", Fix: "brew install node"},
	))
	out, err := runRoot(t, "doctor")
	if err != nil || len(*codes) != 0 {
		t.Fatalf("an optional problem: err %v, exit codes %v", err, *codes)
	}
	if !strings.Contains(out, "(optional)") || !strings.Contains(out, "fix: brew install node") {
		t.Errorf("text:\n%s", out)
	}
}

func TestDoctorCommandExitCodeForARequiredProblem(t *testing.T) {
	for _, args := range [][]string{{"doctor"}, {"doctor", "--json"}} {
		codes := miscStubDoctor(t, miscFakeDoctorHost(doctor.Check{Name: "cgo", Status: doctor.Missing, Required: true,
			Detail: "CGO_ENABLED is 0", Fix: "go env -w CGO_ENABLED=1"}))
		out, err := runRoot(t, args...)
		if err != nil {
			t.Fatalf("%v: a required problem ends with the exit code, not an error line: %v", args, err)
		}
		if !reflect.DeepEqual(*codes, []int{1}) {
			t.Errorf("%v: exit codes %v, want [1]", args, *codes)
		}
		if args[len(args)-1] == "doctor" && !strings.Contains(out, "Run the fix commands above.") {
			t.Errorf("text:\n%s", out)
		}
	}
}

// The reference's `doctor_json_lists_every_check_with_a_fix_for_each_problem`: one entry per
// check, a fix for every check that is not ok and `null` for the ones that are, a status from
// the fixed set, and the exit code follows the required checks.
func TestDoctorJSONListsEveryCheckWithAFixForEachProblem(t *testing.T) {
	codes := miscStubDoctor(t, miscFakeDoctorHost(
		doctor.Check{Name: "go", Status: doctor.OK, Required: true, Detail: "go version go1.25.0"},
		doctor.Check{Name: "python3", Status: doctor.Outdated, Detail: "Python 3.7.0; go-anything needs 3.9+", Fix: "brew install python@3.13 && export PATH=x"},
		doctor.Check{Name: "node", Status: doctor.Missing, Detail: "none", Fix: "fnm install 24 && fnm default 24"},
	))
	out, err := runRoot(t, "doctor", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if len(*codes) != 0 {
		t.Errorf("exit codes %v for a report whose required checks pass", *codes)
	}
	if !strings.Contains(out, "&& export PATH=x") {
		t.Errorf("markup in a fix was escaped:\n%s", out)
	}
	var report struct {
		Checks []map[string]any `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if len(report.Checks) != 3 {
		t.Fatalf("checks: %v", report.Checks)
	}
	for _, c := range report.Checks {
		status, _ := c["status"].(string)
		if !strings.Contains(" ok missing outdated foreign ", " "+status+" ") {
			t.Errorf("status %q in %v", status, c)
		}
		if _, ok := c["name"].(string); !ok {
			t.Errorf("no name in %v", c)
		}
		if _, ok := c["detail"].(string); !ok {
			t.Errorf("no detail in %v", c)
		}
		if _, ok := c["required"].(bool); !ok {
			t.Errorf("required is not a bool in %v", c)
		}
		fix, has := c["fix"]
		if !has {
			t.Errorf("no fix key in %v (the reference prints null)", c)
		}
		if _, isString := fix.(string); isString != (status != "ok") {
			t.Errorf("fix %v for status %s in %v", fix, status, c)
		}
	}
}

// The same on this machine, with the real checks: every check has a fix unless it is ok, the
// checks go-anything needs are all there, and the exit code is 1 exactly when a required one is
// not ok.
func TestDoctorOnThisMachine(t *testing.T) {
	codes := miscStubDoctor(t, doctor.Host)
	out, err := runRoot(t, "doctor", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Checks []struct {
			Name     string  `json:"name"`
			Status   string  `json:"status"`
			Required bool    `json:"required"`
			Detail   string  `json:"detail"`
			Fix      *string `json:"fix"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	var names []string
	requiredOK := true
	for _, c := range report.Checks {
		names = append(names, c.Name)
		if !strings.Contains(" ok missing outdated foreign ", " "+c.Status+" ") || c.Detail == "" {
			t.Errorf("check %+v", c)
		}
		if (c.Fix != nil) != (c.Status != "ok") {
			t.Errorf("fix %v for %s %s", c.Fix, c.Name, c.Status)
		}
		if c.Required && c.Status != "ok" {
			requiredOK = false
		}
	}
	for _, want := range []string{"go", "gofmt", "cgo", "python3", "node"} {
		found := false
		for _, n := range names {
			found = found || n == want
		}
		if !found {
			t.Errorf("no %s check in %v", want, names)
		}
	}
	if exited := len(*codes) > 0; exited == requiredOK {
		t.Errorf("exit codes %v with required ok = %v", *codes, requiredOK)
	}
}
