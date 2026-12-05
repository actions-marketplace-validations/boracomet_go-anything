package ts

import (
	"strings"
	"testing"
)

func TestCodeInsideAnInterpolationStaysVisibleAndTheTextAroundItDoesNot(t *testing.T) {
	for _, code := range []string{
		"const f = (x) => `${process.env.HOME}/${x}`",
		"const f = (x) => `${ /* } */ process.env.HOME }/${x}`",
		"const f = (x) => `${ // }\n process.env.HOME }/${x}`",
	} {
		blanked := blank(code)
		if !strings.Contains(blanked, "process.env") {
			t.Errorf("the environment read was blanked: %q", blanked)
		}
	}
	if plain := blank("x = \"process.env {process.env}\"\nf = 'process.env'"); strings.Contains(plain, "process.env") {
		t.Errorf("%q", plain)
	}
	// An interpolation that never closes leaves the rest of the literal blanked.
	if open := blank("const s = `${process.env.HOME\nconst t = 1"); strings.Contains(open, "process.env") {
		t.Errorf("%q", open)
	}
}

func TestATopLevelFunctionIsKeptOnlyForWhatIsNotSeen(t *testing.T) {
	// Standard output and a changed argument are seen by `record`.
	if got := functionReason([]string{"xs"}, "function f(xs){ xs.push(1); console.log(xs); return 1 }"); got != "" {
		t.Errorf("%q", got)
	}
	// Standard error is not captured.
	if got := functionReason([]string{"s"}, "function f(s) { console.error(s); return s }"); !strings.Contains(got, "prints") {
		t.Errorf("%q", got)
	}
	// Methods keep the old rule: `reasonText` is what a class method goes through.
	if got := reasonText([]string{"xs"}, "function f(xs){ xs.push(1); return 1 }"); !strings.Contains(got, "mutates") {
		t.Errorf("%q", got)
	}
	// The environment is still read from this machine.
	if got := functionReason(nil, "function f() { return process.env.HOME }"); got == "" {
		t.Error("process.env is a reason")
	}
	if got := functionReason(nil, "function f() { return Date.now() }"); !strings.Contains(got, "clock") {
		t.Errorf("%q", got)
	}
	if got := functionReason([]string{"x"}, "function f(x) { return Date.now() + x }"); got != "" {
		t.Errorf("a function with a parameter may read the clock: %q", got)
	}
}

func TestMutationSpellings(t *testing.T) {
	for _, c := range []struct{ param, code string }{
		{"a", "function f(a){ a.push(1); return 1 }"},
		{"o", "function f(o){ o.n = 99; return 1 }"},
		{"o", "function f(o){ o.a.b += 1; return 1 }"},
		{"a", "function f(a){ a[0] = 1; return 1 }"},
		{"d", "function f(d){ d.setHours(1); return 1 }"},
		{"a", "function f(a){ delete a.x; return 1 }"},
	} {
		if why := reasonText([]string{c.param}, c.code); !strings.Contains(why, "mutates") {
			t.Errorf("%s: %q", c.code, why)
		}
	}
}

func TestPureCodeHasNoEffect(t *testing.T) {
	for _, c := range []struct{ param, code string }{
		{"a", "function f(a){ const b = [...a]; b.sort(); return b }"},
		{"a", "function f(a){ a = a.slice(); return a.length == 1 }"},
		{"s", "function f(s){ return s.replace('a', 'b') } // console.log(s)"},
	} {
		if why := reasonText([]string{c.param}, c.code); why != "" {
			t.Errorf("%s: %q", c.code, why)
		}
	}
}

func TestPrintsAreFoundButNotLookAlikes(t *testing.T) {
	if reasonText(nil, "function f(){ console.log(1); return 2 }") == "" {
		t.Error("console.log is a print")
	}
	for _, code := range []string{
		"function f(){ return myconsole.log(1) }",
		"function f(){ return a.console.log(1) }",
		"function f(){ return 'console.log(1)' }",
		"function f(){ return 1 } // console.log(1)",
	} {
		if why := reasonText([]string{"x"}, code); why != "" {
			t.Errorf("%s: %q", code, why)
		}
	}
}

func TestValueReturns(t *testing.T) {
	if !hasValueReturn("function f(){ return 1 }") {
		t.Error("return 1")
	}
	if hasValueReturn("function f(){ if (x) { return; } g() }") {
		t.Error("bare return")
	}
	if hasValueReturn("function f(){ g() // return 1\n}") {
		t.Error("return in a comment")
	}
}

func TestARegexLiteralDoesNotOpenACommentOrAString(t *testing.T) {
	for _, code := range []string{
		"function f(s){ const re = /\\/*$/; return s.replace(re, '') + process.env.HOME }",
		"function f(s){ return s.split(/[/*]/).join(process.env.SEP) }",
		"function f(s){ if (/'/.test(s)) return 1; return process.env.HOME }",
		"function f(s){ return typeof s === 'string' && /\\/*/.test(s) ? process.env.A : '' }",
		"function f(x: number | undefined) { return x! / Number(process.env.N) / 2 }",
		"function f(s){ if (!/x/.test(s)) return 1; return process.env.HOME }",
	} {
		if why := reasonText([]string{"s"}, code); !strings.Contains(why, "environment") {
			t.Errorf("%s: %q", code, why)
		}
	}
	if why := reasonText([]string{"a"}, "function f(a){ return a / 2 + 1 / /* process.env.X */ 3 }"); why != "" {
		t.Errorf("%q", why)
	}
	if why := reasonText([]string{"s"}, "function f(s){ return /process.env.X/.test(s) }"); why != "" {
		t.Errorf("%q", why)
	}
}

func TestDeletingFromAnotherNameIsNotAMutation(t *testing.T) {
	for _, code := range []string{
		"function f(a){ const aa = {...a}; delete aa.x; return aa }",
		"function f(a){ const o = {...a}; delete o.a; return o }",
	} {
		if why := reasonText([]string{"a"}, code); why != "" {
			t.Errorf("%s: %q", code, why)
		}
	}
	if why := reasonText([]string{"a"}, "function f(a){ delete a.x; return 1 }"); !strings.Contains(why, "deletes") {
		t.Errorf("%q", why)
	}
}

func TestACalledOrHandedParameterIsAFunction(t *testing.T) {
	if got := calledParam([]string{"plugin"}, "function use(plugin) { return plugin(1); }"); !strings.Contains(got, "calls its parameter `plugin`") {
		t.Errorf("%q", got)
	}
	if got := calledParam([]string{"fn"}, "function f(items, fn) { return items.map(fn) }"); !strings.Contains(got, "hands its parameter `fn`") {
		t.Errorf("%q", got)
	}
	if got := calledParam([]string{"plugin"}, "function plugin(plugin) { return 1 }"); got != "" {
		t.Errorf("a declaration is not a call: %q", got)
	}
	if got := calledParam([]string{"x"}, "function f(x) { return x + 1 }"); got != "" {
		t.Errorf("%q", got)
	}
}

func TestTheWiderClockAndEnvironmentListsAndASpaceBeforeTheParenthesis(t *testing.T) {
	for _, call := range []string{"process.hrtime()", "process.hrtime.bigint()", "crypto.randomInt(10)", "Date.now ()", "Math.random\t()"} {
		if r := functionReason(nil, "function f() { return "+call+"; }"); !strings.Contains(r, "reads the clock or randomness") {
			t.Errorf("%s: %q", call, r)
		}
	}
	for _, call := range []string{"os.tmpdir()", "os.userInfo().username", "process.pid", "os.hostname ()"} {
		if r := functionReason([]string{"x"}, "function f(x) { return x + String("+call+"); }"); !strings.Contains(r, "reads the environment") {
			t.Errorf("%s: %q", call, r)
		}
	}
	if r := functionReason([]string{"x"}, "function f(x) { return myos.tmpdirName(x); }"); r != "" {
		t.Errorf("%q", r)
	}
}
