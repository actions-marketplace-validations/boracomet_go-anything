package ts

import (
	"os"
	"path/filepath"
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

// Upstream post-6.2 (`constructor_reason`): a class constructor that changes an argument in place or
// writes to standard error keeps the class in TypeScript; one that prints to standard output does
// not (record captures it).
func TestParity62PostConstructorEffectsKeepTheClass(t *testing.T) {
	classes := exportedClasses("c.ts",
		"export class A { private n: number; constructor(xs: number[]) { xs.push(1); this.n = xs.length } get(): number { return this.n } }\n"+
			"export class B { private n: number; constructor(xs: number[]) { process.stderr.write('x'); this.n = 1 } get(): number { return this.n } }\n"+
			"export class C { private n: number; constructor(xs: number[]) { console.log('x'); this.n = 1 } get(): number { return this.n } }\n")
	want := map[string]string{"A": "mutates", "B": "prints", "C": ""}
	for _, c := range classes {
		got := c.reason(nil)
		if w := want[c.Name]; (w == "" && got != "") || (w != "" && !strings.Contains(got, w)) {
			t.Errorf("%s: %q", c.Name, got)
		}
	}
}

// Upstream post-6.2 tsconfig: a parent named `.jsonc` is read, and an absolute `paths` target
// inside the project is root-relative while one outside it is dropped.
func TestParity62PostAbsoluteTargetsInJSONCParentStayInsideProject(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("tsconfig.json", `{"extends":"./parent.jsonc"}`)
	write("parent.jsonc", "// inherited\n"+`{"compilerOptions":{"baseUrl":"web","paths":{"@/*":["`+
		filepath.ToSlash(root)+`/src/*","`+filepath.ToSlash(filepath.Dir(root))+`/external/*"],"local":["./test"]}}}`)
	aliases := NearestAliases(root, "")
	if got := aliases.Candidates("@/helper"); len(got) != 1 || got[0] != "src/helper" {
		t.Errorf("%v", got)
	}
	if got := aliases.Candidates("local"); len(got) != 1 || got[0] != "web/test" {
		t.Errorf("%v", got)
	}
}

// 6.0.0: a local class named in an export list (`export { Vector3 }`, `export { Local as Public }`)
// is an exported class, under the name the list gives it; a re-export from another module and a
// type-only export are not.
func TestParity62PostLocalClassesInExportLists(t *testing.T) {
	classes := exportedClasses("a.ts",
		"class Vector3 { x = 0; add(o: number): number { return o } }\n"+
			"class Local { go(n: number): number { return n } }\n"+
			"class Hidden { go(n: number): number { return n } }\n"+
			"class Far { go(n: number): number { return n } }\n"+
			"export { Vector3, Local as Public }\n"+
			"export type { Far }\n")
	byName := map[string]*tsClass{}
	for i := range classes {
		byName[classes[i].Name] = &classes[i]
	}
	if len(classes) != 2 || byName["Vector3"] == nil || byName["Public"] == nil {
		t.Fatalf("%d classes: %v", len(classes), byName)
	}
	if b := byName["Vector3"].Blocker; b == nil || !strings.Contains(*b, "public field `x`") {
		t.Errorf("Vector3 blocker %v", b)
	}
	if r := byName["Public"].reason(nil); r != "" {
		t.Errorf("Public reason %q", r)
	}
}

// 6.0.0: a public field assigned in a JavaScript constructor keeps the class in the original; a
// private one (`#z`, or declared `private`) does not.
func TestParity62PostFieldsAssignedInAJavaScriptConstructor(t *testing.T) {
	classes := exportedClasses("a.js",
		"export class V { constructor(x) { this.x = x; this.same = this.x == 1; this.#z = 2 } len() { return this.x } }\n"+
			"export class W { #z; constructor(x) { this.#z = x } len() { return 1 } }\n")
	for _, c := range classes {
		switch c.Name {
		case "V":
			if c.Blocker == nil || !strings.Contains(*c.Blocker, "public field `x`") || !strings.Contains(*c.Blocker, "`same`") || strings.Contains(*c.Blocker, "z") {
				t.Errorf("V blocker %v", c.Blocker)
			}
		case "W":
			if c.Blocker != nil {
				t.Errorf("W blocker %v", *c.Blocker)
			}
		}
	}
}
