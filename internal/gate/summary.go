package gate

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/core"
)

// Summary is the file of `gate --summary-file`: the result as Markdown, for the page a CI run
// shows (GitHub's $GITHUB_STEP_SUMMARY). The page holds counts and check names only. A detail can
// quote an input or a result, and that page has more readers than the log.
type Summary struct {
	file *os.File
}

// OpenSummary opens path to append to it. It is called before the gate runs, so a file that
// cannot be written is an error at once and not after minutes. A file inside the module is
// refused: the gate would change what it checks.
func OpenSummary(path, moduleDir string) (*Summary, error) {
	place, err := filepath.EvalSymlinks(path)
	if err != nil {
		// The file is new: its folder says where it goes.
		if place, err = filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
			place = filepath.Join(place, filepath.Base(path))
		}
	}
	module, moduleErr := filepath.EvalSymlinks(moduleDir)
	if err == nil && moduleErr == nil {
		place, err = filepath.Abs(place)
		module, moduleErr = filepath.Abs(module)
	}
	if err == nil && moduleErr == nil {
		if rel, err := filepath.Rel(module, place); err == nil && filepath.IsLocal(rel) {
			return nil, fmt.Errorf("%s is inside the module this gate checks: give --summary-file a file outside %s", path, moduleDir)
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("--summary-file: %w", err)
	}
	return &Summary{file: f}, nil
}

// Write appends the result and closes the file. o is nil when the gate could not run.
func (s *Summary) Write(moduleDir string, o *Outcome) error {
	page := heading(moduleDir) + "**Not known. The gate could not run.**\n\nThe log of this run says why.\n\n"
	if o != nil {
		page = Markdown(moduleDir, o)
	}
	_, err := s.file.WriteString(page)
	if closeErr := s.file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("--summary-file: %w", err)
	}
	return nil
}

// Markdown is the result as a section of a page.
func Markdown(moduleDir string, o *Outcome) string {
	var b strings.Builder
	b.WriteString(heading(moduleDir))
	fmt.Fprintf(&b, "**Gate %s.**\n\n", plain(o.Result))
	b.WriteString("| What | Count |\n|---|---|\n")
	if n := o.Behavior; n != nil {
		fmt.Fprintf(&b, "| Recorded cases that match | %d of %d |\n", n.Matched, n.Total)
	} else {
		b.WriteString("| Recorded cases that match | not compared |\n")
	}
	if n := o.Comparison.KnownDiffs; n > 0 {
		fmt.Fprintf(&b, "| Accepted differences listed | %d |\n", n)
	}
	if kf := o.KnownFailures; kf != nil {
		fmt.Fprintf(&b, "| Known failures that still fail | %d |\n", kf.KnownFailing)
	}
	if n := o.Comparison.Dropped; n > 0 {
		fmt.Fprintf(&b, "| Inputs left out of the recording | %d |\n", n)
	}
	named := map[Status][]string{}
	for _, c := range o.Checks {
		named[c.Status] = append(named[c.Status], codeSpan(c.Name))
	}
	fmt.Fprintf(&b, "| Checks that passed | %d |\n| Checks with a warning | %d |\n| Checks that failed | %d |\n",
		len(named[Pass]), len(named[Warn]), len(named[Fail]))
	if failed := named[Fail]; len(failed) > 0 {
		fmt.Fprintf(&b, "\nFailed checks: %s\n", strings.Join(failed, ", "))
	}
	if warned := named[Warn]; len(warned) > 0 {
		fmt.Fprintf(&b, "\nWarnings: %s\n", strings.Join(warned, ", "))
	}
	if !o.Comparison.IsExact() {
		b.WriteString("\nThe comparison was loosened; the log of this run says how.\n")
	}
	b.WriteString("\nInputs and results are left out of this page on purpose.\n\n")
	return b.String()
}

func heading(moduleDir string) string {
	name := "port"
	if m, err := core.ReadManifest(moduleDir); err == nil && m.ModuleName != "" {
		name = m.ModuleName
	} else if abs, err := filepath.Abs(moduleDir); err == nil {
		name = filepath.Base(abs)
	}
	return "### Go port " + codeSpan(name) + "\n\n"
}

func summaryLine(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, text)
}

// codeSpan shows a name as code. A name that comes from the port can hold backticks, so the
// fence is longer than any run of them.
func codeSpan(name string) string {
	name = summaryLine(name)
	longest, run := 0, 0
	for _, r := range name {
		if r == '`' {
			run++
		} else {
			run = 0
		}
		longest = max(longest, run)
	}
	fence := strings.Repeat("`", longest+1)
	if longest > 0 || strings.TrimSpace(name) != name || name == "" {
		name = " " + name + " "
	}
	return fence + name + fence
}

// plain escapes everything Markdown or GitHub reads in a text: markup, HTML, mentions of issues
// and bare links.
func plain(text string) string {
	var b strings.Builder
	for _, r := range summaryLine(text) {
		if strings.ContainsRune("\\`*_[]<>|#&~!$@", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return strings.NewReplacer("://", `\://`, "www.", `www\.`).Replace(b.String())
}
