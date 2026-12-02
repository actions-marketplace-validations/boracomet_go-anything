package gate

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/core"
)

// The human decisions, from the repository root: rust-anything's `rust/DECISIONS.md` and
// `rust/obligations-decisions.toml` with `go/` in place of `rust/`.
const (
	// ADRFile is the decision journal: a section per decision, titled `## ADR-004: ...`.
	ADRFile = core.GoDir + "/DECISIONS.md"
	// DecisionsFile holds the decisions that cite an ADR.
	DecisionsFile = core.GoDir + "/obligations-decisions.toml"
)

// SizeDecision allows one unit a larger port than MaxGrowth: a person wrote an ADR that names the
// unit and an entry that cites it. No command writes it, and the porting agent must not: it is
// the user's decision.
//
//	[[size]]
//	adr = "ADR-004"
//	date = "2026-12-02"
//	reason = "re-implements html.parser and the bs4 tree builder, which no library reproduces"
//	unit = "src/scrape.py"   # as the module's go-anything.json names it
//	max = 6                  # times the original's lines, plus 50; more than 3
type SizeDecision struct {
	ADR, Date, Reason, Unit string
	Max                     float64
}

// decisions are the entries of the decisions file that gate reads. The `[[waive]]` and
// `[[attest]]` tables belong to `obligations` (a later milestone): they are checked for what every
// entry has (an ADR that exists, a date, a reason) and otherwise left alone.
type decisions struct{ sizes []SizeDecision }

// size is the decision for a unit: the last entry for it counts.
func (d decisions) size(unit string) *SizeDecision {
	for i := len(d.sizes) - 1; i >= 0; i-- {
		if d.sizes[i].Unit == unit {
			return &d.sizes[i]
		}
	}
	return nil
}

// SizeAllowance reads the size decision for a unit of the repository at root: nil when the unit
// has none, or when there is no decisions file; an error, listing every fault, when the file
// cannot be opened or is wrong. Nothing is applied from a file with a fault.
func SizeAllowance(root, unit string) (*SizeDecision, error) {
	d, err := readDecisions(root)
	if err != nil {
		return nil, err
	}
	return d.size(unit), nil
}

// readGuarded reads a file of the repository: absent is (nil, nil); a link that leaves the
// repository, a folder or a file that is not an ordinary one is an error.
func readGuarded(root, rel string) ([]byte, error) {
	path := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s is not opened: %w", rel, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, fmt.Errorf("%s is not opened: %w", rel, err)
		}
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			return nil, fmt.Errorf("%s is not opened: %w", rel, err)
		}
		if !within(realRoot, real) {
			return nil, fmt.Errorf("%s is not opened: it is a link that leaves the repository", rel)
		}
		if info, err = os.Stat(real); err != nil {
			return nil, fmt.Errorf("%s is not opened: %w", rel, err)
		}
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not opened: it is not an ordinary file", rel)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s is not opened: %w", rel, err)
	}
	return data, nil
}

func readDecisions(root string) (decisions, error) {
	data, err := readGuarded(root, DecisionsFile)
	if err != nil {
		return decisions{}, err
	}
	if data == nil {
		return decisions{}, nil
	}
	adrText, err := readGuarded(root, ADRFile)
	if err != nil {
		return decisions{}, err
	}
	return parseDecisions(string(data), parseJournal(string(adrText)))
}

// reasonFault says what is wrong with a reason: one sentence, on one line.
func reasonFault(reason string) string {
	switch {
	case strings.TrimSpace(reason) == "":
		return "the reason is empty: say why"
	case strings.ContainsAny(reason, "\n\r"):
		return "the reason must be on one line"
	}
	for _, r := range reason {
		if r != '\t' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)) {
			return "the reason must be printable text: it holds a control character"
		}
	}
	return ""
}

var sizeKeys = []string{"adr", "date", "reason", "unit", "max"}

func parseDecisions(text string, j journal) (decisions, error) {
	var doc map[string]any
	if err := toml.Unmarshal([]byte(text), &doc); err != nil {
		return decisions{}, fmt.Errorf("invalid %s: %v", DecisionsFile, err)
	}
	var faults []string
	for _, key := range sortedAnyKeys(doc) {
		if key != "waive" && key != "attest" && key != "size" {
			faults = append(faults, fmt.Sprintf("unknown key `%s` (the tables are `[[waive]]`, `[[attest]]` and `[[size]]`)", key))
		}
	}
	var d decisions
	for _, kind := range []struct{ key, what string }{{"waive", "waiver"}, {"attest", "attestation"}, {"size", "size allowance"}} {
		item, ok := doc[kind.key]
		if !ok {
			continue
		}
		tables, ok := item.([]any)
		if !ok {
			faults = append(faults, fmt.Sprintf("`%s` must be written as `[[%s]]` tables", kind.key, kind.key))
			continue
		}
		for i, t := range tables {
			table, ok := t.(map[string]any)
			if !ok {
				faults = append(faults, fmt.Sprintf("`%s` must be written as `[[%s]]` tables", kind.key, kind.key))
				continue
			}
			fault := func(why string) {
				faults = append(faults, fmt.Sprintf("[[%s]] #%d: %s", kind.key, i+1, why))
			}
			head := readHead(table, j, kind.what, fault)
			if kind.key != "size" {
				continue
			}
			if s, ok := readSize(table, head, fault); ok {
				if section, found := j.section(s.ADR); found && !strings.Contains(section, "`"+s.Unit+"`") {
					fault(fmt.Sprintf("%s does not mention `%s`: the section must name what the decision decides", s.ADR, s.Unit))
				}
				d.sizes = append(d.sizes, s)
			}
		}
	}
	if len(faults) == 0 {
		return d, nil
	}
	return decisions{}, fmt.Errorf("invalid %s:%s", DecisionsFile, "\n  - "+strings.Join(faults, "\n  - "))
}

type head struct{ adr, date, reason string }

func textOf(table map[string]any, key string) string {
	s, _ := table[key].(string)
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

// readHead reads what every entry has in common: the ADR, the date and the reason. ok is false
// when any is wrong, after naming each fault.
func readHead(table map[string]any, j journal, what string, fault func(string)) *head {
	ok := true
	h := head{}
	if adr := textOf(table, "adr"); adr == "" {
		fault("`adr` is missing or empty: name the decision record")
		ok = false
	} else {
		h.adr = adr
		switch lines := j.linesOf(adr); {
		case len(lines) == 0:
			fault(fmt.Sprintf("%s is not in %s: a %s only holds with its decision record", adr, ADRFile, what))
			ok = false
		case len(lines) > 1:
			at := make([]string, len(lines))
			for i, l := range lines {
				at[i] = strconv.Itoa(l)
			}
			fault(fmt.Sprintf("%s is titled %d times in %s (lines %s): a %s needs one record, not an ambiguous one", adr, len(lines), ADRFile, strings.Join(at, ", "), what))
			ok = false
		}
	}
	switch date := textOf(table, "date"); {
	case date == "":
		fault("`date` is missing or empty")
		ok = false
	case !isDate(date):
		fault(fmt.Sprintf("`date` `%s` is not a date written YYYY-MM-DD", date))
		ok = false
	default:
		h.date = date
	}
	if reason, isString := table["reason"].(string); !isString {
		fault("`reason` is missing: say why")
		ok = false
	} else if why := reasonFault(reason); why != "" {
		fault("`reason`: " + why)
		ok = false
	} else {
		h.reason = reason
	}
	if !ok {
		return nil
	}
	return &h
}

func readSize(table map[string]any, h *head, fault func(string)) (SizeDecision, bool) {
	for _, key := range sortedAnyKeys(table) {
		known := false
		for _, k := range sizeKeys {
			known = known || k == key
		}
		if !known {
			fault(fmt.Sprintf("unknown key `%s`", key))
		}
	}
	unit := textOf(table, "unit")
	if unit == "" {
		fault("`unit` is missing or empty: name the unit as its `" + core.ManifestFile + "` does")
	}
	var max float64
	switch v := table["max"].(type) {
	case float64:
		max = v
	case int64:
		max = float64(v)
	}
	if math.IsNaN(max) || math.IsInf(max, 0) || max <= MaxGrowth {
		fault(fmt.Sprintf("`max` must be a number greater than %g, the times the original's lines a port may take without a decision", MaxGrowth))
		max = 0
	}
	if h == nil || unit == "" || max == 0 {
		return SizeDecision{}, false
	}
	return SizeDecision{ADR: h.adr, Date: h.date, Reason: h.reason, Unit: unit, Max: max}, true
}

// isDate: a date written YYYY-MM-DD that exists in the calendar.
func isDate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	for i, c := range s {
		if i != 4 && i != 7 && (c < '0' || c > '9') {
			return false
		}
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// --- the journal -------------------------------------------------------------------------------

var adrTitle = regexp.MustCompile(`^## (ADR-(\d+))(?:[:\s]|$)`)

type section struct {
	number uint64
	line   int
	text   string
}

// journal is the titled sections of the decision journal. A title is a `## ADR-NNN` line outside
// a code block (``` or ~~~): what an example cites in a block is not a decision. A section runs
// from its title to the next `## ` title, also outside a code block.
type journal struct{ sections []section }

func fenceOf(line string) (ch byte, n int, rest string, ok bool) {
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

func parseJournal(text string) journal {
	var j journal
	var openCh byte
	openLen := 0
	current := false
	appendLine := func(line string) {
		if current && len(j.sections) > 0 {
			j.sections[len(j.sections)-1].text += line + "\n"
		}
	}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if openCh != 0 {
			if ch, n, rest, ok := fenceOf(line); ok && ch == openCh && n >= openLen && strings.TrimSpace(rest) == "" {
				openCh = 0
			}
			appendLine(line)
			continue
		}
		if ch, n, rest, ok := fenceOf(line); ok && !(ch == '`' && strings.Contains(rest, "`")) {
			openCh, openLen = ch, n
			appendLine(line)
			continue
		}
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
				j.sections = append(j.sections, section{num, i + 1, line + "\n"})
				current = true
			}
			continue
		}
		appendLine(line)
	}
	return j
}

// numberOf is the number of an `ADR-NNN` id, compared by value (`ADR-007` is `ADR-0007`).
func numberOf(id string) (uint64, bool) {
	digits, ok := strings.CutPrefix(id, "ADR-")
	if !ok || digits == "" {
		return 0, false
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		n = math.MaxUint64
	}
	return n, true
}

// linesOf are the lines of the titles of id: none if it is not titled, two or more if it is
// titled twice.
func (j journal) linesOf(id string) []int {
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

// section is the text of id's section, when a single title carries it.
func (j journal) section(id string) (string, bool) {
	lines := j.linesOf(id)
	if len(lines) != 1 {
		return "", false
	}
	n, _ := numberOf(id)
	for _, s := range j.sections {
		if s.number == n {
			return s.text, true
		}
	}
	return "", false
}

func sortedAnyKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
