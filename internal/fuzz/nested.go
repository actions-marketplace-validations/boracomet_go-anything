package fuzz

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// A string argument that holds JSON, or base64 of JSON (a token, a cursor, a payload), is a
// structured value in disguise: the built-in generators would only ever make it a random string,
// and the original rejects that before it reaches any code worth comparing. `fuzz` decodes the
// strings the recording holds, changes one or two leaves inside (a date in another shape, a
// number at an edge, a string trap, a flipped boolean), and encodes them back the way they came.
// rust-anything's `nested.rs`, the salted half (`fuzz`); the recorded half belongs to `record`.

const (
	maxDepth  = 3
	maxLeaves = 64
)

type codec struct {
	base64 bool
	url    bool
	pad    bool
}

const (
	stdTable = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	urlTable = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
)

func b64Encode(b []byte, url, pad bool) string {
	table := stdTable
	if url {
		table = urlTable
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

// b64Decode reads canonical base64 only: what it decodes encodes back to the same text.
func b64Decode(s string) (data []byte, url, pad, ok bool) {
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
	table := stdTable
	if url {
		table = urlTable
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
	if b64Encode(data, url, pad) != s {
		return nil, false, false, false
	}
	return data, url, pad, true
}

func structured(v jsonv.Value) bool { return v.Kind() == jsonv.Object || v.Kind() == jsonv.Array }

// decode reads a string as JSON, or as base64 of JSON, when it holds an object or an array.
func decode(s string) (codec, jsonv.Value, bool) {
	start := strings.TrimLeft(s, " \t\r\n")
	if strings.HasPrefix(start, "{") || strings.HasPrefix(start, "[") {
		v, err := jsonv.Parse([]byte(s))
		if err != nil || !structured(v) {
			return codec{}, jsonv.Value{}, false
		}
		return codec{}, v, true
	}
	data, url, pad, ok := b64Decode(s)
	if !ok {
		return codec{}, jsonv.Value{}, false
	}
	v, err := jsonv.Parse(data)
	if err != nil || !structured(v) {
		return codec{}, jsonv.Value{}, false
	}
	return codec{base64: true, url: url, pad: pad}, v, true
}

func encode(v jsonv.Value, c codec) string {
	text := v.String()
	if !c.base64 {
		return text
	}
	return b64Encode([]byte(text), c.url, c.pad)
}

type path []string

func leaves(v jsonv.Value, at path, out *[]path) {
	switch v.Kind() {
	case jsonv.Object:
		for _, m := range v.Members() {
			leaves(m.Value, append(append(path{}, at...), m.Key), out)
		}
	case jsonv.Array:
		for i, x := range v.Items() {
			leaves(x, append(append(path{}, at...), strconv.Itoa(i)), out)
		}
	default:
		if len(*out) < maxLeaves {
			*out = append(*out, append(path{}, at...))
		}
	}
}

func getAt(v jsonv.Value, at path) (jsonv.Value, bool) {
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

func setAt(v jsonv.Value, at path, repl jsonv.Value) jsonv.Value {
	if len(at) == 0 {
		return repl
	}
	switch v.Kind() {
	case jsonv.Object:
		members := append([]jsonv.Member{}, v.Members()...)
		for i, m := range members {
			if m.Key == at[0] {
				members[i].Value = setAt(m.Value, at[1:], repl)
			}
		}
		return jsonv.ObjectValue(members...)
	case jsonv.Array:
		items := append([]jsonv.Value{}, v.Items()...)
		if i, err := strconv.Atoi(at[0]); err == nil && i >= 0 && i < len(items) {
			items[i] = setAt(items[i], at[1:], repl)
		}
		return jsonv.ArrayValue(items...)
	}
	return v
}

var (
	numericDate = regexp.MustCompile(`^\s*(?:[+-]?\d{4,6}-\d{1,2}|\d{1,4}/\d{1,2}/\d{1,4})`)
	monthDate   = regexp.MustCompile(`(?i)\b(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?(?:\s|,|$)`)
	isoDate     = regexp.MustCompile(`(\d{4})-(\d{1,2})-(\d{1,2})(?:[Tt ](\d{1,2}):(\d{2})(?::(\d{2})(?:\.(\d{1,3}))?)?)?`)
)

func looksLikeDate(s string) bool {
	return len(s) <= 80 && strings.ContainsAny(s, "0123456789") && (numericDate.MatchString(s) || monthDate.MatchString(s))
}

type parts struct{ y, mo, d, h, mi, s, ms int }

var defaultParts = parts{2026, 11, 25, 10, 0, 0, 0}

func dateParts(s string) parts {
	c := isoDate.FindStringSubmatch(s)
	if c == nil {
		return defaultParts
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
	return parts{
		y: n(1, defaultParts.y), mo: min(max(n(2, defaultParts.mo), 1), 12), d: min(max(n(3, defaultParts.d), 1), 31),
		h: min(max(n(4, 0), 0), 23), mi: min(max(n(5, 0), 0), 59), s: min(max(n(6, 0), 0), 59), ms: min(max(n(7, 0), 0), 999),
	}
}

func weekday(y, m, d int) int {
	if m <= 2 {
		y--
	}
	era := floorDiv(y, 400)
	yoe := y - era*400
	doy := (153*((m+9)%12)+2)/5 + d - 1
	days := era*146097 + yoe*365 + yoe/4 - yoe/100 + doy - 719468
	return ((days+4)%7 + 7) % 7
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

var (
	months   = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
	weekdays = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
)

var dateEdges = []string{
	"2026-02-29", "2024-02-29T12:00:00Z", "2026-13-01T00:00:00Z", "2026-11-31T00:00:00Z",
	"2026-11-25T24:00:00Z", "2026-11-25T23:59:60Z", "1969-12-31T23:59:59.999Z", "0000-01-01T00:00:00Z",
	"-000001-01-01T00:00:00Z", "+275760-09-13T00:00:00.000Z", "+275760-09-13T00:00:00.001Z", "not a date",
}

// dates are one moment in the shapes callers write dates in, then the edges every parser
// disagrees on. Shapes that depend on the local time zone need a pinned clock and wait for it.
func dates(p parts) []string {
	long := months[(p.mo-1)%12]
	mon := long[:3]
	wd := weekdays[weekday(p.y, p.mo, p.d)]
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
	return append(out, dateEdges...)
}

func randomDate(seed string, rng *recording.Rng) string {
	years := []int{1900, 1969, 1970, 1999, 2000, 2021, 2026, 2038, 2100, 9999}
	p := dateParts(seed)
	if rng.Below(4) != 0 {
		p = parts{years[rng.Below(len(years))], 1 + rng.Below(12), 1 + rng.Below(31), rng.Below(24), rng.Below(60), rng.Below(60), rng.Below(1000)}
	}
	all := dates(p)
	return all[rng.Below(len(all))]
}

func numbers() []jsonv.Value {
	var out []jsonv.Value
	for _, t := range []codegen.Type{{Kind: codegen.Int}, {Kind: codegen.Float}} {
		for _, v := range recording.TrapValues(t) {
			if v.Kind() == jsonv.Number {
				out = append(out, v)
			}
		}
	}
	return out
}

func pick(all []jsonv.Value, rng *recording.Rng) jsonv.Value { return all[rng.Below(len(all))] }

func randomLeaf(leaf jsonv.Value, rng *recording.Rng, depth int) jsonv.Value {
	if rng.Below(12) == 0 {
		return jsonv.NullValue()
	}
	str := codegen.Type{Kind: codegen.Str}
	switch leaf.Kind() {
	case jsonv.String:
		s := leaf.Str()
		if depth < maxDepth {
			if inner, ok := randomVariant(s, rng, depth+1); ok {
				return jsonv.StringValue(inner)
			}
		}
		switch {
		case looksLikeDate(s) && rng.Below(5) != 0:
			return jsonv.StringValue(randomDate(s, rng))
		case rng.Below(2) == 0:
			return pick(recording.TrapValues(str), rng)
		}
		return recording.RandomValue(str, rng)
	case jsonv.Number:
		v := recording.RandomValue(codegen.Type{Kind: codegen.Float}, rng)
		if v.Kind() == jsonv.Number && rng.Below(2) == 0 {
			return v
		}
		return pick(numbers(), rng)
	case jsonv.Bool:
		return jsonv.BoolValue(rng.Below(2) == 0)
	}
	return recording.RandomValue(codegen.Type{Kind: codegen.JSON}, rng)
}

// randomVariant changes one or two leaves of the JSON a string holds.
func randomVariant(s string, rng *recording.Rng, depth int) (string, bool) {
	c, v, ok := decode(s)
	if !ok {
		return "", false
	}
	var paths []path
	leaves(v, nil, &paths)
	if len(paths) == 0 {
		return "", false
	}
	for n := 1 + rng.Below(2); n > 0; n-- {
		at := paths[rng.Below(len(paths))]
		if old, ok := getAt(v, at); ok {
			v = setAt(v, at, randomLeaf(old, rng, depth))
		}
	}
	return encode(v, c), true
}

// variants is a round's cases made from what the recording holds: for each function with an
// argument that decodes, up to count recorded calls with that argument changed. The salt makes
// the choices, so the same salt gives the same cases; seeds are the recorded cases.
func variants(seeds []core.Case, count int, salt uint64) []core.Case {
	if count <= 0 {
		return nil
	}
	type slot struct {
		seed core.Case
		at   int
	}
	slots := map[string][]slot{}
	for _, c := range seeds {
		for i, a := range c.Args {
			if a.Kind() == jsonv.String {
				if _, _, ok := decode(a.Str()); ok {
					slots[c.Fn] = append(slots[c.Fn], slot{c, i})
				}
			}
		}
	}
	names := make([]string, 0, len(slots))
	for name := range slots {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []core.Case
	for _, name := range names {
		list := slots[name]
		h := uint64(0xA0761D6478BD642F)
		for i := 0; i < len(name); i++ {
			h = (h ^ uint64(name[i])) * 0x100000001B3
		}
		rng := recording.NewRng(h ^ salt)
		seen := map[string]bool{}
		made := 0
		for attempts := 0; made < count && attempts < count*4; attempts++ {
			s := list[rng.Below(len(list))]
			orig := s.seed.Args[s.at].Str()
			text, ok := randomVariant(orig, rng, 0)
			if !ok || text == orig {
				continue
			}
			args := append([]jsonv.Value{}, s.seed.Args...)
			args[s.at] = jsonv.StringValue(text)
			c := core.Case{Fn: s.seed.Fn, Args: args, Kwargs: s.seed.Kwargs}
			if c.Kwargs != nil && len(c.Kwargs.Members()) == 0 {
				c.Kwargs = nil
			}
			key := caseID(c)
			if !seen[key] {
				seen[key] = true
				out = append(out, c)
				made++
			}
		}
	}
	return out
}
