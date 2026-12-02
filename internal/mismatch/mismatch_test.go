package mismatch

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/jsonv"
)

func j(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return v
}

var exact = Options{}

func TestANestedValueNamesItsPathAndTheCharacter(t *testing.T) {
	at := LocateValue(
		j(t, `{"ok":{"items":[{"name":"abc"},{"name":"abcdef"}]}}`),
		j(t, `{"ok":{"items":[{"name":"abc"},{"name":"abXdef"}]}}`), exact)
	if at.Channel != "return" || at.PathText() != "$.items[1].name" || at.Kind != "value" {
		t.Fatalf("%+v", at)
	}
	if *at.Offset != (Offset{Char: 2, Byte: 2}) || *at.Column != 3 {
		t.Fatalf("offset %+v column %d", at.Offset, *at.Column)
	}
	if at.Context.Expected != "ab⟨c⟩def" || at.Context.Actual != "ab⟨X⟩def" {
		t.Fatalf("%+v", at.Context)
	}
}

func TestUnequalArraysAndKeys(t *testing.T) {
	at := LocateIn(j(t, `[1,2,3]`), j(t, `[1,2]`), exact)
	if at.Kind != "length" || at.PathText() != "$" || *at.ExpectedLen != 3 || *at.ActualLen != 2 {
		t.Fatalf("%+v", at)
	}
	at = LocateIn(j(t, `{"a":1,"b":2}`), j(t, `{"a":1}`), exact)
	if at.Kind != "missing key" || at.PathText() != "$.b" {
		t.Fatalf("%+v", at)
	}
	at = LocateIn(j(t, `{"a":1}`), j(t, `{"a":1,"my key":2}`), exact)
	if at.Kind != "extra key" || at.PathText() != `$["my key"]` {
		t.Fatalf("%+v", at)
	}
	at = LocateIn(j(t, `{"a":1}`), j(t, `{"a":"1"}`), exact)
	if at.Kind != "type" || at.ExpectedType != "number" || at.ActualType != "string" {
		t.Fatalf("%+v", at)
	}
}

func TestKeysInAnotherOrder(t *testing.T) {
	at := LocateIn(j(t, `{"b":1,"a":2}`), j(t, `{"a":2,"b":1}`), exact)
	if at.Kind != "key order" || at.PathText() != "$" || at.Context.Expected != `["b", "a"]` {
		t.Fatalf("%+v", at)
	}
	if !Same(j(t, `{"b":1,"a":2}`), j(t, `{"a":2,"b":1}`), Options{IgnoreKeyOrder: true}) {
		t.Fatal("ignore key order")
	}
}

func TestAnErrorAgainstAValueIsReturnVsThrow(t *testing.T) {
	at := LocateValue(j(t, `{"error":"boom"}`), j(t, `{"ok":3}`), exact)
	if at.Channel != "return vs throw" || at.Kind != "type" || at.ExpectedType != "throw" {
		t.Fatalf("%+v", at)
	}
	at = LocateValue(j(t, `{"error":"ValueError: bad x"}`), j(t, `{"error":"ValueError: bad y"}`), exact)
	if at.Channel != "throw" || at.Kind != "value" {
		t.Fatalf("%+v", at)
	}
	at = LocateValue(j(t, `{"error":"ValueError: x"}`), j(t, `{"error":"TypeError: x"}`), exact)
	if at.Channel != "throw" || at.Kind != "error class" || at.Context.Expected != "ValueError" {
		t.Fatalf("%+v", at)
	}
	at = LocateValue(j(t, `{"error":"x","error_type":"RangeError"}`), j(t, `{"error":"x","error_type":"Error"}`), exact)
	if at.Kind != "error class" || at.Context.Actual != "Error" {
		t.Fatalf("%+v", at)
	}
	at = LocateValue(j(t, `{"ok":1}`), j(t, `{"missing":true}`), exact)
	if at.Kind != "no response" {
		t.Fatalf("%+v", at)
	}
}

func TestEffectsAreLocatedWhenTheResultAgrees(t *testing.T) {
	at := LocateValue(j(t, `{"ok":null,"args_after":[[1,2]]}`), j(t, `{"ok":null,"args_after":[[2,1]]}`), exact)
	if at.Channel != "arguments after the call" || at.PathText() != "$[0][0]" {
		t.Fatalf("%+v", at)
	}
	at = LocateValue(j(t, `{"ok":"HI","stdout":"hi\n"}`), j(t, `{"ok":"HI","stdout":""}`), exact)
	if at.Channel != "stdout" || at.Kind != "value" {
		t.Fatalf("%+v", at)
	}
	// A result that differs is named first, whatever else differs.
	at = LocateValue(j(t, `{"ok":1,"stdout":"x"}`), j(t, `{"ok":2,"stdout":""}`), exact)
	if at.Channel != "return" {
		t.Fatalf("%+v", at)
	}
}

func TestUnicodeOffsetsCountCharsAndBytes(t *testing.T) {
	at := LocateIn(jsonv.StringValue("héllo wörld"), jsonv.StringValue("héllo wørld"), exact)
	if *at.Offset != (Offset{Char: 7, Byte: 8}) {
		t.Fatalf("%+v", at.Offset)
	}
	if at.Context.Expected != "héllo w⟨ö⟩rld" || at.Context.Actual != "héllo w⟨ø⟩rld" {
		t.Fatalf("%+v", at.Context)
	}
	at = LocateIn(jsonv.StringValue("ab"), jsonv.StringValue("abc"), exact)
	if at.Context.Expected != "ab⟨⟩" {
		t.Fatalf("%+v", at.Context)
	}
	long := strings.Repeat("x", 40)
	at = LocateIn(jsonv.StringValue(long+"a"+long), jsonv.StringValue(long+"b"+long), exact)
	c := at.Context.Expected
	if !strings.HasPrefix(c, "…") || !strings.HasSuffix(c, "…") || utf8.RuneCountInString(c) != 2*contextChars+5 {
		t.Fatalf("%q", c)
	}
}

func TestTheSameBugAtOtherIndicesIsOneGroup(t *testing.T) {
	var ms []Located
	for i := 0; i < 4; i++ {
		items := []string{`"a"`, `"a"`, `"a"`, `"a"`, `"a"`}
		wrong := append([]string(nil), items...)
		wrong[i], items[i] = `"b"`, `"c"`
		e := j(t, `{"ok":[`+strings.Join(items, ",")+`]}`)
		a := j(t, `{"ok":[`+strings.Join(wrong, ",")+`]}`)
		ms = append(ms, Located{Fn: "f", At: LocateValue(e, a, exact)})
	}
	ms = append(ms, Located{Fn: "g", At: LocateValue(j(t, `{"ok":1}`), j(t, `{"ok":2}`), exact)})
	groups := Groups(ms)
	if len(groups) != 2 || groups[0].Cases != 4 || *groups[0].Path != "$[]" {
		t.Fatalf("%+v", groups)
	}
	if groups[0].Label() != "f: return $[] (value)" || len(groups[0].ID) != 8 || groups[1].Label() != "g: return $ (value)" || groups[0].ID == groups[1].ID {
		t.Fatalf("%+v", groups)
	}
	if again := Groups(ms); again[0].ID != groups[0].ID {
		t.Fatal("an id is not stable")
	}
}

func TestARedactedMismatchKeepsItsShapeOnly(t *testing.T) {
	e, a := j(t, `{"ok":{"name":"Ada"}}`), j(t, `{"ok":{"name":"Bob"}}`)
	args := j(t, `["secret input"]`)
	r := RedactMismatch("f", args, e, a, LocateValue(e, a, exact))
	text := r.String()
	for _, v := range []string{"secret", "Ada", "Bob"} {
		if strings.Contains(text, v) {
			t.Fatalf("%s holds %s", text, v)
		}
	}
	at, _ := r.Get("at")
	if p, _ := at.Get("path"); p.Str() != "$.name" {
		t.Fatal(text)
	}
	if c, _ := r.Get("case"); c.Str() != Hash(args) {
		t.Fatal(text)
	}
	if _, ok := r.Get("expected_hash"); !ok {
		t.Fatal(text)
	}
	n := RedactMismatch("f", j(t, `[1]`), j(t, `{"ok":1}`), j(t, `{"ok":2}`), LocateValue(j(t, `{"ok":1}`), j(t, `{"ok":2}`), exact))
	if _, ok := n.Get("expected_hash"); ok {
		t.Fatalf("a number is hashed: %s", n)
	}
	if Hash(j(t, `{"a":1,"b":2}`)) != Hash(j(t, `{"b":2,"a":1}`)) {
		t.Fatal("the hash depends on key order")
	}
}

func TestARedactedPathHidesTheKeysThatHoldData(t *testing.T) {
	e := j(t, `{"ok":{"alice@example.com":1,"rows":[{"id":1}]}}`)
	a := j(t, `{"ok":{"alice@example.com":2,"rows":[{"id":1}]}}`)
	r := RedactMismatch("balances", j(t, `[]`), e, a, LocateValue(e, a, exact))
	if strings.Contains(r.String(), "alice") {
		t.Fatal(r)
	}
	e, a = j(t, `{"ok":{"rows":[{"a b":1}]}}`), j(t, `{"ok":{"rows":[{"a b":2}]}}`)
	at := LocateValue(e, a, exact)
	path := RedactPath(at.PathText())
	if !strings.HasPrefix(path, `$.rows[0]["#`) || strings.Contains(path, "a b") {
		t.Fatal(path)
	}
}

func TestFirstDifferenceNamesTheCharAndByteWhereTextsPart(t *testing.T) {
	for _, c := range []struct {
		e, a       string
		char, byte int
	}{
		{"hello", "hello", 5, 5}, {"", "", 0, 0}, {"héllo", "héllo", 5, 6}, {"héllo", "hèllo", 1, 1},
		{"héllo", "héXlo", 2, 3}, {"abc", "xbc", 0, 0}, {"ab", "abc", 2, 2}, {"abc", "ab", 2, 2},
		{"hé", "héllo", 2, 3}, {"héllo", "hé", 2, 3},
	} {
		if ch, b := firstDifference(c.e, c.a); ch != c.char || b != c.byte {
			t.Errorf("firstDifference(%q, %q) = %d, %d, want %d, %d", c.e, c.a, ch, b, c.char, c.byte)
		}
	}
}

func TestKeyPathQuotesKeysThatAreNotPlain(t *testing.T) {
	for key, want := range map[string]string{"name": "$.name", "_x": "$._x", "$ref": "$.$ref", "1x": `$["1x"]`, "a b": `$["a b"]`, "": `$[""]`, `a"b`: `$["a\"b"]`} {
		if got := keyPath("$", key); got != want {
			t.Errorf("keyPath(%q) = %s, want %s", key, got, want)
		}
	}
	if got := keyPath("$.items[0]", "name"); got != "$.items[0].name" {
		t.Error(got)
	}
}

func TestWithoutIndicesDropsIndicesButKeepsQuotedKeys(t *testing.T) {
	for path, want := range map[string]string{
		"$.items[2].name": "$.items[].name", "$[0].a[12]": "$[].a[]", "$.a": "$.a",
		`$["a[3]"]`: `$["a[3]"]`, `$["a[3]"].b[1]`: `$["a[3]"].b[]`, `$["a\"[7]"][0]`: `$["a\"[7]"][]`,
	} {
		if got := WithoutIndices(path); got != want {
			t.Errorf("WithoutIndices(%s) = %s, want %s", path, got, want)
		}
	}
}

// The float tolerance (rust-anything's tolerance.rs): numbers within the share of the larger
// magnitude, everything else exact, and 3 against 3.0 never passes on tolerance alone.
func TestFloatTolerance(t *testing.T) {
	tol := Options{FloatTolerance: 1e-9}
	for _, c := range []struct {
		e, a string
		same bool
	}{
		{`0.30000000000000004`, `0.3`, true},
		{`[1.0000000001, 2.5]`, `[1.0, 2.5]`, true},
		{`1.1`, `1.2`, false},
		{`1e-12`, `2e-12`, true}, // absolute below 1
		{`3`, `4`, false},
		{`"a"`, `"b"`, false},
		{`{"x":0.1}`, `{"x":0.10000000000000002}`, true},
		{`{"x":0.1,"y":1}`, `{"y":1,"x":0.1}`, false},
		{`{"$num":"NaN"}`, `{"$num":"NaN"}`, true},
	} {
		if got := Same(j(t, c.e), j(t, c.a), tol); got != c.same {
			t.Errorf("Same(%s, %s) = %v", c.e, c.a, got)
		}
	}
	if Same(j(t, `0.30000000000000004`), j(t, `0.3`), exact) {
		t.Error("exact comparison forgave a float")
	}
	for _, bad := range []float64{-1, 1, 2} {
		if CheckTolerance(bad) == nil {
			t.Errorf("tolerance %v accepted", bad)
		}
	}
}

// A class scenario is located at the step where it first differs: rust-anything's
// `an_error_against_a_value_is_return_vs_throw`, its scenario half, and what Go adds to it.
func TestAScenarioIsLocatedAtTheCallWhereItDiffers(t *testing.T) {
	var o Options
	at := LocateValue(j(t, `[{"ok":true},{"ok":1},{"ok":2}]`), j(t, `[{"ok":true},{"ok":1},{"ok":5}]`), o)
	if at.Channel != "call 2" || at.PathText() != "$" || at.Kind != "value" {
		t.Fatalf("%+v", at)
	}
	// A constructor that accepts what the original rejects differs at call 0.
	at = LocateValue(j(t, `[{"error":"ValueError: capacity must be at least 1"}]`), j(t, `[{"ok":true},{"ok":1}]`), o)
	if at.Channel != "call 0" || at.Kind != "type" || at.ExpectedType != "throw" || at.ActualType != "return" {
		t.Fatalf("%+v", at)
	}
	// Two errors of another text come second to a step whose value differs.
	at = LocateValue(j(t, `[{"ok":true},{"error":"E: a"},{"ok":"x"}]`), j(t, `[{"ok":true},{"error":"E: b"},{"ok":"y"}]`), Options{Messages: true})
	if at.Channel != "call 2" || at.Context == nil {
		t.Fatalf("%+v", at)
	}
	// Agreeing steps, but fewer of them.
	at = LocateValue(j(t, `[{"ok":true},{"ok":1}]`), j(t, `[{"ok":true}]`), o)
	if at.Channel != "call 1" || at.Kind != "length" || *at.ExpectedLen != 2 || *at.ActualLen != 1 {
		t.Fatalf("%+v", at)
	}
	// The class is not in the port.
	at = LocateSteps(j(t, `[{"ok":true}]`), j(t, `{"missing":true}`), o, nil)
	if at.Channel != "call 0" || at.Kind != "no response" {
		t.Fatalf("%+v", at)
	}
	// The same wrong step in two scenarios is one difference.
	g := Groups([]Located{{Fn: "Stack", At: at}, {Fn: "Stack", At: at}})
	if len(g) != 1 || g[0].Cases != 2 || g[0].Label() != "Stack: call 0 (no response)" {
		t.Fatalf("%+v", g)
	}
}

// A {"$float": ...} marker is a float under a tolerance, on either side and inside containers;
// without a tolerance, and against an int of the same value, it stays exact.
func TestToleranceReadsFloatMarkers(t *testing.T) {
	parse := func(s string) jsonv.Value {
		v, err := jsonv.Parse([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	tol := Options{FloatTolerance: 1e-9}
	for _, c := range []struct {
		e, a string
		o    Options
		same bool
	}{
		{`{"$float":"3.0"}`, `3.0000000000000004`, tol, true},
		{`3.0000000000000004`, `{"$float":"3.0"}`, tol, true},
		{`[{"$float":"1e300"}]`, `[{"$float":"1.0000000001e300"}]`, tol, true},
		{`{"x":{"$float":"2.0"}}`, `{"x":2.0000000000000004}`, tol, true},
		{`{"$float":"3.0"}`, `3.0000000000000004`, Options{}, false},
		{`{"$float":"3.0"}`, `3`, tol, false},
		{`3`, `{"$float":"3.0"}`, tol, false},
		{`{"$float":"3.0"}`, `3.1`, tol, false},
		{`{"$float":"3.0"}`, `"3.0"`, tol, false},
		{`{"$float":"x"}`, `1.5`, tol, false},
	} {
		if got := Same(parse(c.e), parse(c.a), c.o); got != c.same {
			t.Errorf("Same(%s, %s, %+v) = %v", c.e, c.a, c.o, got)
		}
	}
}
