package fuzz

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

func parse(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func call(t *testing.T, fn, args string) core.Case {
	t.Helper()
	return core.Case{Fn: fn, Args: parse(t, args).Items()}
}

// The original and the port are different runtimes: the same value comes back with its keys in a
// different order, or as `1` for `1.0`, and a case must still be the same case.
func TestACaseKeyIgnoresObjectKeyOrderAndNumberSpelling(t *testing.T) {
	left := call(t, "f", `[{"a": 1, "b": [2, {"c": 3, "d": 4}]}]`)
	right := call(t, "f", `[{"b": [2, {"d": 4, "c": 3}], "a": 1.0}]`)
	if caseID(left) != caseID(right) {
		t.Errorf("%s != %s", caseID(left), caseID(right))
	}
}

// Calls with different argument styles are different calls: kwargs stay apart from positional
// arguments, and empty kwargs are none.
func TestKwargsCasesWithIdenticalPositionalArgsHaveDistinctKeys(t *testing.T) {
	with := func(kw string) core.Case {
		c := call(t, "f", `[1]`)
		if kw != "" {
			v := parse(t, kw)
			c.Kwargs = &v
		}
		return c
	}
	first, second, empty, absent := with(`{"c": 2}`), with(`{"c": 3}`), with(`{}`), with("")
	positional := call(t, "f", `[1, {"c": 2}]`)
	if caseID(first) == caseID(second) || caseID(first) == caseID(positional) || caseID(first) == caseID(absent) {
		t.Error("calls with different keyword arguments share a key")
	}
	if caseID(empty) != caseID(absent) {
		t.Error("empty kwargs and none are one call")
	}
}

func TestSplitCommand(t *testing.T) {
	for in, want := range map[string][]string{
		`node gen.mjs`:                {"node", "gen.mjs"},
		`  python3   "my gen.py" -x `: {"python3", "my gen.py", "-x"},
		`echo 'a b' c\ d`:             {"echo", "a b", "c d"},
		`x ""`:                        {"x", ""},
		``:                            nil,
	} {
		got, err := SplitCommand(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q, %v (want %q)", in, got, err, want)
		}
	}
	if _, err := SplitCommand(`echo "open`); err == nil {
		t.Error("an unclosed quote is accepted")
	}
}

const payload = "eyJhdCI6IjIwMjYtMTEtMjVUMTA6MDA6MDBaIn0"

func innerAt(t *testing.T, text string) string {
	t.Helper()
	_, v, ok := decode(text)
	if !ok {
		t.Fatalf("%q does not decode", text)
	}
	at, _ := v.Get("at")
	return at.Str()
}

func TestBase64AndBase64URLJSONDecodeAndEncodeBackTheSameWay(t *testing.T) {
	c, v, ok := decode(payload)
	if !ok || c != (codec{base64: true, url: true, pad: false}) || v.String() != `{"at":"2026-11-25T10:00:00Z"}` {
		t.Fatalf("%+v %s %v", c, v, ok)
	}
	if encode(v, c) != payload {
		t.Errorf("encode: %s", encode(v, c))
	}
	padded := "eyJhIjpbMSwyXX0="
	c, v, ok = decode(padded)
	if !ok || c != (codec{base64: true, url: false, pad: true}) || encode(v, c) != padded {
		t.Errorf("%+v %v", c, ok)
	}
	if c, _, ok := decode(`{"a": 1}`); !ok || c.base64 {
		t.Error("plain JSON")
	}
	for _, plain := range []string{"", "abc", "hello", "abcd", "null", "42", `"x"`, "{not json", "ünï"} {
		if _, _, ok := decode(plain); ok {
			t.Errorf("%q decoded", plain)
		}
	}
}

// Fresh inputs from a salt: another valid payload, the same one for the same salt.
func TestSaltsGiveOtherValidPayloadsAndReplay(t *testing.T) {
	seed := call(t, "payloadDate", `["`+payload+`"]`)
	one := variants([]core.Case{seed}, 50, 7)
	if !reflect.DeepEqual(one, variants([]core.Case{seed}, 50, 7)) {
		t.Error("the same salt gave other cases")
	}
	if reflect.DeepEqual(one, variants([]core.Case{seed}, 50, 8)) {
		t.Error("two salts gave the same cases")
	}
	if len(one) < 25 {
		t.Errorf("%d cases of 50", len(one))
	}
	dates := map[string]bool{}
	for _, c := range one {
		if c.Fn != "payloadDate" || c.OK != nil || len(c.Args) != 1 {
			t.Fatalf("%+v", c)
		}
		if _, _, ok := decode(c.Args[0].Str()); !ok {
			t.Fatalf("%q is no payload", c.Args[0].Str())
		}
		dates[innerAt(t, c.Args[0].Str())] = true
	}
	if len(dates) < 5 {
		t.Errorf("only %d different dates in 50 cases", len(dates))
	}
	if len(variants([]core.Case{call(t, "f", `["plain"]`)}, 50, 7)) != 0 || len(variants([]core.Case{seed}, 0, 7)) != 0 {
		t.Error("a plain string, or a count of 0, made cases")
	}
}

func TestAPayloadsDateIsVariedAndNestedPayloadsChangeToo(t *testing.T) {
	seen := map[string]bool{}
	seed := call(t, "payloadDate", `["`+payload+`"]`)
	for salt := uint64(0x100); salt < 0x100+40; salt++ {
		for _, c := range variants([]core.Case{seed}, 50, salt) {
			seen[innerAt(t, c.Args[0].Str())] = true
		}
	}
	for _, shape := range []string{"2026-11-25T10:00:00+05:30", "2026-11-25", "Wed, 25 Nov 2026 10:00:00 GMT"} {
		if !seen[shape] {
			t.Errorf("%q was never made, of %d dates", shape, len(seen))
		}
	}
	// A payload inside a payload, with a number and a boolean.
	inner := b64Encode([]byte(`{"n":5}`), false, true)
	outer := jsonv.ObjectValue(
		jsonv.Member{Key: "name", Value: jsonv.StringValue("x")},
		jsonv.Member{Key: "token", Value: jsonv.StringValue(inner)},
		jsonv.Member{Key: "on", Value: jsonv.BoolValue(true)}).String()
	nested := call(t, "f", `[1]`)
	nested.Args = append(nested.Args, jsonv.StringValue(outer))
	var flipped, deep bool
	for salt := uint64(0x100); salt < 0x100+60; salt++ {
		for _, c := range variants([]core.Case{nested}, 100, salt) {
			if c.Args[0].String() != "1" {
				t.Fatal("another argument changed")
			}
			_, v, ok := decode(c.Args[1].Str())
			if !ok {
				t.Fatal("not a payload")
			}
			on, _ := v.Get("on")
			flipped = flipped || (on.Kind() == jsonv.Bool && !on.Bool())
			tok, _ := v.Get("token")
			if tok.Kind() == jsonv.String && tok.Str() != inner {
				if _, _, ok := decode(tok.Str()); ok {
					deep = true
				}
			}
		}
	}
	if !flipped || !deep {
		t.Errorf("the boolean flipped: %v, the inner payload changed and still decodes: %v", flipped, deep)
	}
}

func TestFreshInputsComeFromTheSaltAndAreOthersThanTheRecordedOnes(t *testing.T) {
	m := &core.Manifest{Language: core.LangPython, Exports: []core.Export{
		{Name: "f", Params: []core.Param{{Name: "s", TSType: "string"}, {Name: "n", TSType: "int"}}},
	}}
	a, b := recording.Fresh(m, 50, 0x100), recording.Fresh(m, 50, 0x100)
	if len(a) == 0 || !reflect.DeepEqual(a, b) {
		t.Fatal("the same salt gave other inputs")
	}
	if reflect.DeepEqual(a, recording.Fresh(m, 50, 0x20000)) {
		t.Error("two salts gave the same inputs")
	}
}

// --keep refuses a secret, and appends after the existing lines, with a newline of its own.
func TestAppendKeptRefusesSecretsAndLeavesTheRecordingUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, core.CasesFile)
	original := "{\"fn\":\"ok\",\"args\":[1],\"ok\":2}\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	canary := "example-secret-canary"
	kept := "{\"fn\":\"leak\",\"args\":[],\"ok\":\"" + canary + "\"}\n{\"fn\":\"Vault\",\"args\":[\"" + canary + "\"],\"ok\":1}\n"
	env := []string{"MY_API_TOKEN=" + canary}
	err := appendKept(dir, kept, env)
	if err == nil {
		t.Fatal("a secret was appended")
	}
	for _, want := range []string{"MY_API_TOKEN", "leak", "Vault"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q missing: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), canary) {
		t.Errorf("the secret's value is in the error: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != original {
		t.Errorf("the recording changed: %q", got)
	}
	clean := "{\"fn\":\"add\",\"args\":[1,2],\"ok\":3}\n"
	if err := os.WriteFile(path, []byte(strings.TrimSuffix(original, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := appendKept(dir, clean, env); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != original+clean {
		t.Errorf("appended: %q", got)
	}
	if err := appendKept(dir, "", env); err != nil {
		t.Error(err)
	}
}
