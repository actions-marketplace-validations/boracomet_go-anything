package ts

import "testing"

func TestMapsJSDocTypes(t *testing.T) {
	ts := func(in string) (string, bool) {
		out, _, ok := ToTS(in)
		return out, ok
	}
	for in, want := range map[string]string{
		"string": "string", "Array.<String>": "Array<string>", "?number": "(number) | null",
		"string|undefined": "string|undefined", "Object.<string, number>": "Record<string, number>",
		"{a: string, b: number}": "{a: string, b: number}", "...string": "(string)[]", "*": "unknown",
	} {
		if got, ok := ts(in); !ok || got != want {
			t.Errorf("ToTS(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	if got, opt, ok := ToTS("number="); !ok || got != "number" || !opt {
		t.Errorf("number= -> %q %v %v", got, opt, ok)
	}
	if _, ok := ts("function(string): number"); ok {
		t.Error("a function type has no mapping")
	}
	if _, ok := ts("not a } type"); ok {
		t.Error("text that is not a type has no mapping")
	}
}

func TestReadsParamAndReturnTags(t *testing.T) {
	doc := parseDoc("\n * Splits a line.\n * @param {string} source - the text\n * @param {string} [delimiter=\",\"]\n" +
		"* @param {Object} opts\n * @param {boolean} opts.trim\n * @param {number} [opts.limit]\n" +
		"* @returns {string[]}\n ")
	if p := doc.Param("source"); p == nil || p.TSType != "string" || p.Optional {
		t.Errorf("source %+v", p)
	}
	if p := doc.Param("delimiter"); p == nil || !p.Optional {
		t.Errorf("delimiter %+v", p)
	}
	if p := doc.Param("opts"); p == nil || p.TSType != "{ trim: boolean; limit?: number }" {
		t.Errorf("opts %+v", p)
	}
	if !doc.HasReturns || doc.Returns != "string[]" {
		t.Errorf("returns %q", doc.Returns)
	}
}
