package ts

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

func TestParity62TSEnvClockRandomAndConsoleEffects(t *testing.T) {
	envCalls := []string{
		"process.argv[0]",
		"process.argv0",
		"process.execPath",
		"process.execArgv[0]",
		"process.pid",
		"process.ppid",
		"process.getuid()",
		"process.geteuid()",
		"process.getgid()",
		"process.getegid()",
		"process.getgroups()",
		"os.freemem()",
		"os.totalmem()",
		"os.loadavg()",
		"os.uptime()",
		"os.availableParallelism()",
		"os.cpus()",
		"os.tmpdir()",
		"os.userInfo()",
		"path.resolve(x)",
		"path.posix.resolve(x)",
		"path.win32.resolve(x)",
	}
	for _, expr := range envCalls {
		src := "export function f(x: string) { return String(" + expr + ") + x }\n"
		if r := functionReason([]string{"x"}, src); !strings.Contains(r, "environment") {
			t.Errorf("functionReason(%s): got %q, want environment", expr, r)
		}
		if facts := ScanFile("a.ts", src); len(facts.Risks[risks.SharedState]) == 0 {
			t.Errorf("ScanFile(%s): expected SharedState risk", expr)
		}
	}

	// Whole-member boundary: process.pidfd is not process.pid (#1684).
	if r := functionReason([]string{"x"}, "export function f(x: number) { return process.pidfd + x }\n"); r != "" {
		t.Errorf("process.pidfd falsely matched: %q", r)
	}

	clockCalls := []string{
		"Date()",
		"process.uptime()",
		"process.hrtime()",
		"process.hrtime.bigint()",
		"crypto.randomInt(10)",
		"crypto.randomBytes(4)",
		"crypto.randomFillSync(buf)",
		"crypto.randomFill(buf, cb)",
	}
	for _, expr := range clockCalls {
		src := "export function f() { return " + expr + " }\n"
		if r := functionReason(nil, src); !strings.Contains(r, "clock or randomness") {
			t.Errorf("functionReason(%s): got %q, want clock or randomness", expr, r)
		}
		if facts := ScanFile("a.ts", src); len(facts.Risks[risks.ClockAndRandom]) == 0 {
			t.Errorf("ScanFile(%s): expected ClockAndRandom risk", expr)
		}
	}

	// console.dir / console.dirxml are stdout printers; console.count / group / trace / assert stay in TS (#1827).
	for _, fn := range []string{"console.dir(x)", "console.dirxml(x)"} {
		src := "export function f(x: number) { " + fn + "; return x }\n"
		if r := functionReason([]string{"x"}, src); r != "" {
			t.Errorf("%s should be captured stdout, got blocker %q", fn, r)
		}
		if _, prints := observed([]string{"x"}, src); !prints {
			t.Errorf("%s should set Prints=true", fn)
		}
	}
	for _, fn := range []string{"console.count('a')", "console.group('a')", "console.groupCollapsed('a')",
		"console.timeEnd('a')", "console.timeLog('a')", "console.trace('a')", "console.assert(x > 0)"} {
		src := "export function f(x: number) { " + fn + "; return x }\n"
		if r := functionReason([]string{"x"}, src); !strings.Contains(r, "prints") {
			t.Errorf("%s should keep function in TS, got %q", fn, r)
		}
	}

	// Space before paren in observed() (#1541).
	muts, prints := observed([]string{"xs"}, "export function f(xs: number[]) { xs.push (1); console.log (xs); return xs.length }\n")
	if len(muts) != 1 || muts[0] != "xs" || !prints {
		t.Errorf("observed with spaces before paren: muts=%v prints=%v", muts, prints)
	}
}

func TestParity62TSSignedDefaultsAndSymbolType(t *testing.T) {
	src := strings.Join([]string{
		"export function step(by = -1, delta = -0.5, bias = +2) { return by + delta + bias }",
		"export function tag(s: symbol): string { return String(s) }",
		"export function uniq(s: unique symbol): number { return 1 }",
		"export function prop(x: { symbol: string }): string { return x.symbol }",
	}, "\n") + "\n"
	fns := ExportedFunctions("a.ts", src)
	byName := map[string]lang.Fn{}
	for _, fn := range fns {
		byName[fn.Name] = fn
	}
	for i, want := range []string{"number", "number", "number"} {
		if got := byName["step"].Params[i].TSType; got != want {
			t.Fatalf("step param %d: got %q, want %q", i, got, want)
		}
	}
	for _, name := range []string{"tag", "uniq"} {
		fn := byName[name]
		if r := lang.SignatureReason(&fn, nil); !strings.Contains(r, "symbol") {
			t.Fatalf("%s should be kept for symbol, got %q", name, r)
		}
	}
	propFn := byName["prop"]
	if r := lang.SignatureReason(&propFn, nil); r != "" {
		t.Fatalf("property named symbol should be bridged, got %q", r)
	}
}
