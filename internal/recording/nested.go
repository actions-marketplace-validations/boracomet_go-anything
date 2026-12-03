package recording

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// A string argument that holds JSON, or base64 of JSON (a token, a cursor, a payload), is a
// structured value in disguise. `record` makes, from each `--inputs` call holding one, calls
// with one leaf inside changed (a date in another shape, a number at an edge, a string trap, a
// flipped boolean), encoded back the way it came: rust-anything's `nested.rs`, the recorded half
// (salt 0, `nested::cases`). The salted half is `fuzz`'s (internal/fuzz/nested.go), which keeps
// its own copy of the codec and the date shapes. The shapes that depend on the local time zone
// (the reference's `local`, with a pinned clock) are left out, as in fuzz.

const (
	nestMaxDepth   = 3
	nestMaxLeaves  = 64
	nestInnerLimit = 40
)

type nestCodec struct {
	base64 bool
	url    bool
	pad    bool
}

const (
	nestStdTable = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	nestURLTable = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
)

func nestB64Encode(b []byte, url, pad bool) string {
	table := nestStdTable
	if url {
		table = nestURLTable
	}
	var out strings.Builder
	for i := 0; i < len(b); i += 3 {
		chunk := b[i:min(i+3, len(b))]
		var n uint32
		for j, c := range chunk {
			n |= uint32(c) << (16 - 8*uint(j))
		}
		for k := 0; k <= len(chunk); k++ {
			out.WriteByte(table[(n>>(18-6*uint(k)))&0x3f])
		}
		if pad {
			for j := len(chunk); j < 3; j++ {
				out.WriteByte('=')
			}
		}
	}
	return out.String()
}

// nestB64Decode reads canonical base64 only: what it decodes encodes back to the same text.
func nestB64Decode(s string) (data []byte, url, pad, ok bool) {
	pad = strings.HasSuffix(s, "=")
	body := strings.TrimRight(s, "=")
	if len(body) < 4 || len(s)-len(body) > 2 || (pad && len(s)%4 != 0) {
		return nil, false, false, false
	}
	hasURL, hasStd := strings.ContainsAny(body, "-_"), strings.ContainsAny(body, "+/")
	switch {
	case hasURL && hasStd:
		return nil, false, false, false
	case hasURL:
		url = true
	case hasStd:
	default:
		url = !pad
	}
	table := nestStdTable
	if url {
		table = nestURLTable
	}
	var acc uint32
	var bits uint
	for i := 0; i < len(body); i++ {
		v := strings.IndexByte(table, body[i])
		if v < 0 {
			return nil, false, false, false
		}
		acc = ((acc << 6) | uint32(v)) & 0xFFFF
		bits += 6
		if bits >= 8 {
			bits -= 8
			data = append(data, byte(acc>>bits))
		}
	}
	if nestB64Encode(data, url, pad) != s {
		return nil, false, false, false
	}
	return data, url, pad, true
}

func nestStructured(v jsonv.Value) bool { return v.Kind() == jsonv.Object || v.Kind() == jsonv.Array }

// nestDecode reads a string as JSON, or as base64 of JSON, when it holds an object or an array.
func nestDecode(s string) (nestCodec, jsonv.Value, bool) {
	start := strings.TrimLeft(s, " \t\r\n")
	if strings.HasPrefix(start, "{") || strings.HasPrefix(start, "[") {
		v, err := jsonv.Parse([]byte(s))
		if err != nil || !nestStructured(v) {
			return nestCodec{}, jsonv.Value{}, false
		}
		return nestCodec{}, v, true
	}
	data, url, pad, ok := nestB64Decode(s)
	if !ok {
		return nestCodec{}, jsonv.Value{}, false
	}
	v, err := jsonv.Parse(data)
	if err != nil || !nestStructured(v) {
		return nestCodec{}, jsonv.Value{}, false
	}
	return nestCodec{base64: true, url: url, pad: pad}, v, true
}

func nestEncode(v jsonv.Value, c nestCodec) string {
	text := v.String()
	if !c.base64 {
		return text
	}
	return nestB64Encode([]byte(text), c.url, c.pad)
}

type nestPath []string

func nestLeaves(v jsonv.Value, at nestPath, out *[]nestPath) {
	switch v.Kind() {
	case jsonv.Object:
		for _, m := range v.Members() {
			nestLeaves(m.Value, append(append(nestPath{}, at...), m.Key), out)
		}
	case jsonv.Array:
		for i, x := range v.Items() {
			nestLeaves(x, append(append(nestPath{}, at...), strconv.Itoa(i)), out)
		}
	default:
		if len(*out) < nestMaxLeaves {
			*out = append(*out, append(nestPath{}, at...))
		}
	}
}

func nestGetAt(v jsonv.Value, at nestPath) (jsonv.Value, bool) {
	for _, step := range at {
		switch v.Kind() {
		case jsonv.Object:
			x, ok := v.Get(step)
			if !ok {
				return v, false
			}
			v = x
		case jsonv.Array:
			i, err := strconv.Atoi(step)
			if err != nil || i < 0 || i >= len(v.Items()) {
				return v, false
			}
			v = v.Items()[i]
		default:
			return v, false
		}
	}
	return v, true
}

func nestSetAt(v jsonv.Value, at nestPath, repl jsonv.Value) jsonv.Value {
	if len(at) == 0 {
		return repl
	}
	switch v.Kind() {
	case jsonv.Object:
		members := append([]jsonv.Member{}, v.Members()...)
		for i, m := range members {
			if m.Key == at[0] {
				members[i].Value = nestSetAt(m.Value, at[1:], repl)
			}
		}
		return jsonv.ObjectValue(members...)
	case jsonv.Array:
		items := append([]jsonv.Value{}, v.Items()...)
		if i, err := strconv.Atoi(at[0]); err == nil && i >= 0 && i < len(items) {
			items[i] = nestSetAt(items[i], at[1:], repl)
		}
		return jsonv.ArrayValue(items...)
	}
	return v
}

var (
	nestNumericDate = regexp.MustCompile(`^\s*(?:[+-]?\d{4,6}-\d{1,2}|\d{1,4}/\d{1,2}/\d{1,4})`)
	nestMonthDate   = regexp.MustCompile(`(?i)\b(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?(?:\s|,|$)`)
	nestIsoDate     = regexp.MustCompile(`(\d{4})-(\d{1,2})-(\d{1,2})(?:[Tt ](\d{1,2}):(\d{2})(?::(\d{2})(?:\.(\d{1,3}))?)?)?`)
)

func nestLooksLikeDate(s string) bool {
	return len(s) <= 80 && strings.ContainsAny(s, "0123456789") && (nestNumericDate.MatchString(s) || nestMonthDate.MatchString(s))
}

type nestParts struct{ y, mo, d, h, mi, s, ms int }

var nestDefaultParts = nestParts{2026, 11, 25, 10, 0, 0, 0}

func nestDateParts(s string) nestParts {
	c := nestIsoDate.FindStringSubmatch(s)
	if c == nil {
		return nestDefaultParts
	}
	n := func(i, def int) int {
		if c[i] == "" {
			return def
		}
		if v, err := strconv.Atoi(c[i]); err == nil {
			return v
		}
		return def
	}
	return nestParts{
		y: n(1, nestDefaultParts.y), mo: min(max(n(2, nestDefaultParts.mo), 1), 12), d: min(max(n(3, nestDefaultParts.d), 1), 31),
		h: min(max(n(4, 0), 0), 23), mi: min(max(n(5, 0), 0), 59), s: min(max(n(6, 0), 0), 59), ms: min(max(n(7, 0), 0), 999),
	}
}

func nestWeekday(y, m, d int) int {
	if m <= 2 {
		y--
	}
	era := nestFloorDiv(y, 400)
	yoe := y - era*400
	doy := (153*((m+9)%12)+2)/5 + d - 1
	days := era*146097 + yoe*365 + yoe/4 - yoe/100 + doy - 719468
	return ((days+4)%7 + 7) % 7
}

func nestFloorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

var (
	nestMonths   = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	nestWeekdays = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
)

var nestDateEdges = []string{
	"2026-02-29", "2024-02-29T12:00:00Z", "2026-13-01T00:00:00Z", "2026-11-31T00:00:00Z",
	"2026-11-25T24:00:00Z", "2026-11-25T23:59:60Z", "1969-12-31T23:59:59.999Z", "0000-01-01T00:00:00Z",
	"-000001-01-01T00:00:00Z", "+275760-09-13T00:00:00.000Z", "+275760-09-13T00:00:00.001Z", "not a date",
}

// nestDates are one moment in the shapes callers write nestDates in, then the edges every parser
// disagrees on. Shapes that depend on the local time zone need a pinned clock and wait for it.
func nestDates(p nestParts) []string {
	long := nestMonths[(p.mo-1)%12]
	mon := long[:3]
	wd := nestWeekdays[nestWeekday(p.y, p.mo, p.d)]
	yy := ((p.y % 100) + 100) % 100
	date := fmt.Sprintf("%04d-%02d-%02d", p.y, p.mo, p.d)
	tm := fmt.Sprintf("%02d:%02d:%02d", p.h, p.mi, p.s)
	out := []string{
		date + "T" + tm + "Z",
		fmt.Sprintf("%sT%s.%03dZ", date, tm, p.ms),
		date + "T" + tm + "+05:30",
		fmt.Sprintf("%sT%s.%03d-08:00", date, tm, p.ms),
		fmt.Sprintf("%sT%02d:%02dZ", date, p.h, p.mi),
		date,
		fmt.Sprintf("%04d-%02d", p.y, p.mo),
		fmt.Sprintf("%04d", p.y),
		fmt.Sprintf("%sT%s.%03d123Z", date, tm, p.ms),
		date + " " + tm + "Z",
		date + "t" + tm + "z",
		date + "T" + tm + "+0530",
		fmt.Sprintf("+%06d-%02d-%02dT%sZ", p.y, p.mo, p.d, tm),
		fmt.Sprintf("%s, %02d %s %04d %s GMT", wd, p.d, mon, p.y, tm),
		fmt.Sprintf("%s %s %02d %04d %s GMT+0000 (Coordinated Universal Time)", wd, mon, p.d, p.y, tm),
		fmt.Sprintf("%s %d, %04d %s UTC", mon, p.d, p.y, tm),
		fmt.Sprintf("%s %d, %04d %02d:%02d GMT", long, p.d, p.y, p.h, p.mi),
		fmt.Sprintf("%d %s %04d %s +0000", p.d, mon, p.y, tm),
		fmt.Sprintf("%s %d, %02d %02d:%02d GMT", mon, p.d, yy, p.h, p.mi),
		fmt.Sprintf("%04d/%02d/%02d %s GMT", p.y, p.mo, p.d, tm),
		fmt.Sprintf("%04d-%d-%dT%d:%02d:%02dZ", p.y, p.mo, p.d, p.h, p.mi, p.s),
	}
	return append(out, nestDateEdges...)
}

func nestNumbers() []jsonv.Value {
	var out []jsonv.Value
	for _, t := range []codegen.Type{{Kind: codegen.Int}, {Kind: codegen.Float}} {
		for _, v := range TrapValues(t) {
			if v.Kind() == jsonv.Number {
				out = append(out, v)
			}
		}
	}
	return out
}

func nestStrings(ss []string) []jsonv.Value {
	out := make([]jsonv.Value, len(ss))
	for i, s := range ss {
		out[i] = jsonv.StringValue(s)
	}
	return out
}

// nestCandidates are the values a leaf is changed to, in order (the reference's `candidates`).
func nestCandidates(leaf jsonv.Value, depth int) []jsonv.Value {
	var out []jsonv.Value
	switch leaf.Kind() {
	case jsonv.String:
		var inner []string
		if depth < nestMaxDepth {
			inner = nestVariantsAt(leaf.Str(), depth+1, nestInnerLimit)
		}
		switch {
		case len(inner) > 0:
			out = nestStrings(inner)
		case nestLooksLikeDate(leaf.Str()):
			out = nestStrings(nestDates(nestDateParts(leaf.Str())))
		default:
			out = TrapValues(codegen.Type{Kind: codegen.Str})
		}
	case jsonv.Number:
		out = nestNumbers()
	case jsonv.Bool:
		out = []jsonv.Value{jsonv.BoolValue(!leaf.Bool())}
	case jsonv.Null:
		out = JSONValues()
	}
	out = append(out, jsonv.NullValue())
	kept := out[:0]
	for _, c := range out {
		if !jsonv.Equal(c, leaf) {
			kept = append(kept, c)
		}
	}
	return kept
}

// nestVariantsAt is s with one leaf changed, each leaf in turn through its candidates, up to
// limit texts other than s (the reference's `variants_at`).
func nestVariantsAt(s string, depth, limit int) []string {
	c, decoded, ok := nestDecode(s)
	if !ok {
		return nil
	}
	var paths []nestPath
	nestLeaves(decoded, nil, &paths)
	options := make([][]jsonv.Value, len(paths))
	longest := 0
	for i, p := range paths {
		if leaf, ok := nestGetAt(decoded, p); ok {
			options[i] = nestCandidates(leaf, depth)
		}
		longest = max(longest, len(options[i]))
	}
	seen := map[string]bool{s: true}
	var out []string
	for k := 0; k < longest; k++ {
		for i, p := range paths {
			if k >= len(options[i]) {
				continue
			}
			text := nestEncode(nestSetAt(decoded, p, options[i][k]), c)
			if !seen[text] {
				seen[text] = true
				out = append(out, text)
				if len(out) >= limit {
					return out
				}
			}
		}
	}
	return out
}

// NestedCases are, for each function, up to count calls made from the seeds (the `--inputs`
// calls) by changing one leaf inside a string argument that decodes to JSON, spread evenly over
// the arguments that do (rust-anything's `nested::cases` with salt 0).
func NestedCases(seeds []Input, count int) []Input {
	if count <= 0 {
		return nil
	}
	type slot struct {
		seed Input
		at   int
	}
	var names []string
	slots := map[string][]slot{}
	for _, in := range seeds {
		if in.Class != "" {
			continue
		}
		for i, a := range in.Args {
			if a.Kind() != jsonv.String {
				continue
			}
			if _, _, ok := nestDecode(a.Str()); ok {
				if _, seen := slots[in.Fn]; !seen {
					names = append(names, in.Fn)
				}
				slots[in.Fn] = append(slots[in.Fn], slot{in, i})
			}
		}
	}
	sort.Strings(names)
	var out []Input
	for _, name := range names {
		list := slots[name]
		each := max((count+len(list)-1)/len(list), 1)
		lists := make([][]Input, len(list))
		longest := 0
		for j, s := range list {
			for _, text := range nestVariantsAt(s.seed.Args[s.at].Str(), 0, each) {
				args := append([]jsonv.Value{}, s.seed.Args...)
				args[s.at] = jsonv.StringValue(text)
				in := Input{Fn: s.seed.Fn, Args: args}
				if s.seed.Kwargs != nil && len(s.seed.Kwargs.Members()) > 0 {
					in.Kwargs = s.seed.Kwargs
				}
				lists[j] = append(lists[j], in)
			}
			longest = max(longest, len(lists[j]))
		}
		seen := map[string]bool{}
		made := 0
	all:
		for k := 0; k < longest; k++ {
			for _, l := range lists {
				if k >= len(l) {
					continue
				}
				key := l[k].Value().String()
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, l[k])
				if made++; made >= count {
					break all
				}
			}
		}
	}
	return out
}
