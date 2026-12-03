package obligations_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// The passes of the TS/JS detector that read the tree after the main visit: the leaks of `process`
// and of the parser object (leaks.go), the object parsed by a lenient yargs (parsed.go), the
// shell commands and the evaluated strings (strings.go). Port of src/obligations/ts/leak_tests.rs,
// of the shell, dynamic import and eval tests of ts/tests.rs, and of tests/obligations_ts_leaks.rs.
//
// The reference calls `surface(path, source)` for the unit tests: here lkRun calls the registered
// `ts-surface` detector on one file the same way, so that the reasons, the lines and the found items
// are the detector's own, not the ledger's (which adds the sites of the unknown packages and
// merges the equal ones). The tests of tests/obligations_ts_leaks.rs go through real temporary
// repositories and the ledger.
//
// What other concerns of the detector build (the environment aliases of env.go, the parser
// variables of cli.go, the routes of routes.go) is stubbed while the concerns are written apart: a
// case that needs it is written in full and skipped with `PENDING: needs <concern>`.

// lkRun runs the TS/JS surface detector on one file of source.
func lkRun(t *testing.T, path, source string) obligations.Surface {
	t.Helper()
	for _, d := range obligations.DetectorsFor(core.LangTS) {
		if d.Name() == "ts-surface" {
			return d.Detect(&obligations.File{Path: path, Source: []byte(source), Lang: core.LangTS})
		}
	}
	t.Fatal("the ts-surface detector is not registered")
	return obligations.Surface{}
}

func lkTS(t *testing.T, source string) obligations.Surface { return lkRun(t, "src/app.ts", source) }
func lkJS(t *testing.T, source string) obligations.Surface { return lkRun(t, "src/app.js", source) }

// lkItems are the items of a family, sorted, as `scope/name` when the flag has a command.
func lkItems(s obligations.Surface, f obligations.Family) []string {
	out := []string{}
	for _, it := range s.Found {
		if it.Family != f {
			continue
		}
		if it.Scope != "" {
			out = append(out, it.Scope+"/"+it.Name)
		} else {
			out = append(out, it.Name)
		}
	}
	sort.Strings(out)
	return out
}

func lkReasons(s obligations.Surface, f obligations.Family) []string {
	out := []string{}
	for _, u := range s.Unresolved {
		if u.Family == f {
			out = append(out, u.Reason)
		}
	}
	return out
}

func lkHas(s obligations.Surface, f obligations.Family, start string) bool {
	for _, r := range lkReasons(s, f) {
		if strings.HasPrefix(r, start) {
			return true
		}
	}
	return false
}

func lkDetail(s obligations.Surface, f obligations.Family, name string) string {
	for _, it := range s.Found {
		if it.Family == f && it.Name == name {
			return it.Detail
		}
	}
	return ""
}

func lkNothing(t *testing.T, s obligations.Surface) {
	t.Helper()
	if len(s.Unresolved) != 0 {
		t.Errorf("unresolved sites: %v", s.Unresolved)
	}
}

func lkEq(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

// lkPending skips a test (or a case) whose expected result needs a concern that is not written yet.
func lkPending(t *testing.T, needs string) {
	t.Helper()
	t.Skip("PENDING: needs " + needs)
}

// lkCase is a source and the concern that has to be written for it to give the reference's result.
type lkCase struct {
	src   string
	needs string
}

func lkCases(t *testing.T, cases []lkCase, check func(t *testing.T, src string)) {
	t.Helper()
	for i, c := range cases {
		c := c
		t.Run(fmt.Sprintf("%d", i), func(t *testing.T) {
			if c.needs != "" {
				lkPending(t, c.needs)
			}
			check(t, c.src)
		})
	}
}

const (
	lkProcessLeak = "the process object is passed on"
	lkParserLeak  = "the parser object leaves this file"
	lkReceived    = "the parser object comes from a parameter or another module"
	lkEnvExported = "the environment object is exported"
	lkWholeEnv    = "the whole environment object is used"
)

var lkCommandFlag = []obligations.Family{obligations.Command, obligations.Flag}
var lkEnvCommandFlag = []obligations.Family{obligations.Env, obligations.Command, obligations.Flag}

// --- A2: an exported alias of the environment ---

func TestLeaksAnExportedEnvironmentAliasIsASite(t *testing.T) {
	lkCases(t, []lkCase{
		{"export const env = process.env;", "env.go"},
		{"const e = process.env; export { e };", "env.go"},
		{"const e = process.env; export { e as config };", "env.go"},
		{"const { env } = process; export { env };", "env.go"},
		{"export const env = import.meta.env;", "env.go"},
		{"module.exports.env = process.env;", "env.go"},
		{"exports.env = process.env;", "env.go"},
		{"export { env } from 'node:process';", ""},
	}, func(t *testing.T, src string) {
		s := lkTS(t, src)
		if got := lkReasons(s, obligations.Env); len(got) != 1 {
			t.Errorf("%s: %v", src, s.Unresolved)
		}
		if got := lkItems(s, obligations.Env); len(got) != 0 {
			t.Errorf("%s: found %v", src, got)
		}
	})
	// The ESM forms say why.
	lkCases(t, []lkCase{
		{"export const env = process.env;", "env.go"},
		{"const e = process.env; export { e };", "env.go"},
		{"export { env } from 'node:process';", ""},
	}, func(t *testing.T, src string) {
		if !lkHas(lkTS(t, src), obligations.Env, lkEnvExported) {
			t.Errorf("%s: %v", src, lkTS(t, src).Unresolved)
		}
	})
}

func TestLeaksAnEnvironmentImportedFromAProjectModuleNamesNothing(t *testing.T) {
	// The site is on the exporter's side: here, nothing proves that `env` is the environment.
	s := lkTS(t, "import { env } from './config.js';\nexport const x = env.CROSS_FILE;")
	if len(s.Found) != 0 || len(s.Unresolved) != 0 {
		t.Errorf("found %v, unresolved %v", s.Found, s.Unresolved)
	}
}

func TestLeaksAnExportedVariableReadFromTheEnvironmentIsNotALeak(t *testing.T) {
	lkPending(t, "env.go")
	s := lkTS(t, "export const PORT = process.env.PORT; export const { HOST } = process.env;")
	lkEq(t, "env", lkItems(s, obligations.Env), []string{"HOST", "PORT"})
	lkNothing(t, s)
}

// --- A3: every way to reach `process` ---

func TestLeaksNestedDestructuringOfProcessNamesEachVariable(t *testing.T) {
	lkPending(t, "env.go")
	s := lkTS(t, "const { env: { NESTED, D = \"x\" }, platform } = process;\nexport const f = () => NESTED + D;")
	lkEq(t, "env", lkItems(s, obligations.Env), []string{"D", "NESTED"})
	lkNothing(t, s)
	s = lkTS(t, "const { env: { A, ...others } } = process;")
	lkEq(t, "env", lkItems(s, obligations.Env), []string{"A"})
	if len(lkReasons(s, obligations.Env)) != 1 {
		t.Errorf("%v", s.Unresolved)
	}
}

func TestLeaksAProcessAliasAndARequiredProcessAreFollowed(t *testing.T) {
	lkPending(t, "env.go")
	s := lkTS(t, `
        const p = process;
        const q = globalThis.process;
        export const a = p.env.VIA_ALIAS;
        export const b = q.env.VIA_GLOBAL;
        export const c = require("process").env.VIA_REQUIRE;
        export const d = require("node:process").env.VIA_NODE;
        const { env: e } = p;
        export const f = e.VIA_DESTRUCTURED_ALIAS;
    `)
	lkEq(t, "env", lkItems(s, obligations.Env), []string{"VIA_ALIAS", "VIA_DESTRUCTURED_ALIAS", "VIA_GLOBAL", "VIA_NODE", "VIA_REQUIRE"})
	lkNothing(t, s)
}

func TestLeaksProcessLeavingByAnyOtherFormIsASiteInEnvCommandAndFlag(t *testing.T) {
	lkCases(t, []lkCase{
		{"configure(process);", ""},
		{"export default process;", ""},
		{"const p = process; export { p };", "env.go"},
		{"module.exports = { process };", ""},
		{"const { ...all } = process;", "env.go"},
		{"const { [key]: v } = process;", "env.go"},
		{"export function f() { return process; }", ""},
		{"export const f = () => globalThis.process;", ""},
		{"const x = process || {};", ""},
		{"const v = process[name];", ""},
		{"store.proc = process;", ""},
		{"new Worker(require('process'));", ""},
		{"export * from 'node:process';", ""},
		{"const list = [process];", ""},
	}, func(t *testing.T, src string) {
		s := lkTS(t, src)
		for _, f := range lkEnvCommandFlag {
			if !lkHas(s, f, lkProcessLeak) {
				t.Errorf("%s: %s: %v", src, f, s.Unresolved)
			}
		}
	})
}

func TestLeaksUsesThatConsumeProcessAreNotLeaks(t *testing.T) {
	s := lkTS(t, `
        if (typeof process !== "undefined" && process.version) {}
        if (process) {}
        const isNode = !!process;
        process.exit(1);
        process.on("exit", () => {});
        const { stdout, platform } = process;
        const cwd = process.cwd();
        const p = process;
        p.stdout.write("x");
    `)
	lkNothing(t, s)
}

func TestLeaksALocalNamedProcessIsNotTheGlobal(t *testing.T) {
	lkNothing(t, lkTS(t, "const process = spawn('ls'); watch(process); export { process };"))
}

// --- neighbouring areas: Deno, Bun, import.meta ---

func TestLeaksDenoEnvAndBunEnvLeavingAreSites(t *testing.T) {
	lkPending(t, "env.go")
	for _, src := range []string{
		"const e = Deno.env; e.get('X');",
		"use(Deno.env);",
		"const e = Bun.env; export { e };",
		"const e = import.meta.env; export default e;",
	} {
		s := lkTS(t, src)
		if len(lkReasons(s, obligations.Env)) != 1 {
			t.Errorf("%s: %v", src, s.Unresolved)
		}
	}
	s := lkTS(t, "const a = Deno.env.get('A'); const b = Bun.env.B;")
	lkEq(t, "env", lkItems(s, obligations.Env), []string{"A", "B"})
	lkNothing(t, s)
}

// --- the parser object that leaves ---

func TestLeaksAParserObjectLeavingTheFileIsASite(t *testing.T) {
	const c = "import { Command } from 'commander'; "
	lkCases(t, []lkCase{
		{c + "export const program = new Command(); program.option('--root-flag');", ""},
		{c + "const program = new Command(); register(program);", "cli.go"},
		{c + "const program = new Command(); export default program;", "cli.go"},
		{c + "const program = new Command(); export { program };", "cli.go"},
		{c + "const program = new Command(); module.exports = program;", "cli.go"},
		{c + "export function make() { return new Command().option('-x'); }", ""},
		{c + "export const make = () => new Command();", ""},
		{"import { program } from 'commander'; setup(program.option('-v'));", ""},
		{"import yargs from 'yargs'; const y = yargs(process.argv.slice(2)).option('a', {}); export default y;", "cli.go"},
		{c + "const holder = {}; holder.cli = new Command();", ""},
	}, func(t *testing.T, src string) {
		s := lkTS(t, src)
		for _, f := range lkCommandFlag {
			if !lkHas(s, f, lkParserLeak) {
				t.Errorf("%s: %s: %v", src, f, s.Unresolved)
			}
		}
	})
}

func TestLeaksAParserConsumedInItsFileIsNotALeak(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkTS(t, `
        import { Command } from "commander";
        const program = new Command();
        const sub = new Command("sub");
        sub.option("--deep");
        program.addCommand(sub);
        program.command("run").option("-f").action(() => {});
        const opts = program.parse().opts();
        export const verbose = opts.verbose;
    `)
	lkEq(t, "commands", lkItems(s, obligations.Command), []string{"run", "sub"})
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"run/-f", "sub/--deep"})
	lkNothing(t, s)
	// The result of a strict yargs is not the parser: passing it on is not a leak (when not
	// strict, it is one: see below).
	s = lkTS(t, "import yargs from 'yargs';\nconst argv = yargs(process.argv.slice(2)).option('port', {}).strict().parse();\nrun(argv);")
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"--port"})
	lkNothing(t, s)
}

// --- A1: a parser received from elsewhere ---

func TestLeaksAParserImportedFromAProjectModuleIsReadAndFlagged(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkJS(t, "import { program } from \"./program.js\";\nprogram.command(\"build\").option(\"--watch\");\nprogram.parse();\n")
	lkEq(t, "commands", lkItems(s, obligations.Command), []string{"build"})
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"build/--watch"})
	for _, f := range lkCommandFlag {
		if len(lkReasons(s, f)) != 1 || !lkHas(s, f, lkReceived) {
			t.Errorf("%s: %v", f, s.Unresolved)
		}
	}
	if s.Unresolved[0].Line != 2 {
		t.Errorf("line %d", s.Unresolved[0].Line)
	}
}

func TestLeaksAParserReceivedAsAParameterIsReadAndFlagged(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkJS(t, "export function register(p) {\n  p.command(\"deploy\").option(\"--force\");\n  const sub = p.command(\"sync\");\n  sub.option(\"-n, --dry-run\");\n}\n")
	lkEq(t, "commands", lkItems(s, obligations.Command), []string{"deploy", "sync"})
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"deploy/--force", "sync/--dry-run"})
	if !lkHas(s, obligations.Command, lkReceived) || !lkHas(s, obligations.Flag, lkReceived) {
		t.Errorf("%v", s.Unresolved)
	}
	// The same file, with commander imported: same reading, same site.
	s = lkTS(t, "import { Command } from 'commander';\nexport function register(p: Command) {\n  p.command('deploy').option('--force');\n}\n")
	lkEq(t, "commands", lkItems(s, obligations.Command), []string{"deploy"})
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"deploy/--force"})
	if !lkHas(s, obligations.Command, lkReceived) || !lkHas(s, obligations.Flag, lkReceived) {
		t.Errorf("%v", s.Unresolved)
	}
}

func TestLeaksCallsWithoutTheShapeOfAParserAreNotReadAsOne(t *testing.T) {
	for _, src := range []string{
		// A bot: `.command(name, callback)`.
		"export function setup(bot) { bot.command('start', (ctx) => ctx.reply('hi')); }",
		// A schema: neither a command nor a flag.
		"export function up(table) { table.string('email'); table.boolean('active'); }",
		// A widget: the option is not a flag.
		"export function f(w) { w.option('disabled', true); }",
		// A global name, neither a parameter nor an import from the project.
		"const x = list.command('a'); list.option('-p');",
	} {
		s := lkJS(t, src)
		if len(s.Found) != 0 || len(s.Unresolved) != 0 {
			t.Errorf("%s: found %v, unresolved %v", src, s.Found, s.Unresolved)
		}
	}
}

func TestLeaksAYargsBuilderParameterIsTheParserOfThisFile(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkTS(t, "import yargs from 'yargs';\nyargs(process.argv.slice(2)).command('serve', 'start', (y) => y.option('port', {})).parse();")
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"serve/--port"})
	lkNothing(t, s)
}

// --- B2: a command built with a name, attached elsewhere ---

func TestLeaksANamedCommandAttachedElsewhereScopesItsFlagsAndIsASite(t *testing.T) {
	lkPending(t, "cli.go")
	const attached = "command sub is declared here but attached elsewhere"
	s := lkTS(t, "import { Command } from 'commander';\nexport function makeSub() {\n  return new Command('sub').option('--deep');\n}\n")
	if got := lkItems(s, obligations.Command); len(got) != 0 {
		t.Errorf("commands %v", got)
	}
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"sub/--deep"})
	for _, f := range lkCommandFlag {
		if !lkHas(s, f, attached) {
			t.Errorf("%s: %v", f, s.Unresolved)
		}
	}
	s = lkTS(t, "import { Command } from 'commander';\nconst sub = new Command('sub');\nsub.option('--deep');\n")
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"sub/--deep"})
	if !lkHas(s, obligations.Command, attached) {
		t.Errorf("%v", s.Unresolved)
	}
}

func TestLeaksANamedRootProgramKeepsGlobalFlags(t *testing.T) {
	lkPending(t, "cli.go")
	for _, src := range []string{
		"import { Command } from 'commander'; const p = new Command('tool'); p.option('-g'); p.parse();",
		"import { Command } from 'commander'; new Command('tool').option('-g').parse();",
		"import { Command } from 'commander'; const p = new Command('tool'); p.option('-g'); p.command('x');",
	} {
		s := lkTS(t, src)
		found := false
		for _, f := range lkItems(s, obligations.Flag) {
			found = found || f == "-g"
		}
		if !found {
			t.Errorf("%s: %v", src, s.Found)
		}
		lkNothing(t, s)
	}
}

// --- A6, A7: undeclared arguments ---

func TestLeaksUndeclaredArgumentsAcceptedOrReadByHandAreFlagSites(t *testing.T) {
	lkPending(t, "cli.go")
	for _, src := range []string{
		"import { program } from 'commander'; program.option('-d').allowUnknownOption(); program.parse();",
		"import { program } from 'commander'; program.passThroughOptions(); program.parse();",
		"import { program } from 'commander'; program.allowExcessArguments(); program.parse();",
		"import { program } from 'commander'; program.parse(); const rest = program.args;",
		"import { Command } from 'commander'; const c = new Command(); c.parse(); use(c.rawArgs);",
		"import { program } from 'commander'; const { unknown } = program.parseOptions(['-x']);",
	} {
		if len(lkReasons(lkTS(t, src), obligations.Flag)) == 0 {
			t.Errorf("%s: no flag site", src)
		}
	}
	lkNothing(t, lkTS(t, "import { program } from 'commander'; program.allowUnknownOption(false).parse();"))
}

func TestLeaksAnExecutableSubcommandReturnsItsParent(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkTS(t, "import { program } from 'commander';\nprogram.command('install [pkg]', 'install packages').option('-g');\nprogram.parse();")
	lkEq(t, "commands", lkItems(s, obligations.Command), []string{"install"})
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"-g", "install/[pkg]"})
	lkEq(t, "flag sites", lkReasons(s, obligations.Flag), []string{"flags of executable subcommand install are read by another executable"})
}

// --- yargs and parseArgs that accept unknown arguments ---

func TestLeaksALenientYargsOrParseArgsIsAFlagSite(t *testing.T) {
	lkPending(t, "cli.go")
	for _, src := range []string{
		"import yargs from 'yargs'; yargs(process.argv.slice(2)).option('a', {}).strict(false).parse();",
		"import yargs from 'yargs'; yargs(process.argv.slice(2)).parserConfiguration({ 'unknown-options-as-args': true }).parse();",
		"import { parseArgs } from 'node:util'; parseArgs({ strict: false, options: { a: { type: 'string' } } });",
		"import { parseArgs } from 'node:util'; parseArgs({ tokens: true, options: { a: { type: 'string' } } });",
	} {
		if len(lkReasons(lkTS(t, src), obligations.Flag)) == 0 {
			t.Errorf("%s: no flag site", src)
		}
	}
	// Without `strict`, positionals are allowed too.
	s := lkTS(t, "import { parseArgs } from 'node:util'; parseArgs({ strict: false, options: {} });")
	lkEq(t, "command sites", lkReasons(s, obligations.Command), []string{"positionals of parseArgs are read by hand"})
	lkNothing(t, lkTS(t, "import yargs from 'yargs'; yargs(process.argv.slice(2)).strict().parse();"))
}

// --- B1: an object from another package is never a route ---

func TestLeaksARouteShapedCallOnAnObjectFromAnotherPackageIsASite(t *testing.T) {
	lkPending(t, "routes.go")
	s := lkJS(t, `
        import memjs from "memjs";
        const client = memjs.createClient();
        client.get("/cache-key", (err, v) => v);
        client.post("/remote/api", { a: 1 }, (err, v) => v);
        client.get("no-slash", (err, v) => v);
    `)
	if got := lkItems(s, obligations.Route); len(got) != 0 {
		t.Errorf("routes %v", got)
	}
	routes := lkReasons(s, obligations.Route)
	if len(routes) != 2 || !strings.HasPrefix(routes[0], "route-shaped call on an object from memjs") {
		t.Errorf("%q", routes)
	}
	// A `KNOWN_INERT` package declares no route: its object carries none.
	s = lkJS(t, "import redis from 'redis';\nconst client = redis.createClient();\nclient.get('/cache-key', (err, v) => v);")
	if len(s.Found) != 0 || len(s.Unresolved) != 0 {
		t.Errorf("%v %v", s.Found, s.Unresolved)
	}
}

func TestLeaksAParameterInAFileThatImportsAnotherPackageAndNoFrameworkIsASite(t *testing.T) {
	lkPending(t, "routes.go")
	s := lkJS(t, `
        import redis from "redis";
        export function fetchUser(client, id) {
          client.get("/cache-key", (err, v) => v);
        }
    `)
	if got := lkItems(s, obligations.Route); len(got) != 0 {
		t.Errorf("routes %v", got)
	}
	if len(lkReasons(s, obligations.Route)) != 1 {
		t.Errorf("%v", s.Unresolved)
	}
	// Without another package, or on an object from a project module, the route stays named.
	s = lkJS(t, "export function mount(app) { app.get('/hidden', (q, s) => s.end()); }")
	lkEq(t, "routes", lkItems(s, obligations.Route), []string{"GET /hidden"})
	s = lkJS(t, "import { z } from 'zod';\nimport { router } from './router.js';\nrouter.get('/x', (q, s) => s.end());")
	lkEq(t, "routes", lkItems(s, obligations.Route), []string{"GET /x"})
}

func TestLeaksAClientCallWithoutAHandlerIsNothing(t *testing.T) {
	s := lkJS(t, "import axios from 'axios';\naxios.get('/api');\naxios.post('/api', { a: 1 });")
	if len(s.Found) != 0 || len(s.Unresolved) != 0 {
		t.Errorf("%v %v", s.Found, s.Unresolved)
	}
}

// --- the environment object that leaves: inverted rule and the `{ env }` exception ---

func TestLeaksTheEnvironmentOrAnAliasLeavingByAnyFormIsAWholeEnvironmentSite(t *testing.T) {
	lkPending(t, "env.go")
	for _, src := range []string{
		"export function f() { return process.env; }",
		"function f() { const e = process.env; return e; }",
		"const e = process.env; export const g = () => e;",
		"configure(process.env);",
		"const e = process.env; configure(e);",
		"const cfg = { vars: process.env };",
		"const list = [process.env];",
		"const copy = { ...process.env };",
		"const keys = Object.keys(process.env);",
		"const e = process.env; for (const k in e) {}",
		"const v = process.env[name];",
		"const { env } = process; use(env);",
		"spawn('ls', [], makeOptions(process.env));",
		"spawn('ls', [], { cwd: process.env });",
	} {
		s := lkTS(t, src)
		if len(lkReasons(s, obligations.Env)) == 0 {
			t.Errorf("%s: %v", src, s.Unresolved)
		}
	}
	if !lkHas(lkTS(t, "configure(process.env);"), obligations.Env, lkWholeEnv) {
		t.Error("configure(process.env) is not a whole environment site")
	}
}

func TestLeaksTheEnvironmentHandedToACallAsTheEnvOptionIsNotASite(t *testing.T) {
	lkPending(t, "env.go")
	for _, src := range []string{
		"import { spawn } from 'node:child_process'; spawn('ls', [], { env: process.env });",
		"import { execa } from 'execa'; await execa('ls', [], { env: { ...process.env, X: '1' } });",
		"import cp from 'node:child_process'; cp.fork('w.js', [], { env: process.env });",
		"import spawn from 'cross-spawn'; const e = process.env; spawn('ls', [], { stdio: 'inherit', env: e });",
		"const { spawnSync } = require('child_process'); spawnSync('ls', { env: process.env });",
		"require('child_process').execFile('ls', { env: process.env });",
		"import { Worker } from 'node:worker_threads'; new Worker('w.js', { env: process.env });",
	} {
		lkNothing(t, lkTS(t, src))
	}
	// A name read alongside stays an obligation.
	s := lkTS(t, "import { execa } from 'execa';\nexeca('ls', [], { env: { ...process.env, PATH: process.env.EXTRA_PATH } });")
	lkEq(t, "env", lkItems(s, obligations.Env), []string{"EXTRA_PATH"})
	lkNothing(t, s)
}

// --- `process.argv` taken apart by destructuring ---

func TestLeaksArgvTakenApartFromProcessIsARawArgumentsSite(t *testing.T) {
	lkPending(t, "cli.go")
	for _, src := range []string{
		"const { argv: [, , x] } = process;",
		"const { argv } = process; export const first = argv[2];",
	} {
		s := lkTS(t, src)
		for _, f := range lkCommandFlag {
			if !lkHas(s, f, "process.argv is read directly") {
				t.Errorf("%s: %s: %v", src, f, s.Unresolved)
			}
		}
	}
}

// --- yargs' parsed object when yargs is not strict (parsed.go) ---

const (
	lkNotDeclared = "is read but not declared"
	lkParsedLeak  = "the parsed arguments object is passed on"
)

func lkFlagReasons(t *testing.T, src string) []string {
	return lkReasons(lkTS(t, src), obligations.Flag)
}

func TestLeaksAnUndeclaredReadOnALenientYargsResultIsAFlagSite(t *testing.T) {
	t.Run("declared by option", func(t *testing.T) {
		lkPending(t, "cli.go")
		lkDeclaredByOption(t)
	})
	// The names read below are declared nowhere: the sites do not need the options of cli.go.
	for _, src := range []string{
		"import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).parse(); use(a.hidden);",
		"import yargs from 'yargs'; const a = await yargs(process.argv.slice(2)).parseAsync(); if (a['hidden']) {}",
		"import yargs from 'yargs'; const { hidden } = yargs(process.argv.slice(2)).parseSync();",
		"import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).argv; const b = a; b.hidden;",
		"import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).argv; if ('hidden' in a) {}",
		"import yargs from 'yargs'; yargs(process.argv.slice(2)).command('serve', 'start', (y) => y.option('port', {}), (argv) => argv.hidden).parse();",
		"import yargs from 'yargs'; yargs(process.argv.slice(2)).command('serve', 'start', {}, ({ port, hidden }) => port).parse();",
		"import yargs from 'yargs'; yargs(process.argv.slice(2)).middleware((argv) => { argv.hidden; }).parse();",
	} {
		found := false
		for _, r := range lkFlagReasons(t, src) {
			found = found || strings.HasSuffix(r, lkNotDeclared)
		}
		if !found {
			t.Errorf("%s: %v", src, lkFlagReasons(t, src))
		}
	}
}

func lkDeclaredByOption(t *testing.T) {
	s := lkTS(t, `
        import yargs from "yargs";
        import { hideBin } from "yargs/helpers";
        const argv = yargs(hideBin(process.argv)).option("port", { alias: "p" }).argv;
        console.log(argv.port, argv.p, argv._, argv.$0, argv.secret);
    `)
	lkEq(t, "flag sites", lkReasons(s, obligations.Flag), []string{"argv.secret is read but not declared"})
}

func TestLeaksALenientYargsResultLeavingOrTakenApartIsAFlagSite(t *testing.T) {
	for _, src := range []string{
		"import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).argv; run(a);",
		"import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).argv; const o = { ...a };",
		"import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).argv; Object.keys(a);",
		"import yargs from 'yargs'; const { port, ...rest } = yargs(process.argv.slice(2)).option('port', {}).argv;",
		"import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).argv; const v = a[key];",
		"import yargs from 'yargs'; export default yargs(process.argv.slice(2)).argv;",
		"import yargs from 'yargs'; export const f = () => yargs(process.argv.slice(2)).parse();",
	} {
		found := false
		for _, r := range lkFlagReasons(t, src) {
			found = found || strings.HasPrefix(r, lkParsedLeak)
		}
		if !found {
			t.Errorf("%s: %v", src, lkFlagReasons(t, src))
		}
	}
}

func TestLeaksAStrictYargsOrDeclaredReadsOnlyGiveNoSite(t *testing.T) {
	lkCases(t, []lkCase{
		// Strict: yargs refuses undeclared flags.
		{"import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).strict().argv; run(a); a.other;", ""},
		{"import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).strictOptions().parse(); run(a);", ""},
		// Not strict, but every read is declared (alias, kebab-case and camelCase).
		{"import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).option('dry-run', { alias: 'n' }).boolean('verbose').argv; a.dryRun; a['dry-run']; a.n; a.verbose; a._;", "cli.go"},
		{"import yargs from 'yargs'; const { port, p } = yargs(process.argv.slice(2)).option('port', {}).alias('p', 'port').argv;", "cli.go"},
		{"import yargs from 'yargs'; yargs(process.argv.slice(2)).command('get <url>', 'fetch', {}, ({ url }) => url).parse();", "cli.go"},
		{"import yargs from 'yargs'; if (yargs(process.argv.slice(2)).option('x', {}).argv.x) {}", "cli.go"},
	}, func(t *testing.T, src string) {
		lkNothing(t, lkTS(t, src))
	})
	// `.strict()` of another library does not make yargs strict.
	lkEq(t, "flag sites", lkFlagReasons(t, "import yargs from 'yargs'; import { z } from 'zod'; const S = z.object({}).strict(); const a = yargs(process.argv.slice(2)).argv; a.hidden;"),
		[]string{"argv.hidden is read but not declared"})
}

func TestLeaksParseArgsWithoutStrictIsAlreadyAFlagSiteWhateverIsRead(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkTS(t, "import { parseArgs } from 'node:util'; const { values } = parseArgs({ strict: false, allowPositionals: false, options: { a: { type: 'string' } } }); values.a; values.other;")
	lkEq(t, "flag sites", lkReasons(s, obligations.Flag), []string{"the parser accepts arguments it does not declare, so they are read by hand"})
}

// --- yargs: keys declared outside `.option()`, strictness per parser, `commandDir` ---

func lkFlagDetails(s obligations.Surface) []string {
	var out []string
	for _, f := range s.Found {
		if f.Family == obligations.Flag {
			out = append(out, f.Name+" ("+f.Detail+")")
		}
	}
	sort.Strings(out)
	return out
}

func TestLeaksYargsKeysDeclaredByOtherMethodsAreFlags(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkTS(t, "import yargs from 'yargs'; yargs(process.argv.slice(2)).boolean('verbose').default('port', 3000).argv;")
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"--port", "--verbose"})
	// String, array of strings and object keys; `.config({...})` carries values.
	s = lkTS(t, `
        import yargs from "yargs";
        yargs(process.argv.slice(2))
          .string(["host", "name"])
          .default({ retries: 3 })
          .describe({ host: "h" })
          .choices("mode", ["a", "b"])
          .count("v")
          .group(["host"], "Net:")
          .implies("cert", "key")
          .conflicts({ quiet: "loud" })
          .nargs("files", 2)
          .coerce("when", Date.parse)
          .requiresArg("token")
          .normalize("dir")
          .hide("secret")
          .deprecateOption("old", "use new")
          .demandOption(["must"])
          .config("settings")
          .config({ ignored: 1 })
          .parse();
    `)
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{
		"--cert", "--dir", "--files", "--host", "--key", "--loud", "--mode", "--must", "--name", "--old",
		"--quiet", "--retries", "--secret", "--settings", "--token", "--when", "-v",
	})
	lkNothing(t, s)
}

func TestLeaksAYargsKeyNamedTwiceIsOneFlagWithItsAliases(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkTS(t, "import yargs from 'yargs'; yargs(process.argv.slice(2)).option('port', { type: 'number' }).default('port', 80).alias('p', 'port').describe('port', 'x').parse();")
	lkEq(t, "flags", lkFlagDetails(s), []string{"--port (-p (number))"})
	s = lkTS(t, "import yargs from 'yargs'; yargs(process.argv.slice(2)).alias({ v: ['verbose', 'loud'] }).boolean('verbose').parse();")
	lkEq(t, "flags", lkFlagDetails(s), []string{"-v (--verbose --loud)"})
}

func TestLeaksAYargsKeyThatIsNotALiteralIsASiteAndOtherObjectsAreNotRead(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkTS(t, "import yargs from 'yargs'; yargs(process.argv.slice(2)).boolean(flags).parse();")
	lkEq(t, "flag sites", lkReasons(s, obligations.Flag), []string{"option name is not a string literal"})
	s = lkTS(t, "import yargs from 'yargs'; const s = schema.string('email').default('x', 1); yargs(process.argv.slice(2)).parse();")
	if got := lkItems(s, obligations.Flag); len(got) != 0 {
		t.Errorf("flags %v", got)
	}
}

func TestLeaksStrictAppliesOnlyToTheParserItIsSetOn(t *testing.T) {
	two := []string{"argv.two is read but not declared"}
	lkEq(t, "separate chains", lkFlagReasons(t, "import yargs from 'yargs'; const a = yargs(process.argv.slice(2)).strict().argv; const b = yargs(['x']).argv; a.one; b.two;"), two)
	t.Run("variables", func(t *testing.T) {
		lkPending(t, "cli.go (parser_vars: a variable that holds the parser)")
		lkEq(t, "variables", lkFlagReasons(t, "import yargs from 'yargs'; const y = yargs(process.argv.slice(2)); y.strict(); const other = yargs([]); const a = y.parse(); const b = other.parse(); a.one; b.two;"), two)
	})
	// A command's builder makes that command strict, and only that one.
	lkEq(t, "builders", lkFlagReasons(t, "import yargs from 'yargs'; yargs(process.argv.slice(2)).command('a', 'A', (y) => y.strict(), (argv) => argv.one).command('b', 'B', (y) => y, (argv) => argv.two).parse();"), two)
	// A `.strict()` whose parser is not known makes nothing strict.
	lkEq(t, "unknown parser", lkFlagReasons(t, "import yargs from 'yargs'; export function harden(p) { p.strict(); }\nconst a = yargs(process.argv.slice(2)).argv; a.two;"), two)
}

func TestLeaksCommandDirIsASiteInCommandAndFlag(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkTS(t, "import yargs from 'yargs'; yargs(process.argv.slice(2)).commandDir('cmds').parse();")
	for _, f := range lkCommandFlag {
		if !lkHas(s, f, "commands are loaded from a directory") {
			t.Errorf("%s: %v", f, s.Unresolved)
		}
	}
}

func TestLeaksTheEnvironmentHandedToAConstructorAsTheEnvOptionIsNotASite(t *testing.T) {
	lkPending(t, "env.go")
	s := lkTS(t, "import { Worker } from 'node:worker_threads'; new Worker('w.js', { env: process.env });")
	lkNothing(t, s)
	s = lkTS(t, "import { Worker } from 'node:worker_threads'; new Worker('w.js', { workerData: process.env });")
	if !lkHas(s, obligations.Env, lkWholeEnv) {
		t.Errorf("%v", s.Unresolved)
	}
}

func TestLeaksYargsGlobalAndRequireDeclareTheirKeys(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkTS(t, "import yargs from 'yargs'; yargs(process.argv.slice(2)).global(['config', 'v']).require('token').required('id', 'needed').require(1).parse();")
	lkEq(t, "flags", lkItems(s, obligations.Flag), []string{"--config", "--id", "--token", "-v"})
	lkNothing(t, s)
}

func TestLeaksAKeyMethodOnAPositionalOfTheCommandIsThePositional(t *testing.T) {
	lkPending(t, "cli.go")
	for _, src := range []string{
		"import yargs from 'yargs'; yargs(process.argv.slice(2)).command('serve <port>', 'start', (y) => y.default('port', 80).describe('port', 'p')).parse();",
		"import yargs from 'yargs'; yargs(process.argv.slice(2)).command('serve', 'start', (y) => y.default('port', 80).positional('port', {})).parse();",
	} {
		lkEq(t, src, lkItems(lkTS(t, src), obligations.Flag), []string{"serve/<port>"})
	}
}

// --- Review 4, A1/A2: a route-shaped call is never dropped ---

func TestLeaksARouteShapedCallWithoutAnInlineHandlerIsASite(t *testing.T) {
	lkPending(t, "routes.go")
	for _, src := range []string{
		"import { body } from 'express-validator';\nimport * as ctrl from './ctrl';\nexport default function routes(app) {\n  app.post('/login', body('email').isEmail(), ctrl.login);\n}",
		"import { body } from 'express-validator';\nimport * as ctrl from './ctrl';\nexport default function routes(app) {\n  app.get('/users', ctrl.list);\n}",
		"import passport from 'passport';\nexport function mount(app) {\n  app.get('/auth/github', passport.authenticate('github'));\n}",
		"import fp from 'fastify-plugin';\nimport { list } from './users';\nexport default fp(async (app) => {\n  app.get('/users', list);\n});",
		"const h = require('./handlers');\nconst router = require('express-promise-router')();\nrouter.get('/items', h.list);\nmodule.exports = router;",
	} {
		s := lkJS(t, src)
		if !lkHas(s, obligations.Route, "route-shaped call") {
			t.Errorf("%s: %v %v", src, s.Unresolved, s.Found)
		}
	}
	// Only object literals after the path, or nothing: a client call, not a route.
	s := lkJS(t, "import got from 'got-like';\nexport function f(client) { client.post('/x', { a: 1 }); client.get('/y'); }")
	if got := lkReasons(s, obligations.Route); len(got) != 0 {
		t.Errorf("%v", s.Unresolved)
	}
}

// --- Review 4, A6: a computed method ---

func TestLeaksARouteCallWithAComputedMethodIsASite(t *testing.T) {
	lkPending(t, "routes.go")
	for _, src := range []string{
		"import express from 'express';\nconst app = express();\nfor (const m of ['get', 'post']) { app[m]('/multi', h); }",
		"import express from 'express';\nconst app = express();\nexport function add(method, path, fn) { app[method](path, wrap(fn)); }",
		"export function add(router, m) { router[m]('/x', handler); }",
	} {
		lkEq(t, src, lkReasons(lkTS(t, src), obligations.Route), []string{"route method is computed"})
	}
	// An object proven to be outside a framework, or a key that is not a path: nothing.
	for _, src := range []string{
		"const m = new Map();\nm[k]('/x', h);",
		"handlers[type](data, cb);",
		"app[m]('/x', { a: 1 });",
	} {
		if got := lkReasons(lkTS(t, src), obligations.Route); len(got) != 0 {
			t.Errorf("%s: %v", src, got)
		}
	}
}

// --- Review 4, A3: the forwarding exception holds only for a process launcher ---

func TestLeaksTheEnvironmentGivenToAnythingButAProcessLauncherIsASite(t *testing.T) {
	lkPending(t, "env.go")
	for _, src := range []string{
		"import { load } from './config';\nload({ env: process.env });",
		"start({env: process.env});",
		"class S { constructor() { this.env = process.env; } port() { return this.env.PORT; } }",
		"const options = {};\noptions.env = process.env;",
		"import { spawn } from './my-spawn';\nspawn('ls', { env: process.env });",
		"new Thing({ env: process.env });",
	} {
		if !lkHas(lkTS(t, src), obligations.Env, lkWholeEnv) {
			t.Errorf("%s: %v", src, lkTS(t, src).Unresolved)
		}
	}
}

// --- Review 4, A7: a yargs command module also hides its flags ---

func TestLeaksAYargsCommandModuleIsACommandAndFlagSite(t *testing.T) {
	lkPending(t, "cli.go")
	s := lkJS(t, "const yargs = require('yargs');\nyargs.command(require('./serve')).parse();")
	reason := "command is defined by a module, so its name and flags are not visible here"
	lkEq(t, "command sites", lkReasons(s, obligations.Command), []string{reason})
	lkEq(t, "flag sites", lkReasons(s, obligations.Flag), []string{reason})
}

// --- Review 4, early returns ---

func TestLeaksALenientYargsHandlerTakingItsArgumentApartOtherwiseIsASite(t *testing.T) {
	lkPending(t, "cli.go")
	found := lkFlagReasons(t, "import yargs from 'yargs'; yargs(process.argv.slice(2)).command('serve', 'd', {}, ([first]) => first).parse();")
	if len(found) != 1 {
		t.Errorf("%v", found)
	}
	// When strict, the same form reads nothing undeclared.
	found = lkFlagReasons(t, "import yargs from 'yargs'; yargs(process.argv.slice(2)).strict().command('serve', 'd', {}, ([first]) => first).parse();")
	if len(found) != 0 {
		t.Errorf("%v", found)
	}
}

func TestLeaksAComputedCommanderVersionStillDeclaresItsFlag(t *testing.T) {
	lkPending(t, "cli.go")
	for _, c := range [][2]string{
		{"program.version(pkg.version);", "--version"},
		{"program.version(pkg.version, '-v, --vers', 'output the version');", "--vers"},
	} {
		s := lkTS(t, "import { program } from 'commander';\nimport pkg from './package.json';\n"+c[0])
		lkEq(t, c[0], lkItems(s, obligations.Flag), []string{c[1]})
	}
}

func TestLeaksAHonoOnWithAComputedMethodOrPathIsASite(t *testing.T) {
	lkPending(t, "routes.go")
	for _, src := range []string{
		"import { Hono } from 'hono';\nconst app = new Hono();\napp.on(method, '/x', h);",
		"import { Hono } from 'hono';\nconst app = new Hono();\napp.on('GET', path, h);",
	} {
		lkEq(t, src, lkReasons(lkTS(t, src), obligations.Route), []string{"route method or path is not a string literal"})
	}
}

func TestLeaksAPrefixMountedOnARouterReceivedFromElsewhereIsASite(t *testing.T) {
	lkPending(t, "mounts.go")
	s := lkTS(t, "export function mount(router, sub) { router.use('/api', sub); }")
	lkEq(t, "route sites", lkReasons(s, obligations.Route), []string{"routes are mounted under a prefix \"/api\"; listed paths under it are relative"})
	s = lkTS(t, "import i18n from 'i18next';\ni18n.use(backend);")
	lkNothing(t, s)
}

// --- the passes of this concern that no concern but their own is needed for ---

func TestLeaksTheParserDoesNotLeakWhenAChainIsConsumedInPlace(t *testing.T) {
	for _, src := range []string{
		"import { Command } from 'commander'; new Command('tool').option('-g').parse();",
		"import { program } from 'commander'; program.option('-v').parse();",
		"import { Command } from 'commander'; const p = new Command(); p.addCommand(new Command('sub'));",
	} {
		s := lkTS(t, src)
		if lkHas(s, obligations.Command, lkParserLeak) || lkHas(s, obligations.Flag, lkParserLeak) {
			t.Errorf("%s: %v", src, s.Unresolved)
		}
	}
}

func TestLeaksProcessReachedByTheGlobalObjectAndRequireIsConsumedByAMember(t *testing.T) {
	s := lkTS(t, `
        const a = globalThis.process.cwd();
        const b = global['process'].platform;
        const c = require("node:process").pid;
        const d = (await import("node:process")).default;
    `)
	// The last one takes `default` of the module: that is a member read, so not a leak.
	lkNothing(t, s)
}

func TestLeaksProcessPassedOnThroughImportsAndRequireIsASite(t *testing.T) {
	for _, src := range []string{
		"import('process').then((p) => use(p.env));",
		"export const p = await import('node:process');",
		"use(require('process'));",
		"export { default } from 'node:process';",
		"import { env, argv } from 'process'; export { env, argv };",
	} {
		s := lkTS(t, src)
		if len(s.Unresolved) == 0 {
			t.Errorf("%s: nothing reported", src)
		}
	}
	// `env` and `argv` re-exported from the module are named as such.
	s := lkTS(t, "export { env, argv, cwd } from 'node:process';")
	lkEq(t, "env sites", lkReasons(s, obligations.Env), []string{
		"the environment object is exported, so the variables read through it elsewhere cannot be listed",
	})
	lkEq(t, "flag sites", lkReasons(s, obligations.Flag), []string{"process.argv is exported"})
	lkEq(t, "command sites", lkReasons(s, obligations.Command), []string{"process.argv is exported"})
}

func TestLeaksTypePositionsHoldNoValue(t *testing.T) {
	s := lkTS(t, "type P = typeof process;\ninterface I { p: typeof process }\nexport function f(x: typeof process) { return 1 }\nconst y: Array<typeof process> = [];\n")
	lkNothing(t, s)
}

// --- variables expanded by a shell (strings.go, ts/tests.rs) ---

func TestLeaksVariablesExpandedByAShellCommandAreObligations(t *testing.T) {
	s := lkJS(t, "const { execSync, exec } = require('child_process');\nexecSync('pg_dump \"$DATABASE_URL\" > /tmp/dump.sql');\nexec('echo ${GREETING:-hi}');")
	lkEq(t, "env", lkItems(s, obligations.Env), []string{"DATABASE_URL", "GREETING"})
	if d := lkDetail(s, obligations.Env, "GREETING"); d != "expanded by a shell command" {
		t.Errorf("detail %q", d)
	}
	lkNothing(t, s)
}

func TestLeaksEveryWayOfLaunchingAShellReadsItsVariables(t *testing.T) {
	s := lkTS(t, "import cp from 'node:child_process';\n"+
		"import { spawn, execFile } from 'child_process';\n"+
		"import { promisify } from 'node:util';\n"+
		"import { execa, execaCommand, $ as execa$ } from 'execa';\n"+
		"import { $ } from 'zx';\n"+
		"const run = promisify(cp.exec);\n"+
		"const CMD = 'echo $FROM_CONSTANT';\n"+
		"cp.execSync(CMD);\n"+
		"await run('echo $PROMISIFIED');\n"+
		"spawn('echo $SPAWNED', { shell: true });\n"+
		"spawn('sh', ['-c', 'echo $IN_ARGS'], { shell: true });\n"+
		"execFile('echo', ['$IN_FILE_ARGS'], { shell: '/bin/bash' });\n"+
		"await execa('echo $EXECA_SHELL', { shell: true });\n"+
		"await execaCommand('echo $EXECA_COMMAND', { shell: true });\n"+
		"await $`echo $ZX ${value}`;\n"+
		"await execa$({ shell: true })`echo $EXECA_TAG`;\n"+
		"await require('child_process').exec('echo $REQUIRED');")
	lkEq(t, "env", lkItems(s, obligations.Env), []string{
		"EXECA_COMMAND", "EXECA_SHELL", "EXECA_TAG", "FROM_CONSTANT", "IN_ARGS", "IN_FILE_ARGS",
		"PROMISIFIED", "REQUIRED", "SPAWNED", "ZX",
	})
	lkNothing(t, s)
}

func TestLeaksACommandWithoutAShellExpandsNothing(t *testing.T) {
	s := lkTS(t, "import { spawn, execFile } from 'child_process';\n"+
		"import { execa, $ } from 'execa';\n"+
		"spawn('echo', ['$HOME']);\n"+
		"spawn('echo $A', { shell: false });\n"+
		"execFile('echo', ['$B']);\n"+
		"await execa('echo', ['$C']);\n"+
		"await $`echo $D`;\n"+
		"console.log('$E');\n"+
		"other('echo $F');")
	if got := lkItems(s, obligations.Env); len(got) != 0 {
		t.Errorf("found %v", s.Found)
	}
	lkNothing(t, s)
}

func TestLeaksACommandBuiltAtRuntimeIsASite(t *testing.T) {
	s := lkTS(t, "import { exec, spawn } from 'child_process';\n"+
		"exec(`pg_dump $DATABASE_URL > ${file}`);\n"+
		"exec(command);\n"+
		"exec('cd ' + dir + ' && make $TARGET');\n"+
		"spawn('echo $MAYBE', options);")
	lkEq(t, "env", lkItems(s, obligations.Env), []string{"DATABASE_URL", "TARGET"})
	const built = "a shell command is built at runtime, so the environment variables it expands cannot be listed"
	lkEq(t, "env sites", lkReasons(s, obligations.Env), []string{
		built, built, built,
		"a command that names environment variables may run through a shell (its options are not literal), so what it reads cannot be listed",
	})
}

func TestLeaksShellTextThatIsNotAnEnvironmentVariableIsNotListed(t *testing.T) {
	// The unit test of shellVars is in the package (strings_test.go); this is the one that goes
	// through the detector.
	s := lkTS(t, "import { execSync } from 'child_process'; execSync('echo ${!ref}');")
	lkEq(t, "env sites", lkReasons(s, obligations.Env), []string{"a shell command expands a variable whose name is itself a variable (${!name})"})
	s = lkTS(t, "import { execSync } from 'child_process'; execSync('X=1; echo $X $1 $(date) \\'$QUOTED\\'');")
	if got := lkItems(s, obligations.Env); len(got) != 0 {
		t.Errorf("found %v", got)
	}
}

// --- `process` imported dynamically ---

func TestLeaksADynamicallyImportedProcessReadsTheEnvironment(t *testing.T) {
	lkPending(t, "env.go")
	s := lkTS(t, "const { env } = await import('node:process');\n"+
		"env.SECRET_TOKEN;\n"+
		"const p = await import('process');\n"+
		"p.env.OTHER;\n"+
		"const { default: proc } = await import('process');\n"+
		"proc.env.THIRD;\n"+
		"(await import('process')).env.FOURTH;\n"+
		"(await import('node:process')).default.env.FIFTH;")
	lkEq(t, "env", lkItems(s, obligations.Env), []string{"FIFTH", "FOURTH", "OTHER", "SECRET_TOKEN", "THIRD"})
	lkNothing(t, s)
}

func TestLeaksADynamicallyImportedProcessPassedOnIsASite(t *testing.T) {
	lkCases(t, []lkCase{
		{"import('process').then((p) => use(p.env));", ""},
		{"const p = await import('process'); use(p);", "env.go"},
		{"export const p = await import('node:process');", ""},
	}, func(t *testing.T, src string) {
		s := lkTS(t, src)
		if !lkHas(s, obligations.Env, lkProcessLeak) {
			t.Errorf("%s: %v", src, s.Unresolved)
		}
	})
	// Control: another dynamically imported module is not `process`.
	s := lkTS(t, "const p = await import('./process.js'); p.env.X;")
	if got := lkItems(s, obligations.Env); len(got) != 0 {
		t.Errorf("found %v", got)
	}
}

func TestLeaksEveryOtherWayToReachTheEnvironmentIsRead(t *testing.T) {
	lkPending(t, "env.go")
	s := lkTS(t, "const a = require('process').env.A;\n"+
		"const { env: e } = require('node:process');\n"+
		"e.B;\n"+
		"const proc = require('process');\n"+
		"proc.env.C;\n"+
		"globalThis.process.env.D;\n"+
		"global['process'].env.E;\n"+
		"const f = import.meta.env.F;\n"+
		"const g = Deno.env.get('G');\n"+
		"const h = Bun.env.H;")
	lkEq(t, "env", lkItems(s, obligations.Env), []string{"A", "B", "C", "D", "E", "F", "G", "H"})
	lkNothing(t, s)
	s = lkTS(t, "Deno.env.toObject(); Deno.env.set('X', '1'); Deno.env.entries();")
	if len(lkReasons(s, obligations.Env)) != 2 {
		t.Errorf("%v", s.Unresolved)
	}
}

// --- evaluated code ---

func TestLeaksCodePassedAsAStringIsASiteInEverySurfaceFamily(t *testing.T) {
	for _, src := range []string{
		"eval('process.env.API_TOKEN');",
		"(0, eval)('process.env.API_TOKEN');",
		"globalThis.eval(code);",
		"new Function('return process.env.API_KEY')();",
		"Function('return 1')();",
		"import vm from 'node:vm'; vm.runInThisContext(code);",
		"import { runInNewContext } from 'vm'; runInNewContext(code, {});",
		"import vm from 'vm'; new vm.Script(code);",
		"import { Worker } from 'worker_threads'; new Worker(code, { eval: true });",
	} {
		s := lkTS(t, src)
		for _, f := range []obligations.Family{obligations.Env, obligations.Command, obligations.Flag, obligations.Route} {
			if !lkHas(s, f, "code is evaluated from a string") {
				t.Errorf("%s %s: %v", src, f, s.Unresolved)
			}
		}
	}
	// Controls: a local function named `eval`, an `.eval` method of another object.
	for _, src := range []string{
		"function evaluate(eval) { return eval(x); }",
		"redis.eval(script, 0);",
		"new Function();",
		"import { Worker } from 'worker_threads'; new Worker('./w.js', { eval: false });",
	} {
		lkNothing(t, lkTS(t, src))
	}
}

// --- tests/obligations_ts_leaks.rs: the tracked objects that pass from one file to another, end to
// end, through the ledger ---

const lkPackage = `{"name":"t","version":"1.0.0","type":"module"}`

func lkLedger(t *testing.T, files map[string]string) *obligations.Ledger {
	t.Helper()
	all := map[string]string{"package.json": lkPackage}
	for k, v := range files {
		all[k] = v
	}
	return build(t, repo(t, all), core.LangTS)
}

// lkSiteFiles are the files of the unenumerated sites of a family.
func lkSiteFiles(l *obligations.Ledger, f obligations.Family) []string {
	seen := map[string]bool{}
	var out []string
	for _, u := range l.Unresolved {
		if u.Family != f {
			continue
		}
		file := u.Site
		if i := strings.LastIndex(file, ":"); i >= 0 {
			file = file[:i]
		}
		if !seen[file] {
			seen[file] = true
			out = append(out, file)
		}
	}
	sort.Strings(out)
	return out
}

func lkSortedIDs(l *obligations.Ledger, f obligations.Family) []string {
	out := ids(l, f)
	sort.Strings(out)
	return out
}

func lkAllReasons(l *obligations.Ledger, f obligations.Family) []string {
	var out []string
	for _, u := range l.Unresolved {
		if u.Family == f {
			out = append(out, u.Reason)
		}
	}
	return out
}

func TestLeaksAnExportedProgramIsNamedInTheFileThatExtendsItAndFlaggedOnBothSides(t *testing.T) {
	lkPending(t, "cli.go")
	l := lkLedger(t, map[string]string{
		"src/program.js": "import { Command } from \"commander\";\nexport const program = new Command();\nprogram.option(\"--root-flag\");\n",
		"src/cli.js":     "import { program } from \"./program.js\";\nprogram.command(\"build\").option(\"--watch\");\nprogram.parse();\n",
	})
	lkEq(t, "commands", lkSortedIDs(l, obligations.Command), []string{"command:src/cli.js#build"})
	lkEq(t, "flags", lkSortedIDs(l, obligations.Flag), []string{"flag:src/cli.js#build/--watch", "flag:src/program.js#--root-flag"})
	for _, f := range lkCommandFlag {
		lkEq(t, string(f), lkSiteFiles(l, f), []string{"src/cli.js", "src/program.js"})
		if !family(l, f).Completeness.IsOpen() {
			t.Errorf("%s is %s", f, family(l, f).Completeness)
		}
	}
}

func TestLeaksAProgramPassedToARegisterFunctionIsNamedWhereItIsExtended(t *testing.T) {
	lkPending(t, "cli.go")
	l := lkLedger(t, map[string]string{
		"src/cli.js": "import { Command } from \"commander\";\nimport { register } from \"./sub.js\";\nconst program = new Command();\nregister(program);\nprogram.parse();\n",
		"src/sub.js": "export function register(p) {\n  p.command(\"deploy\").option(\"--force\");\n}\n",
	})
	lkEq(t, "commands", lkSortedIDs(l, obligations.Command), []string{"command:src/sub.js#deploy"})
	lkEq(t, "flags", lkSortedIDs(l, obligations.Flag), []string{"flag:src/sub.js#deploy/--force"})
	for _, f := range lkCommandFlag {
		lkEq(t, string(f), lkSiteFiles(l, f), []string{"src/cli.js", "src/sub.js"})
		if !family(l, f).Completeness.IsOpen() {
			t.Errorf("%s is %s", f, family(l, f).Completeness)
		}
	}
}

func TestLeaksAnExportedEnvironmentIsASiteWhereItIsExportedAndNothingIsInventedElsewhere(t *testing.T) {
	lkPending(t, "env.go")
	l := lkLedger(t, map[string]string{
		"src/config.js": "export const env = process.env;\n",
		"src/alias.js":  "const e = process.env;\nexport { e };\n",
		"src/main.js":   "import { env } from \"./config.js\";\nimport { e } from \"./alias.js\";\nconsole.log(env.CROSS_FILE, e.OTHER);\n",
	})
	if got := ids(l, obligations.Env); len(got) != 0 {
		t.Errorf("env %v", got)
	}
	lkEq(t, "env sites", lkSiteFiles(l, obligations.Env), []string{"src/alias.js", "src/config.js"})
	if !family(l, obligations.Env).Completeness.IsOpen() {
		t.Errorf("env is %s", family(l, obligations.Env).Completeness)
	}
}

func TestLeaksProcessHandedToAnotherModuleKeepsEnvCommandAndFlagOpen(t *testing.T) {
	l := lkLedger(t, map[string]string{
		"src/main.js": "import { boot } from \"./boot.js\";\nboot(process);\n",
		"src/boot.js": "export function boot(p) { return p.env.HIDDEN + p.argv[2]; }\n",
	})
	for _, f := range lkEnvCommandFlag {
		lkEq(t, string(f), lkSiteFiles(l, f), []string{"src/main.js"})
		if !family(l, f).Completeness.IsOpen() {
			t.Errorf("%s is %s", f, family(l, f).Completeness)
		}
	}
}

func TestLeaksANamedCommandBuiltInOneFileAndAttachedInAnotherScopesItsFlags(t *testing.T) {
	lkPending(t, "cli.go")
	l := lkLedger(t, map[string]string{
		"src/sub.js": "import { Command } from \"commander\";\nexport function makeSub() {\n  return new Command(\"sub\").option(\"--deep\");\n}\n",
		"src/cli.js": "import { Command } from \"commander\";\nimport { makeSub } from \"./sub.js\";\nconst program = new Command();\nprogram.addCommand(makeSub());\nprogram.parse();\n",
	})
	if got := ids(l, obligations.Command); len(got) != 0 {
		t.Errorf("commands %v", got)
	}
	lkEq(t, "flags", lkSortedIDs(l, obligations.Flag), []string{"flag:src/sub.js#sub/--deep"})
	found := false
	for _, r := range lkAllReasons(l, obligations.Command) {
		found = found || strings.HasPrefix(r, "command sub is declared here but attached elsewhere or nowhere")
	}
	if !found {
		t.Errorf("%v", lkAllReasons(l, obligations.Command))
	}
	for _, f := range lkCommandFlag {
		if !family(l, f).Completeness.IsOpen() {
			t.Errorf("%s is %s", f, family(l, f).Completeness)
		}
	}
}

func TestLeaksAClientFromAnotherPackageIsNeverARoute(t *testing.T) {
	lkPending(t, "routes.go")
	l := lkLedger(t, map[string]string{
		"src/client.js": "import memjs from \"memjs\";\nexport function fetchUser(client, id) {\n  client.get(\"/users/\" + id, (err, v) => v);\n  client.get(\"/cache\", (err, v) => v);\n}\nexport const shared = memjs.createClient();\nshared.get(\"/session\", (err, v) => v);\n",
		"src/api.js":    "import axios from \"axios\";\nexport const load = () => axios.get(\"/api\");\n",
	})
	if got := ids(l, obligations.Route); len(got) != 0 {
		t.Errorf("routes %v", got)
	}
	lkEq(t, "route site files", lkSiteFiles(l, obligations.Route), []string{"src/client.js"})
	// The computed path (`"/users/" + id`) may be a route: it stays a site, like the two literal
	// paths. The fourth is the `memjs` package itself, which the detector cannot classify.
	reasons := lkAllReasons(l, obligations.Route)
	if len(reasons) != 4 || !anyContains(reasons, "package memjs is not one go-anything knows") {
		t.Errorf("%q", reasons)
	}
	if !family(l, obligations.Route).Completeness.IsOpen() {
		t.Errorf("route is %s", family(l, obligations.Route).Completeness)
	}
}
