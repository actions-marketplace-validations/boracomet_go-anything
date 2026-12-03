package standing

// The decision journal: `go/DECISIONS.md`, where every `waive` and every `attest` leaves a section
// in the project's format (`## ADR-007: title`, `Status`, `Context`, `Decision`, `Consequences`).
// The number is the largest `## ADR-NNN` of the file plus one, never renumbering; a decision
// written by hand counts like any other (rust-anything's `standing/adr.rs`).
//
// A title is a `## ADR-NNN` line outside a code block (``` or ~~~): what an example cites in a
// block is not a decision. The section of an ADR runs from its title to the next `## ` title, also
// outside a code block; it is what the check of a decision reads (it must name what it decides).

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
)

// ADRFile is the decision journal, from the repository root.
const ADRFile = core.GoDir + "/DECISIONS.md"

// adrTitle is a decision title: `## ADR-012: ...` or `## ADR-012`, at the start of a line.
var adrTitle = regexp.MustCompile(`^## (ADR-(\d+))(?:[:\s]|$)`)

// readADR is the journal text under the repository's file guard: missing gives ok false; a link
// that leaves the repository, a folder or an unreadable file is an error.
func readADR(root string) (text string, ok bool, err error) {
	opened := evidence.Open(root, ADRFile)
	switch {
	case opened.IsRefused():
		return "", false, fmt.Errorf("%s is not opened: %s", ADRFile, opened.Refused)
	case !opened.IsText():
		return "", false, nil
	}
	return opened.Text, true, nil
}

// section is a titled section of the journal.
type section struct {
	number uint64
	// line is the line of the title, counting from 1.
	line int
	// text is the title and everything after it up to the next `## ` title.
	text string
}

// Journal is the titled sections of a text, in order. A line in a code block is neither a title
// nor the end of a section.
type Journal struct {
	sections []section
	// unclosed: the text ends inside a code block that nothing closes.
	unclosed bool
}

// fence reads a code block fence line: its character, its length and what follows. At most three
// spaces in front, otherwise it is an indented block and not a fence.
func fence(line string) (ch byte, n int, rest string, ok bool) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || trimmed == "" || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0, "", false
	}
	ch = trimmed[0]
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	return ch, n, trimmed[n:], true
}

// textLines splits like Rust's `str::lines`: on `\n`, a `\r` before it removed, and no empty
// last line after a final newline.
func textLines(text string) []string {
	if text == "" {
		return nil
	}
	parts := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i, p := range parts {
		parts[i] = strings.TrimSuffix(p, "\r")
	}
	return parts
}

// ParseJournal reads the sections of a journal text.
func ParseJournal(text string) *Journal {
	j := &Journal{}
	var openCh byte
	openLen := 0
	current := false
	add := func(line string) {
		if current && len(j.sections) > 0 {
			j.sections[len(j.sections)-1].text += line + "\n"
		}
	}
	for i, line := range textLines(text) {
		if openCh != 0 {
			// Only a fence of the same character, at least as long and with nothing after it,
			// closes the block.
			if ch, n, rest, ok := fence(line); ok && ch == openCh && n >= openLen && strings.TrimSpace(rest) == "" {
				openCh = 0
			}
			add(line)
			continue
		}
		if ch, n, rest, ok := fence(line); ok && !(ch == '`' && strings.Contains(rest, "`")) {
			openCh, openLen = ch, n
			add(line)
			continue
		}
		// A level 1 title also closes the current section.
		if line == "#" || strings.HasPrefix(line, "# ") {
			current = false
			continue
		}
		if line == "##" || strings.HasPrefix(line, "## ") {
			current = false
			if m := adrTitle.FindStringSubmatch(line); m != nil {
				num, err := strconv.ParseUint(m[2], 10, 64)
				if err != nil {
					num = math.MaxUint64
				}
				j.sections = append(j.sections, section{number: num, line: i + 1, text: line + "\n"})
				current = true
			}
			continue
		}
		add(line)
	}
	j.unclosed = openCh != 0
	return j
}

// LinesOf are the lines of the titles of id: none if the ADR is not titled, two or more if it is
// titled twice. Numbers are compared by value: `ADR-007` and `ADR-0007` are the same ADR.
func (j *Journal) LinesOf(id string) []int {
	n, ok := numberOf(id)
	if !ok {
		return nil
	}
	var out []int
	for _, s := range j.sections {
		if s.number == n {
			out = append(out, s.line)
		}
	}
	return out
}

// Section is the section of id, when a single title carries it (numbers compared by value).
func (j *Journal) Section(id string) (string, bool) {
	n, ok := numberOf(id)
	if !ok {
		return "", false
	}
	found := -1
	for i, s := range j.sections {
		if s.number == n {
			if found >= 0 {
				return "", false
			}
			found = i
		}
	}
	if found < 0 {
		return "", false
	}
	return j.sections[found].text, true
}

// numberOf is the number of an `ADR-NNN` id (as many digits as wanted). A number too large to fit
// gives the same fallback as in ParseJournal.
func numberOf(id string) (uint64, bool) {
	digits, ok := strings.CutPrefix(id, "ADR-")
	if !ok || digits == "" {
		return 0, false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		n = math.MaxUint64
	}
	return n, true
}

// verifyADR checks, before writing, that the composed journal read back with the reader shows the
// new ADR once and shows it naming every thing its decision cites (the rule the reading of
// decisions applies). Otherwise the write would produce an ADR that its own reading does not see:
// an error, and nothing is written. existing is nil when there is no journal yet.
func verifyADR(existing *string, composed, id string, decided []string) error {
	before := ParseJournal(deref(existing))
	if before.unclosed {
		return fmt.Errorf("%s ends inside a code block that is not closed: close the block (a line with ``` or ~~~), then run the command again; nothing was written", ADRFile)
	}
	j := ParseJournal(composed)
	if j.unclosed || len(j.sections) != len(before.sections)+1 {
		return fmt.Errorf("%s would change more of %s than its own section once written (a name it cites holds a line break, a title or a code fence), so it would not be read back as written: nothing was written", id, ADRFile)
	}
	sec, ok := j.Section(id)
	if !ok {
		return fmt.Errorf("%s would be titled %d times in %s once written, so it would not be read back: fix the journal, then run the command again; nothing was written", id, len(j.LinesOf(id)), ADRFile)
	}
	for _, what := range decided {
		if !names(sec, what) {
			return fmt.Errorf("%s would not name `%s` in %s once written, so the decision would not hold: fix the journal, then run the command again; nothing was written", id, what, ADRFile)
		}
	}
	return nil
}

// journalOf is the journal of the repository root (missing gives an empty journal), under the
// file guard.
func journalOf(root string) (*Journal, error) {
	text, _, err := readADR(root)
	if err != nil {
		return nil, err
	}
	return ParseJournal(text), nil
}

// names: a section names thing when it writes it between backticks. That is what `waive` and
// `attest` write, and the form that is not confused with a longer id.
func names(section, thing string) bool {
	return strings.Contains(section, "`"+thing+"`")
}

// nextID is the largest title number plus one, on at least three digits. A number titled twice
// changes nothing: the new one is always beyond the largest.
func nextID(text *string) string {
	var largest uint64
	for _, s := range ParseJournal(deref(text)).sections {
		largest = max(largest, s.number)
	}
	if largest < math.MaxUint64 {
		largest++
	}
	return fmt.Sprintf("ADR-%03d", largest)
}

// record is what a section says; each field is one or more lines.
type record struct {
	title, context, decision, consequences string
}

// withSection is the journal once the section is added. A missing journal starts with a title;
// the section always follows a blank line, whatever the end of the existing text.
func withSection(existing *string, id, date string, rec record) string {
	out := "# Decisions"
	if existing != nil {
		out = strings.TrimRight(*existing, "\n")
	}
	return out + fmt.Sprintf("\n\n## %s: %s\nStatus: accepted (%s)\nContext: %s\nDecision: %s\nConsequences: %s\n",
		id, rec.title, date, rec.context, rec.decision, rec.consequences)
}

// today is today's date, in UTC, in the format `YYYY-MM-DD`.
func today() string { return dateOf(time.Now().Unix()) }

// dateOf is the UTC date secs seconds after the Unix epoch.
func dateOf(secs int64) string { return time.Unix(secs, 0).UTC().Format("2006-01-02") }

// isDate: a date written `YYYY-MM-DD` that exists in the calendar (leap years included).
func isDate(text string) bool {
	parts := strings.Split(text, "-")
	if len(parts) != 3 || len(parts[0]) != 4 || len(parts[1]) != 2 || len(parts[2]) != 2 {
		return false
	}
	y, err1 := strconv.ParseInt(parts[0], 10, 64)
	m, err2 := strconv.ParseUint(parts[1], 10, 32)
	d, err3 := strconv.ParseUint(parts[2], 10, 32)
	if err1 != nil || err2 != nil || err3 != nil {
		return false
	}
	leap := (y%4 == 0 && y%100 != 0) || y%400 == 0
	var days uint64
	switch m {
	case 1, 3, 5, 7, 8, 10, 12:
		days = 31
	case 4, 6, 9, 11:
		days = 30
	case 2:
		days = 28
		if leap {
			days = 29
		}
	default:
		return false
	}
	return d >= 1 && d <= days
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
