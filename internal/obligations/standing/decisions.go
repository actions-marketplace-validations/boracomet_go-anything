package standing

// The human decisions: `go/obligations-decisions.toml`, outside the regenerated registry. The tool
// writes it (`obligations waive`, `obligations attest`) and a person can read and fix it
// (rust-anything's `standing/decisions.rs`).
//
//	[[waive]]
//	adr = "ADR-012"
//	date = "2026-11-26"
//	reason = "internal helpers of a CLI, reached through the commands"
//	pattern = "export:*"          # optional: what was typed
//	items = ["export:src/a.ts#f", "export:src/b.ts#g"]
//
//	[[attest]]
//	adr = "ADR-013"
//	date = "2026-11-26"
//	family = "command"
//	reason = "the six commands of the usage text are the listed ones"
//	state = "enumerated"
//	obligations = 6
//	unlisted = 0
//	fingerprint = "9f3a0c1d2b4e5f60"
//
//	[[size]]
//	adr = "ADR-014"
//	date = "2026-12-02"
//	reason = "re-implements html.parser and the bs4 tree builder, which no library reproduces"
//	unit = "src/scrape.py"
//	max = 6
//
// The file is read strictly, all faults at once, like the bindings: a wrong decision would make
// what blocks pass for waived. Nothing is applied if there is a fault. Each entry names an ADR
// that must be titled in `go/DECISIONS.md`: a waiver only holds with its written decision.

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/walk"
)

// DecisionsFile is the decisions file, from the repository root.
const DecisionsFile = core.GoDir + "/obligations-decisions.toml"

// maxGrowth is how many times the original's lines a port may take without a size decision. It
// is gate.MaxGrowth (internal/gate/size.go), duplicated here because gate reads the decisions of
// this package and must not be imported by it; keep the two equal.
const maxGrowth = 3.0

var (
	waiveKeys  = []string{"adr", "date", "reason", "pattern", "items"}
	sizeKeys   = []string{"adr", "date", "reason", "unit", "max"}
	attestKeys = []string{"adr", "date", "family", "reason", "state", "obligations", "unlisted", "fingerprint"}
)

// WaiveDecision is obligations that a person waives, with its ADR.
type WaiveDecision struct {
	ADR    string
	Date   string
	Reason string
	// Pattern is what was typed, when it was a pattern.
	Pattern *string
	Items   []string
}

// AttestDecision is the state of a family that a person attests, with its ADR.
type AttestDecision struct {
	ADR         string
	Date        string
	Family      obligations.Family
	Reason      string
	State       obligations.Completeness
	Obligations int
	Unlisted    int
	Fingerprint string
}

// SizeDecision lets one unit's port take more than maxGrowth times the original's lines.
type SizeDecision struct {
	ADR    string
	Date   string
	Reason string
	Unit   string
	Max    float64
}

// Decisions are all the decisions of the file, in its order.
type Decisions struct {
	Waives  []WaiveDecision
	Attests []AttestDecision
	Sizes   []SizeDecision
}

// Waived maps each waived id to the decision that waives it (the first one).
func (d *Decisions) Waived() map[string]*WaiveDecision {
	out := map[string]*WaiveDecision{}
	for i := range d.Waives {
		for _, item := range d.Waives[i].Items {
			if _, ok := out[item]; !ok {
				out[item] = &d.Waives[i]
			}
		}
	}
	return out
}

// Attestation is the attestation that counts for a family: the last one written. A newer one
// replaces a stale one without deleting it, so the file keeps the history.
func (d *Decisions) Attestation(family obligations.Family) *AttestDecision {
	for i := len(d.Attests) - 1; i >= 0; i-- {
		if d.Attests[i].Family == family {
			return &d.Attests[i]
		}
	}
	return nil
}

// Size is the size allowance of a unit: the last one written.
func (d *Decisions) Size(unit string) *SizeDecision {
	for i := len(d.Sizes) - 1; i >= 0; i-- {
		if d.Sizes[i].Unit == unit {
			return &d.Sizes[i]
		}
	}
	return nil
}

// ReadDecisions reads the decisions of the repository root (already resolved). A missing file
// decides nothing; a file that does not open or that is wrong is an error that lists its faults.
func ReadDecisions(root string) (*Decisions, error) {
	opened := evidence.Open(root, DecisionsFile)
	switch {
	case opened.IsRefused():
		return nil, fmt.Errorf("%s is not opened: %s", DecisionsFile, opened.Refused)
	case !opened.IsText():
		return &Decisions{}, nil
	}
	j, err := journalOf(root)
	if err != nil {
		return nil, err
	}
	return parseDecisions(opened.Text, j)
}

// WaivedIDs are the ids waived by the decisions file of the repository repo, for `gate`. A missing
// file waives nothing; a bad file is an error. (rust-anything's `standing::waived_ids`.)
func WaivedIDs(repo string) (map[string]bool, error) {
	root, err := walk.ResolveRoot(repo)
	if err != nil {
		return nil, err
	}
	d, err := ReadDecisions(root)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for id := range d.Waived() {
		out[id] = true
	}
	return out, nil
}

// SizeAllowance is the size decision for a unit of the repository repo, nil when there is none.
// (rust-anything's `standing::size_allowance`.)
func SizeAllowance(repo, unit string) (*SizeDecision, error) {
	root, err := walk.ResolveRoot(repo)
	if err != nil {
		return nil, err
	}
	d, err := ReadDecisions(root)
	if err != nil {
		return nil, err
	}
	return d.Size(unit), nil
}

// reasonFault says what is wrong with a reason: one sentence, on one line. The command line's
// refusals and the file's faults go through here. "" when it is fine.
func reasonFault(reason string) string {
	switch {
	case strings.TrimSpace(reason) == "":
		return "the reason is empty: say why"
	case strings.ContainsAny(reason, "\n\r"):
		return "the reason must be on one line"
	}
	for _, r := range reason {
		if r != '\t' && unicode.IsControl(r) {
			return "the reason must be printable text: it holds a control character"
		}
	}
	return ""
}

func parseDecisions(text string, j *Journal) (*Decisions, error) {
	var doc map[string]any
	if err := toml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf("invalid %s: %v", DecisionsFile, err)
	}
	var faults []string
	for _, key := range sortedKeys(doc) {
		if key != "waive" && key != "attest" && key != "size" {
			faults = append(faults, fmt.Sprintf("unknown key `%s` (the tables are `[[waive]]`, `[[attest]]` and `[[size]]`)", key))
		}
	}
	d := &Decisions{}
	for _, kind := range []struct{ key, what string }{{"waive", "waiver"}, {"attest", "attestation"}, {"size", "size allowance"}} {
		item, ok := doc[kind.key]
		if !ok {
			continue
		}
		tables, ok := item.([]any)
		if ok {
			for _, t := range tables {
				if _, isTable := t.(map[string]any); !isTable {
					ok = false
				}
			}
		}
		if !ok {
			faults = append(faults, fmt.Sprintf("`%s` must be written as `[[%s]]` tables", kind.key, kind.key))
			continue
		}
		for i, t := range tables {
			table := t.(map[string]any)
			fault := func(why string) {
				faults = append(faults, fmt.Sprintf("[[%s]] #%d: %s", kind.key, i+1, why))
			}
			h := readHead(table, j, kind.what, fault)
			switch kind.key {
			case "waive":
				if w, ok := readWaive(table, h, fault); ok {
					// The cited section must name what the waiver decides: the first id, which is
					// the first one `waive` writes.
					namesWhat(j, w.ADR, w.Items[0], fault)
					d.Waives = append(d.Waives, w)
				}
			case "size":
				if s, ok := readSize(table, h, fault); ok {
					namesWhat(j, s.ADR, s.Unit, fault)
					d.Sizes = append(d.Sizes, s)
				}
			default:
				if a, ok := readAttest(table, h, fault); ok {
					namesWhat(j, a.ADR, a.Family.Label(), fault)
					d.Attests = append(d.Attests, a)
				}
			}
		}
	}
	faults = append(faults, duplicates(d)...)
	if len(faults) == 0 {
		return d, nil
	}
	return nil, errors.New("invalid " + DecisionsFile + ":\n  - " + strings.Join(faults, "\n  - "))
}

// head is the fields every kind of entry has: the ADR, the date and the reason.
type head struct{ adr, date, reason string }

func textOf(table map[string]any, key string) string {
	s, _ := table[key].(string)
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return s
}

// namesWhat: the section of the cited ADR must write what between backticks. Without that, an
// unrelated ADR (or one emptied afterwards) would make a decision hold that it does not carry. A
// missing ADR or one titled twice already has its fault: no second one here.
func namesWhat(j *Journal, adrID, what string, fault func(string)) {
	if sec, ok := j.Section(adrID); ok && !names(sec, what) {
		fault(fmt.Sprintf("%s does not mention `%s`: the section must name what the decision decides", adrID, what))
	}
}

func readHead(table map[string]any, j *Journal, what string, fault func(string)) *head {
	ok := true
	h := &head{}
	if adrID := textOf(table, "adr"); adrID == "" {
		fault("`adr` is missing or empty: name the decision record")
		ok = false
	} else {
		lines := j.LinesOf(adrID)
		switch {
		case len(lines) == 0:
			fault(fmt.Sprintf("%s is not in %s: a %s only holds with its decision record", adrID, ADRFile, what))
			ok = false
		case len(lines) > 1:
			at := make([]string, len(lines))
			for i, l := range lines {
				at[i] = fmt.Sprint(l)
			}
			fault(fmt.Sprintf("%s is titled %d times in %s (lines %s): a %s needs one record, not an ambiguous one",
				adrID, len(lines), ADRFile, strings.Join(at, ", "), what))
			ok = false
		}
		h.adr = adrID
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
	} else {
		if why := reasonFault(reason); why != "" {
			fault("`reason`: " + why)
			ok = false
		}
		h.reason = reason
	}
	if !ok {
		return nil
	}
	return h
}

func unknownKeys(table map[string]any, keys []string, fault func(string)) {
	for _, key := range sortedKeys(table) {
		known := false
		for _, k := range keys {
			known = known || k == key
		}
		if !known {
			fault(fmt.Sprintf("unknown key `%s`", key))
		}
	}
}

func readWaive(table map[string]any, h *head, fault func(string)) (WaiveDecision, bool) {
	unknownKeys(table, waiveKeys, fault)
	var items []string
	ok := true
	switch list, isList := table["items"].([]any); {
	case !isList:
		fault("`items` must be a non-empty array of obligation ids")
		ok = false
	case len(list) == 0:
		fault("`items` is empty")
		ok = false
	default:
		for _, value := range list {
			id, isString := value.(string)
			switch {
			case !isString || strings.TrimSpace(id) == "":
				fault("`items` holds something that is not a non-empty string")
				ok = false
			case contains(items, id):
				fault(fmt.Sprintf("`%s` is listed twice in `items`", id))
				ok = false
			default:
				items = append(items, id)
			}
		}
	}
	var pattern *string
	if item, has := table["pattern"]; has {
		if p, isString := item.(string); isString && strings.TrimSpace(p) != "" {
			pattern = &p
		} else {
			fault("`pattern` must be a non-empty string when it is there")
			ok = false
		}
	}
	if h == nil || !ok {
		return WaiveDecision{}, false
	}
	return WaiveDecision{ADR: h.adr, Date: h.date, Reason: h.reason, Pattern: pattern, Items: items}, true
}

func readSize(table map[string]any, h *head, fault func(string)) (SizeDecision, bool) {
	unknownKeys(table, sizeKeys, fault)
	unit := textOf(table, "unit")
	if unit == "" {
		fault("`unit` is missing or empty: name the unit as its `" + core.ManifestFile + "` does")
	}
	maxOK := false
	var limit float64
	switch v := table["max"].(type) {
	case float64:
		limit, maxOK = v, true
	case int64:
		limit, maxOK = float64(v), true
	}
	if !maxOK || math.IsNaN(limit) || math.IsInf(limit, 0) || limit <= maxGrowth {
		fault(fmt.Sprintf("`max` must be a number greater than %g, the times the original's lines a port may take without a decision", maxGrowth))
		maxOK = false
	}
	if h == nil || unit == "" || !maxOK {
		return SizeDecision{}, false
	}
	return SizeDecision{ADR: h.adr, Date: h.date, Reason: h.reason, Unit: unit, Max: limit}, true
}

func count(table map[string]any, key string, fault func(string)) (int, bool) {
	n, ok := table[key].(int64)
	if !ok || n < 0 {
		fault(fmt.Sprintf("`%s` must be a whole number, zero or more", key))
		return 0, false
	}
	return int(n), true
}

func isFingerprint(f string) bool {
	if len(f) != 16 {
		return false
	}
	for i := 0; i < len(f); i++ {
		if (f[i] < '0' || f[i] > '9') && (f[i] < 'a' || f[i] > 'f') {
			return false
		}
	}
	return true
}

func readAttest(table map[string]any, h *head, fault func(string)) (AttestDecision, bool) {
	unknownKeys(table, attestKeys, fault)
	ok := true
	var family obligations.Family
	if name := textOf(table, "family"); name == "" {
		fault("`family` is missing or empty")
		ok = false
	} else if f, err := obligations.ParseFamily(name); err != nil {
		fault(err.Error())
		ok = false
	} else {
		family = f
	}
	var state obligations.Completeness
	if name := textOf(table, "state"); name == "" {
		fault("`state` is missing or empty")
		ok = false
	} else if s, err := obligations.ParseCompleteness(name); err != nil {
		fault(err.Error())
		ok = false
	} else if s == obligations.Complete {
		fault("`state` is `complete`: a complete family needs no attestation")
		ok = false
	} else {
		state = s
	}
	listed, listedOK := count(table, "obligations", fault)
	unlisted, unlistedOK := count(table, "unlisted", fault)
	var fingerprint string
	switch f := textOf(table, "fingerprint"); {
	case f == "":
		fault("`fingerprint` is missing or empty")
		ok = false
	case !isFingerprint(f):
		fault(fmt.Sprintf("`fingerprint` `%s` is not 16 lowercase hexadecimal digits", f))
		ok = false
	default:
		fingerprint = f
	}
	if h == nil || !ok || !listedOK || !unlistedOK {
		return AttestDecision{}, false
	}
	return AttestDecision{ADR: h.adr, Date: h.date, Family: family, Reason: h.reason, State: state,
		Obligations: listed, Unlisted: unlisted, Fingerprint: fingerprint}, true
}

// duplicates are an id waived twice, or a family attested twice with the same fingerprint: the
// second entry would say nothing more, and a file with two voices hides an error.
func duplicates(d *Decisions) []string {
	var faults []string
	first := map[string]string{}
	for _, w := range d.Waives {
		for _, item := range w.Items {
			adrID, seen := first[item]
			switch {
			case seen && adrID != w.ADR:
				faults = append(faults, fmt.Sprintf("`%s` is waived twice (%s and %s)", item, adrID, w.ADR))
			case seen:
				faults = append(faults, fmt.Sprintf("`%s` is waived twice (both under %s)", item, w.ADR))
			default:
				first[item] = w.ADR
			}
		}
	}
	type key struct {
		family      obligations.Family
		fingerprint string
	}
	attested := map[key]bool{}
	for _, a := range d.Attests {
		k := key{a.Family, a.Fingerprint}
		if attested[k] {
			faults = append(faults, fmt.Sprintf("family `%s` is attested twice with the same fingerprint", a.Family.Label()))
		}
		attested[k] = true
	}
	return faults
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
