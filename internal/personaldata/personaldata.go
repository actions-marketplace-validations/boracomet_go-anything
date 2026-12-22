// Package personaldata looks for likely personal data and keys in the inputs a person supplied:
// which kinds and in which recorded cases, never a value (rust-anything's `personal_data.rs`). A
// recording is meant to be committed, and what `--inputs`, a test suite or a shadow's journal
// gives it can be real. Nothing here can say that a recording holds none.
package personaldata

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// Kind is one of the four things looked for.
type Kind string

const (
	EmailAddress Kind = "email_address"
	CardNumber   Kind = "card_number"
	PrivateKey   Kind = "private_key"
	AccessKey    Kind = "access_key"
)

// kinds are in the order a warning lists them.
var kinds = []struct {
	Kind Kind
	Name string
	In   func(string) bool
}{
	{EmailAddress, "an email address", email},
	{CardNumber, "a card number", card},
	{PrivateKey, "a private key", privateKey.MatchString},
	{AccessKey, "an access key", accessKey.MatchString},
}

// Place is one recorded case with likely personal data: its line in cases.jsonl, the function or
// class it calls ("" for an app case), and what it looks like. It never holds the value.
type Place struct {
	Line  int    `json:"line"`
	Fn    string `json:"fn,omitempty"`
	Kinds []Kind `json:"kinds"`
}

// Found is what the supplied cases of a recording hold.
type Found struct {
	Cases   int          `json:"cases"`
	Kinds   map[Kind]int `json:"kinds"` // in how many cases each was seen
	Places  []Place      `json:"places"`
	Warning string       `json:"warning"`
}

// shownPlaces is how many places a warning names.
const shownPlaces = 10

// Source is where the cases came from, for the warning's words.
type Source int

const (
	// Supplied are `record --inputs` and `--from-tests`.
	Supplied Source = iota
	// Journal is `fuzz --journal --keep`.
	Journal
	// AppInputs is the file of `app record --inputs`: its places are lines of that file.
	AppInputs
)

// CheckInputs looks in the lines of an `app record --inputs` file, one JSON object each; nil when it
// sees nothing. A line that is no JSON is the recorder's to refuse. A base64 body is not decoded.
func CheckInputs(data []byte) *Found {
	f := &Found{Kinds: map[Kind]int{}}
	for i, line := range bytes.Split(bytes.TrimPrefix(data, []byte("\uFEFF")), []byte("\n")) {
		v, err := jsonv.Parse(bytes.TrimSpace(line))
		if err != nil {
			continue
		}
		seen := map[Kind]bool{}
		inValue(v, seen)
		f.add(Place{Line: i + 1}, seen)
	}
	return f.finish(AppInputs)
}

// add counts one case with what was seen in it.
func (f *Found) add(p Place, seen map[Kind]bool) {
	if len(seen) == 0 {
		return
	}
	for _, k := range kinds {
		if seen[k.Kind] {
			p.Kinds = append(p.Kinds, k.Kind)
			f.Kinds[k.Kind]++
		}
	}
	f.Places = append(f.Places, p)
}

func (f *Found) finish(from Source) *Found {
	if f.Cases = len(f.Places); f.Cases == 0 {
		return nil
	}
	f.Warning = f.warning(from)
	return f
}

// Check looks in the arguments of the cases a person supplied, by their line in cases.jsonl; nil
// when it sees nothing. What the original answered is not looked at: it is made from the inputs.
func Check(cases map[int]core.Case, from Source) *Found {
	lines := make([]int, 0, len(cases))
	for n := range cases {
		lines = append(lines, n)
	}
	slices.Sort(lines)
	f := &Found{Kinds: map[Kind]int{}}
	for _, n := range lines {
		c := cases[n]
		seen := map[Kind]bool{}
		for _, vs := range [][]jsonv.Value{c.Args, c.Ctor, c.Calls} {
			for _, v := range vs {
				inValue(v, seen)
			}
		}
		if c.Kwargs != nil {
			inValue(*c.Kwargs, seen)
		}
		p := Place{Line: n, Fn: c.Fn}
		if c.IsScenario() {
			p.Fn = c.Class
		}
		f.add(p, seen)
	}
	return f.finish(from)
}

func (f *Found) warning(from Source) string {
	cases, hold := "cases", "hold"
	if f.Cases == 1 {
		cases, hold = "case", "holds"
	}
	origin := "recorded from the inputs you supplied"
	way := "replace it in your inputs with made-up values (addresses at example.com) and record again"
	if from == Journal {
		origin = "kept from the journal"
		way = "record again, which leaves the kept cases out, and give the calls with made-up values (addresses at example.com) with --inputs"
	}
	file := core.CasesFile
	if from == AppInputs {
		file = "the --inputs file"
	}
	var listed []string
	for _, k := range kinds {
		if n := f.Kinds[k.Kind]; n > 0 {
			listed = append(listed, fmt.Sprintf("%s in %d", k.Name, n))
		}
	}
	var at []string
	for i, p := range f.Places {
		if i == shownPlaces {
			at = append(at, fmt.Sprintf("%d more", f.Cases-shownPlaces))
			break
		}
		if p.Fn == "" {
			at = append(at, fmt.Sprintf("line %d", p.Line))
			continue
		}
		at = append(at, fmt.Sprintf("line %d (%s)", p.Line, p.Fn))
	}
	return fmt.Sprintf("%d %s %s %s what looks like personal data or a key: %s. In %s: %s. The recording is meant to be committed. If it is real, %s. Only common forms of these four are looked for: email addresses, card numbers, private keys and access keys",
		f.Cases, cases, origin, hold, strings.Join(listed, ", "), file, strings.Join(at, ", "), way)
}

// inValue adds the kinds a value holds: in its strings, its object keys and its numbers.
func inValue(v jsonv.Value, seen map[Kind]bool) {
	switch v.Kind() {
	case jsonv.String:
		inText(v.Str(), seen)
	case jsonv.Number:
		if card(v.Literal()) {
			seen[CardNumber] = true
		}
	case jsonv.Array:
		for _, item := range v.Items() {
			inValue(item, seen)
		}
	case jsonv.Object:
		for _, m := range v.Members() {
			inText(m.Key, seen)
			inValue(m.Value, seen)
		}
	}
}

func inText(text string, seen map[Kind]bool) {
	for _, k := range kinds {
		if !seen[k.Kind] && k.In(text) {
			seen[k.Kind] = true
		}
	}
}

var (
	emailPattern = regexp.MustCompile(`(?i)([a-z0-9._%+'-]*[a-z0-9_+-])(?:@|%40)((?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+(?:[a-z]{2,}|xn--[a-z0-9-]+))`)
	cardPattern  = regexp.MustCompile(`[0-9]{14,16}|[0-9]{4} [0-9]{4} [0-9]{4} [0-9]{4}|[0-9]{4}-[0-9]{4}-[0-9]{4}-[0-9]{4}|[0-9]{4} [0-9]{6} [0-9]{4,5}|[0-9]{4}-[0-9]{6}-[0-9]{4,5}`)
	privateKey   = regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
	accessKey    = regexp.MustCompile(`\b(?:(?:AKIA|ASIA)[A-Z0-9]{16}|gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{22,}|glpat-[A-Za-z0-9_-]{20,}|npm_[A-Za-z0-9]{36}|[sr]k_live_[A-Za-z0-9]{16,}|sk-(?:ant|proj)-[A-Za-z0-9_-]{20,}|xox[abeoprs]-[A-Za-z0-9-]{10,}|AIza[A-Za-z0-9_-]{35})`)
)

// fileEndings are the endings of a file name that a domain also could have: `logo@2x.png`.
var fileEndings = []string{
	"avif", "css", "gif", "html", "ico", "jpeg", "jpg", "js", "json", "jsx", "md", "mjs", "pdf",
	"png", "scss", "svg", "ts", "tsx", "txt", "webp", "xml", "yml",
}

// reservedDomain is a domain nobody can have, which made-up addresses use (RFC 2606 and 6761).
func reservedDomain(labels []string) bool {
	last := labels[len(labels)-1]
	if slices.Contains([]string{"example", "test", "invalid", "localhost", "local"}, last) {
		return true
	}
	return len(labels) >= 2 && labels[len(labels)-2] == "example" && slices.Contains([]string{"com", "net", "org", "edu"}, last)
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func allDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func email(text string) bool {
	for _, at := range emailPattern.FindAllStringSubmatchIndex(text, -1) {
		local, labels := text[at[2]:at[3]], strings.Split(strings.ToLower(text[at[4]:at[5]]), ".")
		version := allDigits(labels[0]) && len(labels) > 1 && isDigit(labels[1][0])
		file := slices.Contains(fileEndings, labels[len(labels)-1])
		placeholder := len(local) == 1 && len(labels[0]) == 1
		if reservedDomain(labels) || version || file || placeholder || strings.EqualFold(local, "git") || inUserinfo(text[:at[2]]) {
			continue
		}
		return true
	}
	return false
}

// inUserinfo is whether what follows before is the user of an address, as in
// `postgres://app:secret@db.corp.com`: a `://` in the same word with no path after it.
func inUserinfo(before string) bool {
	if i := strings.LastIndexFunc(before, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(`"'<>`, r) }); i >= 0 {
		_, n := utf8.DecodeRuneInString(before[i:])
		before = before[i+n:]
	}
	i := strings.LastIndex(before, "://")
	return i >= 0 && !strings.ContainsAny(before[i+3:], "/?#")
}

func alphanumeric(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

func card(text string) bool {
	joined := func(r rune) bool { return alphanumeric(r) || r == '.' || r == '-' || r == '_' }
	for _, at := range cardPattern.FindAllStringIndex(text, -1) {
		if r, n := utf8.DecodeLastRuneInString(text[:at[0]]); n > 0 && joined(r) {
			continue
		}
		if r, n := utf8.DecodeRuneInString(text[at[1]:]); n > 0 && joined(r) {
			// A full stop or a dash ends a sentence, not the number, unless more follows it.
			next, m := utf8.DecodeRuneInString(text[at[1]+n:])
			if r != '.' && r != '-' || m > 0 && alphanumeric(next) {
				continue
			}
		}
		digits := strings.NewReplacer(" ", "", "-", "").Replace(text[at[0]:at[1]])
		if cardNetwork(digits) && luhn(digits) {
			return true
		}
	}
	return false
}

// luhn is whether the last digit is the check digit of the others.
func luhn(digits string) bool {
	sum := 0
	for i := range len(digits) {
		d := int(digits[len(digits)-1-i] - '0')
		if i%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

// cardNetwork is whether a number of this length starts as a card network's do, so that a time in
// nanoseconds or an id is not taken for a card when its check digit happens to fit.
func cardNetwork(digits string) bool {
	prefix := func(n, from, to int) bool {
		p := 0
		for _, c := range digits[:n] {
			p = p*10 + int(c-'0')
		}
		return p >= from && p <= to
	}
	switch len(digits) {
	case 14:
		return prefix(3, 300, 305) || prefix(2, 36, 36) || prefix(2, 38, 39)
	case 15:
		return prefix(2, 34, 34) || prefix(2, 37, 37)
	case 16:
		return prefix(1, 4, 4) || prefix(2, 51, 55) || prefix(2, 62, 62) || prefix(2, 65, 65) ||
			prefix(3, 644, 649) || prefix(4, 2221, 2720) || prefix(4, 3528, 3589) || prefix(4, 6011, 6011)
	}
	return false
}
