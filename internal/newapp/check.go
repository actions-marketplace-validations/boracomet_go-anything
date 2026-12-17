package newapp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/state"
)

// Standing is where a case stands with the user.
type Standing string

const (
	// StandingApproved: approved, and unchanged since.
	StandingApproved Standing = "approved"
	// StandingChanged: approved, and edited since.
	StandingChanged Standing = "changed"
	// StandingDraft: never approved.
	StandingDraft Standing = "draft"
)

// CaseResult is one case's standing and whether the app passes it.
type CaseResult struct {
	Name     string   `json:"name"`
	Standing Standing `json:"standing"`
	Passed   bool     `json:"passed"`
}

// Count is passed of total.
type Count struct {
	Passed int `json:"passed"`
	Total  int `json:"total"`
}

// StallAfter is how many changes that gain nothing make a stall.
const StallAfter = 3

// Trend is the approved cases passing after each change to the app's Go files, oldest first
// (the last ten).
type Trend struct {
	Passed  []int `json:"passed"`
	Total   int   `json:"total"`
	Stalled bool  `json:"stalled"`
}

// CheckOutcome is `spec check`'s verdict.
type CheckOutcome struct {
	Schema        string        `json:"schema"`
	At            string        `json:"at"`
	App           string        `json:"app"`
	Done          bool          `json:"done"`
	Approved      Count         `json:"approved"`
	Cases         []CaseResult  `json:"cases"`
	Removed       []string      `json:"removed"`
	Failures      []app.Failure `json:"failures"`
	OpenQuestions []string      `json:"open_questions"`
	Checks        []gate.Check  `json:"checks"`
	Trend         *Trend        `json:"trend,omitempty"`
	Next          *string       `json:"next,omitempty"`
}

// OpenQuestions are the `- [ ]` lines of spec/SPEC.md.
func OpenQuestions(dir string) []string {
	text, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(Spec)))
	out := []string{}
	for _, l := range strings.Split(string(text), "\n") {
		// Markdown writes an unchecked task item with `-`, `*` or `+` (upstream #1764).
		trimmed := strings.TrimLeft(l, " \t")
		for _, bullet := range []string{"- [ ]", "* [ ]", "+ [ ]"} {
			if q, ok := strings.CutPrefix(trimmed, bullet); ok {
				if q = strings.TrimSpace(q); q != "" {
					out = append(out, q)
				}
				break
			}
		}
	}
	return out
}

// goFiles are the app's Go sources and go.mod, the version a trend step is of.
func sourceVersion(dir string) string {
	files := []string{filepath.Join(dir, "go.mod")}
	var all []string
	filesIn(dir, &all)
	for _, f := range all {
		rel, _ := filepath.Rel(dir, f)
		if strings.HasSuffix(f, ".go") && !strings.HasPrefix(rel, WorkDir) && !strings.HasPrefix(filepath.ToSlash(rel), "spec/") {
			files = append(files, f)
		}
	}
	h := sha256.New()
	for _, f := range files {
		rel, _ := filepath.Rel(dir, f)
		h.Write([]byte(filepath.ToSlash(rel)))
		h.Write([]byte{0})
		data, _ := os.ReadFile(f)
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

func track(path, version string, passed, total int) *Trend {
	type run struct {
		Port   string `json:"port"`
		Passed int    `json:"passed"`
		Total  int    `json:"total"`
	}
	var runs []run
	data, _ := os.ReadFile(path)
	for _, l := range strings.Split(string(data), "\n") {
		var r run
		if json.Unmarshal([]byte(l), &r) == nil && r.Total == total && r.Port != "" {
			runs = append(runs, r)
		}
	}
	entry := run{version, passed, total}
	if n := len(runs); n > 0 && runs[n-1].Port == version {
		runs[n-1] = entry
	} else {
		runs = append(runs, entry)
	}
	if len(runs) > 10 {
		runs = runs[len(runs)-10:]
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	var b strings.Builder
	t := &Trend{Passed: []int{}, Total: total}
	for _, r := range runs {
		line, _ := json.Marshal(r)
		b.Write(line)
		b.WriteByte('\n')
		t.Passed = append(t.Passed, r.Passed)
	}
	os.WriteFile(path, []byte(b.String()), 0o644)
	n := len(t.Passed)
	if n > StallAfter && t.Passed[n-1] < total {
		best := 0
		for _, p := range t.Passed[:n-StallAfter] {
			best = max(best, p)
		}
		t.Stalled = true
		for _, p := range t.Passed[n-StallAfter:] {
			if p > best {
				t.Stalled = false
			}
		}
	}
	return t
}

var placeholder = regexp.MustCompile(`\bpanic\(\s*"(?i:todo|not implemented|unimplemented)`)

// placeholdersCheck is rust-anything's todo!/unimplemented! scan, for Go's spelling of them:
// `panic("TODO")`, `panic("not implemented")`, `panic("unimplemented")`.
func placeholdersCheck(dir string) gate.Check {
	var files, found []string
	filesIn(dir, &files)
	for _, f := range files {
		rel, _ := filepath.Rel(dir, f)
		if !strings.HasSuffix(f, ".go") || strings.HasPrefix(rel, WorkDir) {
			continue
		}
		data, _ := os.ReadFile(f)
		for i, line := range strings.Split(string(data), "\n") {
			code, _, _ := strings.Cut(line, "//")
			if placeholder.MatchString(code) {
				found = append(found, fmt.Sprintf("%s:%d", filepath.ToSlash(rel), i+1))
			}
		}
	}
	if len(found) == 0 {
		return gate.Check{Name: "placeholders", Status: gate.Pass, Detail: `no panic("TODO") or panic("not implemented")`}
	}
	return gate.Check{Name: "placeholders", Status: gate.Fail, Detail: `panic("TODO") or panic("not implemented") at ` + strings.Join(found, ", ")}
}

func tail(text string, n int) string {
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

func firstLine(text string) string {
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			return l
		}
	}
	return ""
}

func run(dir string, args ...string) (string, error) {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// goChecks are the toolchain's checks of the app, as gate makes them of a port: gofmt, go vet
// and go test.
func goChecks(dir string) []gate.Check {
	var checks []gate.Check
	if out, err := run(dir, "gofmt", "-l", "."); err != nil {
		checks = append(checks, gate.Check{Name: "gofmt", Status: gate.Fail, Detail: tail(out+err.Error(), 15)})
	} else if strings.TrimSpace(out) != "" {
		checks = append(checks, gate.Check{Name: "gofmt", Status: gate.Fail, Detail: "not formatted:\n" + tail(out, 15), Fix: "gofmt -w " + dir})
	} else {
		checks = append(checks, gate.Check{Name: "gofmt", Status: gate.Pass, Detail: "formatted"})
	}
	if out, err := run(dir, "go", "vet", "./..."); err != nil {
		checks = append(checks, gate.Check{Name: "go vet", Status: gate.Fail, Detail: tail(out+err.Error(), 15), Fix: "go vet ./... in " + dir + ", then fix each finding"})
	} else {
		checks = append(checks, gate.Check{Name: "go vet", Status: gate.Pass, Detail: "no findings"})
	}
	if out, err := run(dir, "go", "test", "./..."); err != nil {
		checks = append(checks, gate.Check{Name: "go test", Status: gate.Fail, Detail: tail(out+err.Error(), 15), Fix: "go test ./... in " + dir})
	} else {
		checks = append(checks, gate.Check{Name: "go test", Status: gate.Pass, Detail: "passed"})
	}
	return checks
}

// Check builds the app, runs its cases (all, or the one named) against the binary, runs the
// toolchain's checks and a placeholder scan, and says whether the app is done: every case
// approved and passing, none changed or removed since its approval, no open question.
func Check(dir, caseName string) (*CheckOutcome, error) {
	shown := dir
	dir, err := ensureNewApp(dir)
	if err != nil {
		return nil, err
	}
	// A SPEC.md that cannot be read, invalid UTF-8 included, is named, not read as "no questions"
	// (upstream #1875).
	specPath := filepath.Join(dir, filepath.FromSlash(Spec))
	if data, err := os.ReadFile(specPath); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("cannot read %s: %w", specPath, err)
	} else if err == nil && !utf8.Valid(data) {
		return nil, fmt.Errorf("cannot read %s: it is not valid UTF-8", specPath)
	}
	casesDir := filepath.Join(dir, filepath.FromSlash(Cases))
	previews, err := app.CasePreviews(casesDir)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, p := range previews {
		names = append(names, p.Name)
	}
	if caseName != "" {
		if names, err = pick(names, []string{caseName}); err != nil {
			return nil, err
		}
	}
	config, err := app.LoadConfig(dir)
	if err != nil {
		return nil, err
	}
	appName := "app"
	if config != nil {
		appName = config.Name
	}
	var checks []gate.Check
	failures := []app.Failure{}
	exe := filepath.Join(dir, WorkDir, "bin", appName)
	built := true
	if out, err := run(dir, "go", "build", "-o", exe, "."); err != nil {
		built = false
		checks = append(checks, gate.Check{Name: "build", Status: gate.Fail, Detail: tail(out+err.Error(), 15)})
	} else if len(names) > 0 {
		replay, err := app.ReplayUnwritten(app.ReplayOptions{Repo: dir, Command: []string{exe}, Case: caseName})
		if err != nil {
			return nil, err
		}
		failures = replay.Failures
	}
	failing := map[string]bool{}
	for _, f := range failures {
		failing[f.Case] = true
	}
	a, err := loadApprovals(dir)
	if err != nil {
		return nil, err
	}
	out := &CheckOutcome{Schema: state.Schema("spec-check"), At: state.Now(), App: appName, Cases: []CaseResult{}, Removed: []string{}, Failures: failures}
	for _, name := range names {
		st := StandingDraft
		if prev, ok := a.Cases[name]; ok {
			st = StandingChanged
			if prev.Hash == caseHash(casesDir, name) {
				st = StandingApproved
			}
		}
		out.Cases = append(out.Cases, CaseResult{Name: name, Standing: st, Passed: built && !failing[name]})
	}
	if caseName == "" {
		for _, k := range sortedKeys(a.Cases) {
			if !contains(names, k) {
				out.Removed = append(out.Removed, k)
			}
		}
	}
	for _, c := range out.Cases {
		if c.Standing != StandingDraft {
			out.Approved.Total++
			// An approved case edited since its approval that still passes counts as passing, or
			// the line would name a failure no `failing` line shows (upstream #1671).
			if c.Passed {
				out.Approved.Passed++
			}
		}
	}
	checks = append(checks, goChecks(dir)...)
	checks = append(checks, placeholdersCheck(dir))
	out.Checks = checks
	if built && caseName == "" && out.Approved.Total > 0 {
		out.Trend = track(filepath.Join(dir, filepath.FromSlash(history)), sourceVersion(dir), out.Approved.Passed, out.Approved.Total)
	}
	out.OpenQuestions = OpenQuestions(dir)
	namesOf := func(s Standing) []string {
		var list []string
		for _, c := range out.Cases {
			if c.Standing == s {
				list = append(list, c.Name)
			}
		}
		return list
	}
	changed, drafts := namesOf(StandingChanged), namesOf(StandingDraft)
	var failedApproved []app.Failure
	for _, f := range failures {
		for _, c := range out.Cases {
			if c.Name == f.Case && c.Standing == StandingApproved {
				failedApproved = append(failedApproved, f)
			}
		}
	}
	approveCmd := core.Name + " spec approve " + app.ShellQuote(shown)
	var next string
	switch {
	case !built:
		next = "fix the build (see `build`)"
	case len(out.Removed) > 0 && out.Approved.Total == 0:
		next = fmt.Sprintf("%s: put %s back, or write new cases and ask the user to approve them (`%s`)", removedWas(out.Removed), pronoun(len(out.Removed), "it", "them"), approveCmd)
	case len(out.Removed) > 0 && len(out.Removed) == 1:
		next = fmt.Sprintf("the approved case `%s` was removed. Put it back, or ask the user to approve the spec without it (`%s`)", out.Removed[0], approveCmd)
	case len(out.Removed) > 0:
		next = fmt.Sprintf("approved cases were removed: %s. Put them back, or ask the user to approve the spec without them (`%s`)", strings.Join(out.Removed, ", "), approveCmd)
	case len(changed) == 1:
		next = fmt.Sprintf("the approved case `%s` changed since the user approved it. Undo the edit, or show the user the change and ask them to approve it (`%s --case %s`)", changed[0], approveCmd, changed[0])
	case len(changed) > 0:
		next = fmt.Sprintf("approved cases changed since the user approved them: %s. Undo the edit, or show the user the change and ask them to approve it (`%s --case %s`)", strings.Join(changed, ", "), approveCmd, changed[0])
	case len(names) == 0:
		next = Cases + " has no cases: write the user's examples there as cases, then ask them to approve them"
	case out.Approved.Total == 0:
		next = fmt.Sprintf("no case is approved yet: show the user the cases in %s and ask them to run `%s`", Cases, approveCmd)
	case len(failedApproved) > 0:
		if out.Trend != nil && out.Trend.Stalled {
			next = fmt.Sprintf("stalled: the last %d changes to the app's Go files passed no more approved cases. Stop and show the user what still fails; they may know the rule you are missing", StallAfter)
		} else {
			f := failedApproved[0]
			why := ""
			if len(f.Problems) > 0 {
				why = fmt.Sprintf(" (%s: %s)", f.Problems[0].Field, firstLine(f.Problems[0].Detail))
			}
			verb := "fail"
			if len(failedApproved) == 1 {
				verb = "fails"
			}
			next = fmt.Sprintf("make `%s` pass%s; %d of %d approved cases %s", f.Case, why, len(failedApproved), out.Approved.Total, verb)
		}
	case len(out.OpenQuestions) > 0:
		next = fmt.Sprintf("ask the user: %s Then write the answer in %s as `- [x] the question: the answer`", out.OpenQuestions[0], Spec)
	default:
		for _, c := range checks {
			if !c.Passed() {
				next = c.Fix
				if next == "" {
					next = c.Name + ": " + firstLine(c.Detail)
				}
				break
			}
		}
		if next == "" && len(drafts) > 0 {
			if len(drafts) == 1 {
				next = fmt.Sprintf("`%s` is not approved: show the user and ask them to run `%s`, or delete it if they reject it", drafts[0], approveCmd)
			} else {
				next = fmt.Sprintf("%s not approved: show the user and ask them to run `%s`, or delete the ones they reject", strings.Join(drafts, ", "), approveCmd)
			}
		}
		if next == "" && caseName != "" {
			next = fmt.Sprintf("run `%s spec check %s` without --case for the verdict", core.Name, app.ShellQuote(shown))
		}
	}
	if next != "" {
		out.Next = &next
	}
	out.Done = out.Next == nil
	return out, nil
}

// removedWas says which approved cases were removed, in the singular for one.
func removedWas(removed []string) string {
	if len(removed) == 1 {
		return "the approved case `" + removed[0] + "` was removed"
	}
	return "approved cases were removed: " + strings.Join(removed, ", ")
}

func pronoun(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Text is `spec check`'s report.
func Text(o *CheckOutcome) string {
	var b strings.Builder
	verdict := "not done"
	if o.Done {
		verdict = "done"
	}
	fmt.Fprintf(&b, "%s: %s\n", o.App, verdict)
	if o.Approved.Total == 0 && len(o.Removed) > 0 {
		fmt.Fprintf(&b, "  approved cases: none yet\n")
	} else {
		fmt.Fprintf(&b, "  approved cases: %d of %d pass\n", o.Approved.Passed, o.Approved.Total)
	}
	for _, s := range []struct {
		st    Standing
		label string
	}{{StandingChanged, "changed since approval"}, {StandingDraft, "not approved"}} {
		var list []string
		for _, c := range o.Cases {
			if c.Standing == s.st {
				res := "fails"
				if c.Passed {
					res = "passes"
				}
				list = append(list, c.Name+" ("+res+")")
			}
		}
		if len(list) > 0 {
			fmt.Fprintf(&b, "  %s: %s\n", s.label, strings.Join(list, ", "))
		}
	}
	if len(o.Removed) > 0 {
		fmt.Fprintf(&b, "  removed since approval: %s\n", strings.Join(o.Removed, ", "))
	}
	for _, f := range o.Failures {
		var why []string
		for _, p := range f.Problems {
			why = append(why, p.Field+": "+firstLine(p.Detail))
		}
		fmt.Fprintf(&b, "  failing %s: %s\n", f.Case, strings.Join(why, "; "))
	}
	if len(o.OpenQuestions) > 0 {
		fmt.Fprintf(&b, "  open questions (%s): %d\n", Spec, len(o.OpenQuestions))
		for _, q := range o.OpenQuestions {
			fmt.Fprintf(&b, "    - %s\n", q)
		}
	}
	for _, c := range o.Checks {
		mark := "ok"
		if !c.Passed() {
			mark = "FAIL"
		}
		fmt.Fprintf(&b, "  %s %s: %s\n", mark, c.Name, firstLine(c.Detail))
		if !c.Passed() {
			lines := strings.Split(c.Detail, "\n")
			for i, l := range lines[1:] {
				if i == 14 {
					break
				}
				fmt.Fprintf(&b, "      %s\n", l)
			}
		}
	}
	if o.Next != nil {
		fmt.Fprintf(&b, "Next: %s\n", *o.Next)
	}
	return b.String()
}
