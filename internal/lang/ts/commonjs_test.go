package ts

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
)

func TestReadsEveryCommonCommonJSForm(t *testing.T) {
	const whole = " (whole)"
	for source, want := range map[string][]string{
		"function slug(s) { return s }\nmodule.exports = slug;\n":                                    {"default" + whole},
		"module.exports = function (s) { return s }\n":                                               {"default" + whole},
		"module.exports = (s) => s\n":                                                                {"default" + whole},
		"exports.two = function (s) { return s }\nexports.three = (s) => s\n":                        {"two", "three"},
		"module.exports.x = (s) => s\n":                                                              {"x"},
		"exports[\"y\"] = (s) => s\n":                                                                {"y"},
		"module.exports = { a: (s) => s, b(s) { return s }, 'c': function (s) { return s } }\n":      {"a", "b", "c"},
		"function slug(s) { return s }\nexports = module.exports = slug\nexports.other = (s) => s\n": {"default" + whole, "other"},
		"function slug(s) { return s }\nexports.default = slug\n":                                    {"default"},
		"function which(s) { return s }\nconst sync = (s) => s\nwhich.sync = sync\nmodule.exports = which\nwhich.other = (s) => s\nwhich.prototype = {}\n": {"default" + whole, "sync", "other"},
		"const a = (s) => s\nconst api = { a, b(s) { return s } }\napi.c = (s) => s\nmodule.exports = api\n":                                               {"a", "b", "c"},
		"const env = (s) => s\nmodule.exports = env\nmodule.exports.default = env\n":                                                                       {"default" + whole},
		"const f = (s) => s\nmodule.exports = Object.assign(f, { g: f })\n":                                                                                nil,
		"exports.a = (s) => s\nexports.a = (s) => s + 1\n":                                                                                                 {"a"},
		"exports.gone = (s) => s\nmodule.exports = (s) => s\n":                                                                                             {"default" + whole},
		"exports.gone = (s) => s\nmodule.exports = make((s) => s)\n":                                                                                       nil,
		"module.exports = (s) => s\nexports.lost = (s) => s\nmodule.exports.kept = (s) => s\n":                                                             {"default" + whole, "kept"},
		"module.exports = (s) => s\nexports = module.exports\nexports.back = (s) => s\n":                                                                   {"default" + whole, "back"},
		"module.exports = {}\nmodule.exports = exports\nexports.a = (s) => s\n":                                                                            {"a"},
		"exports = exports\nexports.a = (s) => s\n":                                                                                                        {"a"},
		"module.exports = Object.assign(exports, {})\nexports.a = (s) => s\n":                                                                              {"a"},
		"exports.a = (s) => s\nmodule.exports = Object.assign(exports, { b: 1 })\n":                                                                        {"a"},
		"const lib = require('lib')\nmodule.exports = lib\nexports.n = 1\n":                                                                                nil,
		"module.exports = { get a() { return 1 }, ...rest, b: 1 }\n":                                                                                       nil,
		// Not an export of this module, and not one made when it loads.
		"foo.exports = (s) => s\n":                        nil,
		"function init() { exports.a = (s) => s }\n":      nil,
		"exports.a ||= (s) => s\n":                        nil,
		"const f = (s) => s\nmodule.exports = { [k]: f }": nil,
	} {
		var got []string
		for _, f := range ExportedFunctions("a.js", source) {
			name := f.Name
			if f.WholeModule {
				name += whole
			}
			got = append(got, name)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s got %v, want %v", source, got, want)
		}
	}
}

func TestTheLastWriteToACommonJSNameIsTheOneRead(t *testing.T) {
	for source, arity := range map[string]int{
		"const api = {}\napi.f = () => 1\nmodule.exports = api\nmodule.exports.f = (a, b) => a\n": 2,
		"const api = {}\nmodule.exports = api\nmodule.exports.f = (a, b) => a\napi.f = () => 1\n": 0,
	} {
		found := ExportedFunctions("a.js", source)
		if len(found) != 1 || len(found[0].Params) != arity {
			t.Errorf("%s: %+v", source, found)
		}
	}
}

func TestACommonJSFunctionKeepsItsTypesAndOneThatUsesThisStays(t *testing.T) {
	found := ExportedFunctions("a.js",
		"/** @param {string} s\n * @returns {number} */\nexports.size = function (s) { return s.length }\n"+
			"module.exports.of = {}\n"+
			"exports.own = function () { return this.size('a') }\n"+
			"exports.inner = function (s) { return [s].map(function () { return this }) }\n"+
			"function Old(x) { this.x = x }\nexports.Old = Old\n")
	by := map[string]lang.Fn{}
	for _, f := range found {
		by[f.Name] = f
	}
	size := by["size"]
	if len(size.Params) != 1 || size.Params[0].TSType != "string" || size.Returns != "number" || size.Line != 3 {
		t.Errorf("size %+v", size)
	}
	for _, name := range []string{"own", "Old"} {
		if !strings.Contains(by[name].Blocker, "`this`") {
			t.Errorf("%s crosses: %+v", name, by[name])
		}
	}
	if by["inner"].Blocker != "" {
		t.Errorf("inner stays: %s", by["inner"].Blocker)
	}
}

func TestAComputedClassKeyReadsTheReceiverOfTheFunctionAroundIt(t *testing.T) {
	for source, blocked := range map[string]bool{
		"exports.pick = function () { class C { [this.key]() {} } return new C() }\n":                 true,
		"exports.pick = function () { class C { get() { return this.key } } return new C().get() }\n": false,
		"exports.pick = () => this.key\n":                                                                     true,
		"module.exports = { pick(s) { return this.other(s) }, other(s) { return s } }\n":                      true,
		"module.exports = { pick(s) { return [s].map((x) => this.other(x)) }, other(s) { return s } }\n":      true,
		"module.exports = { pick(s) { return { get: function () { return this } } }, other(s) { return s } }": false,
	} {
		found := ExportedFunctions("a.js", source)
		if len(found) == 0 || strings.Contains(found[0].Blocker, "uses `this`") != blocked {
			t.Errorf("%s: %+v", source, found)
		}
	}
}

func TestAMethodIsReadWithoutTheNameBeforeIt(t *testing.T) {
	found := ExportedFunctions("a.js", "module.exports = {\n  /** @param {string} s @returns {string} */\n  s(s) { return s.trim() },\n  async load(s) { return s },\n  *each(s) { yield s },\n}\n")
	if len(found) != 3 {
		t.Fatalf("%+v", found)
	}
	// `s(s)` is not a call of the parameter.
	if found[0].Blocker != "" || found[0].Params[0].TSType != "string" || found[0].Line != 3 {
		t.Errorf("s: %+v", found[0])
	}
	if !found[1].IsAsync || !found[2].IsGenerator {
		t.Errorf("%+v", found[1:])
	}
}

func TestAnExportWhoseNameIsNoIdentifierStays(t *testing.T) {
	found := ExportedFunctions("a.js", "module.exports = { 'a-b': (s) => s, delete: (s) => s, 1: (s) => s }\n")
	if len(found) != 3 || found[0].Blocker != NotAName || found[1].Blocker != "" || found[2].Blocker != NotAName {
		t.Errorf("%+v", found)
	}
}

func TestTheNameBehindACommonJSExport(t *testing.T) {
	const named = "function slug(s) { return s }\nconst size = (s) => s.length\nmodule.exports = slug\nmodule.exports.size = size\nmodule.exports.up = (s) => s\n"
	for exported, want := range map[string]string{"default": "slug", "size": "size"} {
		if local, found, err := CommonJSBinding("a.js", named, exported); local != want || !found || err != nil {
			t.Errorf("%s: %q %v %v", exported, local, found, err)
		}
	}
	if _, found, err := CommonJSBinding("a.js", named, "up"); !found || err == nil || !strings.Contains(err.Error(), "straight to `exports.up`") {
		t.Errorf("up: %v %v", found, err)
	}
	if _, found, err := CommonJSBinding("a.js", "module.exports = (s) => s\n", "default"); !found || err == nil || !strings.Contains(err.Error(), "write `module.exports = name`") {
		t.Errorf("module.exports: %v %v", found, err)
	}
	if _, found, _ := CommonJSBinding("a.js", named, "gone"); found {
		t.Error("an export the file does not have is found")
	}
	got := fmt.Sprint(ExportLocals("a.mjs", "export function a() {}\nfunction b() {}\nexport { b, b as c }\nexport default b\nexport { x } from './x'\n"))
	if want := "[{a a} {b b} {c b} {default b}]"; got != want {
		t.Errorf("locals %s, want %s", got, want)
	}
}
