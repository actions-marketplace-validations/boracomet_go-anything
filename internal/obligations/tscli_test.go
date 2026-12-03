package obligations_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// The commands and flags of the TS/JS surface detector (`ts-surface`: commander, yargs,
// util.parseArgs, `process.argv`): port of the parts of rust-anything's src/obligations/ts/tests.rs,
// tests/obligations_ts.rs, tests/obligations_surface.rs and tests/obligations_ts_leaks.rs that are
// about commands and flags. The unit tests read the registered detector's Surface of one file (the
// reference's `run`); the others build a ledger from a temporary repository.

// cliSurface is what the registered `ts-surface` detector reads in one file.
func cliSurface(t *testing.T, path, src string) obligations.Surface {
	t.Helper()
	for _, d := range obligations.DetectorsFor(core.LangTS) {
		if d.Name() == "ts-surface" {
			return d.Detect(&obligations.File{Path: path, Source: []byte(src), Lang: core.LangTS})
		}
	}
	t.Fatal("the detector ts-surface is not registered")
	return obligations.Surface{}
}

func cliRun(t *testing.T, src string) obligations.Surface {
	t.Helper()
	return cliSurface(t, "src/app.ts", src)
}

// items are the found names of a family, sorted, as `scope/name` when the flag has a command.
func cliItems(s obligations.Surface, f obligations.Family) []string {
	out := []string{}
	for _, x := range s.Found {
		if x.Family != f {
			continue
		}
		if x.Scope != "" {
			out = append(out, x.Scope+"/"+x.Name)
		} else {
			out = append(out, x.Name)
		}
	}
	sort.Strings(out)
	return out
}

func cliReasons(s obligations.Surface, f obligations.Family) []string {
	out := []string{}
	for _, u := range s.Unresolved {
		if u.Family == f {
			out = append(out, u.Reason)
		}
	}
	return out
}

func cliDetailOf(s obligations.Surface, f obligations.Family, name string) string {
	for _, x := range s.Found {
		if x.Family == f && x.Name == name {
			return x.Detail
		}
	}
	return "<none>"
}

func cliRecognised(s obligations.Surface, f obligations.Family, lib string) bool {
	for _, r := range s.Recognised {
		if r.Family == f && r.Name == lib {
			return true
		}
	}
	return false
}

func cliSame(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func cliNothingUnresolved(t *testing.T, what string, s obligations.Surface) {
	t.Helper()
	if len(s.Unresolved) != 0 {
		t.Errorf("%s: unresolved %v", what, s.Unresolved)
	}
}

func cliCount(t *testing.T, what string, got []string, want int) {
	t.Helper()
	if len(got) != want {
		t.Errorf("%s: %d reasons %q, want %d", what, len(got), got, want)
	}
}

const cliCommanderSource = `
import { Command, Option } from "commander";
const program = new Command();
program.option("-v, --verbose", "chatty").option("--no-color");
program
  .command("serve <dir> [mode]")
  .alias("s")
  .description("serve")
  .option("-p, --port <number>", "port", "80")
  .requiredOption("-H, --host <name>")
  .addOption(new Option("-t, --token <t>").env("TOKEN").default("x"))
  .action(() => {});
const show = program.command("show");
show.option("-x");
show.option("--long [value]");
program.command("clone", "executable subcommand");
program.version("1.2.3");
program.parse(process.argv);
`

const (
	cliCmd  = obligations.Command
	cliFlag = obligations.Flag
)

// --- commander ---

func TestCommanderCommandsAndScopedFlags(t *testing.T) {
	s := cliRun(t, cliCommanderSource)
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"clone", "serve", "show"})
	cliSame(t, "flags", cliItems(s, cliFlag), []string{
		"--no-color", "--verbose", "--version", "serve/--host", "serve/--port", "serve/--token",
		"serve/<dir>", "serve/[mode]", "show/--long", "show/-x",
	})
	cliSame(t, "env", cliItems(s, obligations.Env), []string{"TOKEN"})
	// `clone` is an executable subcommand: its flags belong to another program.
	cliSame(t, "flag sites", cliReasons(s, cliFlag), []string{"flags of executable subcommand clone are read by another executable"})
	cliSame(t, "command sites", cliReasons(s, cliCmd), []string{})
	cliSame(t, "env sites", cliReasons(s, obligations.Env), []string{})
}

func TestCommanderDetailsCarryArgumentsAliasesAndPlaceholders(t *testing.T) {
	s := cliRun(t, cliCommanderSource)
	for _, c := range []struct {
		f    obligations.Family
		name string
		want string
	}{{cliCmd, "serve", "<dir> [mode]; alias s"}, {cliFlag, "--port", "-p <number>"}, {cliFlag, "--version", "-V"}} {
		if got := cliDetailOf(s, c.f, c.name); got != c.want {
			t.Errorf("detail of %s %s = %q, want %q", c.f, c.name, got, c.want)
		}
	}
	if !cliRecognised(s, cliCmd, "commander") || !cliRecognised(s, cliFlag, "commander") {
		t.Errorf("recognised %v", s.Recognised)
	}
}

func TestCommanderParseOfArgvIsNotUnresolved(t *testing.T) {
	s := cliRun(t, "import { program } from 'commander'; program.parse(process.argv);")
	cliNothingUnresolved(t, "parse(process.argv)", s)
	s = cliRun(t, "import { program } from 'commander'; program.parse(process.argv); const a = process.argv.slice(2);")
	cliCount(t, "flag", cliReasons(s, cliFlag), 1)
	cliCount(t, "command", cliReasons(s, cliCmd), 1)
}

func TestCommanderInACjsFile(t *testing.T) {
	s := cliSurface(t, "bin/cli.cjs", "const { Command } = require('commander');\nconst p = new Command();\np.command('init').option('-f, --force');")
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"init"})
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"init/--force"})
}

func TestCommanderAddCommandNamesASubCommandBuiltHere(t *testing.T) {
	s := cliRun(t, `
        import { Command } from "commander";
        const program = new Command("tool");
        const build = new Command("build");
        build.option("-w, --watch");
        program.addCommand(build);
        program.addCommand(imported);
    `)
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"build"})
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"build/--watch"})
	cliCount(t, "command sites", cliReasons(s, cliCmd), 1)
}

func TestCommanderNonLiteralNamesAreUnresolved(t *testing.T) {
	s := cliRun(t, "import { program } from \"commander\";\nprogram.command(name);\nprogram.command(`x-${y}`).option(\"-a\");\nprogram.option(flags);\nprogram.option(`--${long}`);\n")
	cliSame(t, "commands", cliItems(s, cliCmd), []string{})
	cliCount(t, "command sites", cliReasons(s, cliCmd), 2)
	cliCount(t, "flag sites", cliReasons(s, cliFlag), 3)
}

func TestCommanderOptionObjectInAVariable(t *testing.T) {
	s := cliRun(t, `
        import { Command, Option } from "commander";
        const program = new Command();
        const port = new Option("-p, --port <n>");
        program.addOption(port);
        program.addOption(makeOption());
    `)
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"--port"})
	cliCount(t, "flag sites", cliReasons(s, cliFlag), 1)
}

func TestCommanderShortOnlyFlagKeepsItsShortName(t *testing.T) {
	s := cliRun(t, "import { program } from 'commander'; program.option('-q');")
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"-q"})
}

func TestMethodCallsWithoutCommanderAreNotCommands(t *testing.T) {
	s := cliRun(t, "const x = list.command('a'); list.option('-p'); const y = other.alias('b');")
	if len(s.Found) != 0 {
		t.Errorf("found %v", s.Found)
	}
}

func TestLinesPointAtTheMethodNameOfAChain(t *testing.T) {
	s := cliRun(t, "import { program } from 'commander';\nprogram\n  .command('a')\n  .option('-x');\n")
	var got []string
	for _, f := range s.Found {
		got = append(got, fmt.Sprintf("%s:%d", f.Name, f.Line))
	}
	cliSame(t, "lines", got, []string{"a:3", "-x:4"})
}

func TestNestedCommanderCommandsUseTheSpaceJoinedPathAsNameAndScope(t *testing.T) {
	s := cliRun(t, `
        import { Command } from "commander";
        const program = new Command();
        program.command("remote").command("add <name>").option("--force");
        const remote = program.command("remote2");
        remote.command("rm").option("-f");
        program.command("serve").option("--port <n>");
    `)
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"remote", "remote add", "remote2", "remote2 rm", "serve"})
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"remote add/--force", "remote add/<name>", "remote2 rm/-f", "serve/--port"})
	if got := cliDetailOf(s, cliCmd, "remote add"); got != "<name>" {
		t.Errorf("detail %q", got)
	}
}

func TestAddCommandNamesTheSubCommandUnderItsParent(t *testing.T) {
	s := cliRun(t, `
        import { Command } from "commander";
        const program = new Command("tool");
        const remote = program.command("remote");
        const add = new Command("add");
        add.option("--force");
        remote.addCommand(add);
        const late = new Command("late");
        remote.addCommand(late);
        late.option("-q");
        const top = new Command("top");
        top.option("-x");
        program.addCommand(top);
        program.option("-g");
    `)
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"remote", "remote add", "remote late", "top"})
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"-g", "remote add/--force", "remote late/-q", "top/-x"})
	cliNothingUnresolved(t, "addCommand", s)
}

func TestAddCommandWithAnUnknownParentOrNameIsUnresolvedNotGuessed(t *testing.T) {
	s := cliRun(t, `
        import { Command } from "commander";
        const program = new Command();
        const sub = new Command("sub");
        program.command(dynamic).addCommand(sub);
        program.addCommand(new Command(name));
        program.addCommand(imported);
    `)
	cliSame(t, "commands", cliItems(s, cliCmd), []string{})
	cliCount(t, "command sites", cliReasons(s, cliCmd), 4)
}

func TestACommandVariableBoundTwiceCarriesNoGuessedScope(t *testing.T) {
	s := cliRun(t, "import { program } from 'commander';\nconst sub = program.command('serve');\nsub.option('--port <n>');\nfunction other(sub) { sub.option('--x'); }")
	cliSame(t, "flags", cliItems(s, cliFlag), []string{})
	cliCount(t, "flag sites", cliReasons(s, cliFlag), 2)
	s = cliRun(t, "import { program } from 'commander';\nconst sub = program.command('serve');\nsub.option('--port <n>');")
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"serve/--port"})
}

func cliPositionals(s obligations.Surface) []string {
	out := []string{}
	for _, f := range s.Found {
		if f.Family == cliFlag && f.Detail == "positional" {
			if f.Scope != "" {
				out = append(out, f.Scope+"/"+f.Name)
			} else {
				out = append(out, f.Name)
			}
		}
	}
	return out
}

func TestCommanderPositionalsAreFlagsNamedWithTheirBrackets(t *testing.T) {
	s := cliRun(t, "import { program } from 'commander';\nprogram.argument('<file>', 'input').argument('[dir]');\nprogram.arguments('<a> [b]');\nprogram.command('add <name> [dir]').argument('<items...>');\nprogram.command('rm <id>');")
	cliSame(t, "positionals", cliPositionals(s), []string{"<file>", "[dir]", "<a>", "[b]", "add/<name>", "add/[dir]", "add/<items...>", "rm/<id>"})
	if !cliRecognised(s, cliFlag, "commander") {
		t.Errorf("recognised %v", s.Recognised)
	}
	cliNothingUnresolved(t, "positionals", s)
}

func TestAComputedCommanderArgumentIsUnresolved(t *testing.T) {
	s := cliRun(t, "import { program } from 'commander'; program.argument(spec);")
	cliCount(t, "flag sites", cliReasons(s, cliFlag), 1)
}

func TestCommanderAliasesAndHelpCommandAreListed(t *testing.T) {
	s := cliRun(t, `import { Command } from 'commander';
const program = new Command();
program.command('remove').aliases(['rm', 'uninstall']);
program.command('list').alias('ls');
program.addCommand(new Command('show').alias('s'));
program.helpCommand('assist [command]', 'show assistance');
program.helpOption('-e, --HELP', 'help');
program.parse();`)
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"assist", "list", "remove", "show"})
	for name, want := range map[string]string{"remove": "alias rm; alias uninstall", "show": "alias s", "list": "alias ls"} {
		if got := cliDetailOf(s, cliCmd, name); got != want {
			t.Errorf("detail of %s = %q, want %q", name, got, want)
		}
	}
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"--HELP"})
	cliNothingUnresolved(t, "aliases", s)
}

func TestCommanderComputedAliasesAndUnknownCommandListenersAreSites(t *testing.T) {
	s := cliRun(t, `import { Command } from 'commander';
const program = new Command();
program.command('remove').alias(name);
program.command('list').aliases(names);
program.helpCommand(false);
program.helpOption(false);
program.on('command:*', () => {});
program.on('option:verbose', () => {});
program.parse();`)
	cliSame(t, "command sites", cliReasons(s, cliCmd), []string{
		"command alias is not a string literal",
		"command alias is not a string literal",
		"commands the parser does not declare are handled by a listener, so they are read by hand",
	})
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"list", "remove"})
}

func TestAVeryDeepChainGivesUnresolvedSitesNotACrash(t *testing.T) {
	chain := strings.Repeat(".option('--x')", 300)
	s := cliRun(t, "import { program } from 'commander'; const c = program.command('a')"+chain+";")
	for _, f := range s.Found {
		if f.Name == "--x" && f.Scope == "" {
			t.Errorf("a global --x")
		}
	}
	// Options beyond the bound no longer have a known scope: they are not enumerated.
	if len(cliReasons(s, cliFlag)) == 0 {
		t.Errorf("no site")
	}
	if n := len(cliItems(s, cliFlag)); n >= 300 {
		t.Errorf("%d flags", n)
	}
}

func TestADeepCallChainOfCommanderOptionsIsReadWithoutOverflow(t *testing.T) {
	chain := strings.Repeat(".option('--x')", 5000)
	s := cliRun(t, "import { program } from 'commander';\nprogram"+chain+";")
	if len(cliReasons(s, cliFlag)) == 0 {
		t.Errorf("no site")
	}
}

// --- the file that does not parse ---

func TestAFileThatDoesNotParseNeverPanicsInTheParsers(t *testing.T) {
	_ = cliRun(t, "import { program } from 'commander'; program.command(((( {{{ @@@ .option(")
	_ = cliRun(t, "import yargs from 'yargs'; yargs.command(")
}

// --- yargs ---

func TestYargsCommandsAndFlags(t *testing.T) {
	s := cliRun(t, `
        import yargs from "yargs/yargs";
        import { hideBin } from "yargs/helpers";
        yargs(hideBin(process.argv))
          .option("verbose", { alias: "v", type: "boolean" })
          .options({ out: { alias: ["o"] }, q: {} })
          .boolean("quiet")
          .string(["name", "title"])
          .number("n")
          .count("level")
          .positional("skip", {})
          .command("serve [port]", "serve", (y) => y.option("port", { type: "number" }).boolean("tls"), () => {})
          .command(["build", "b"], "build")
          .command({ command: "lint <file>", aliases: ["l"], builder: { fix: { type: "boolean" } }, handler() {} })
          .command("$0", "default")
          .parse();
    `)
	// `$0` is the default command, not a named command.
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"build", "lint", "serve"})
	cliSame(t, "flags", cliItems(s, cliFlag), []string{
		"--level", "--name", "--out", "--quiet", "--title", "--verbose", "-n", "-q", "<skip>",
		"lint/--fix", "lint/<file>",
		// `.option("port")` describes the positional `[port]` of `serve`, not a flag.
		"serve/--tls", "serve/[port]",
	})
	for _, c := range []struct {
		f    obligations.Family
		name string
		want string
	}{{cliFlag, "--verbose", "-v (boolean)"}, {cliCmd, "build", "alias b"}, {cliCmd, "lint", "<file>; alias l"}} {
		if got := cliDetailOf(s, c.f, c.name); got != c.want {
			t.Errorf("detail of %s %s = %q, want %q", c.f, c.name, got, c.want)
		}
	}
	cliNothingUnresolved(t, "yargs", s)
}

func TestYargsBuilderDeclaredAsAPropertyFunctionScopesItsFlags(t *testing.T) {
	s := cliRun(t, `
        const yargs = require("yargs");
        yargs.command({ command: "run", builder: (y) => y.option("fast", {}), handler: () => {} }).option("global", {});
    `)
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"--global", "run/--fast"})
}

func TestYargsBuilderDeclaredAsAMethodScopesItsFlags(t *testing.T) {
	s := cliRun(t, `
        import yargs from "yargs";
        yargs.command({ command: "run", builder(y) { return y.option("fast", {}); }, handler() {} });
    `)
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"run/--fast"})
}

func TestYargsDynamicSitesAreUnresolved(t *testing.T) {
	s := cliRun(t, `
        import yargs from "yargs";
        yargs.command(serveModule);
        yargs.command(name, "d");
        yargs.command("run", "d", buildRun);
        yargs.commandDir("cmds");
        yargs.option(flagName, {});
        yargs.options(shared);
        yargs.env("APP");
    `)
	cliCount(t, "command sites", cliReasons(s, cliCmd), 3)
	// `commandDir` and the command module also hide the flags they declare.
	cliCount(t, "flag sites", cliReasons(s, cliFlag), 5)
	cliCount(t, "env sites", cliReasons(s, obligations.Env), 1)
}

func TestYargsWithCommandsAndNoFlagsRecognisesFlagToo(t *testing.T) {
	s := cliRun(t, "import yargs from 'yargs'; import { hideBin } from 'yargs/helpers';\nyargs(hideBin(process.argv)).command('serve', 'start', () => {}).parse();")
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"serve"})
	cliSame(t, "flags", cliItems(s, cliFlag), []string{})
	if !cliRecognised(s, cliFlag, "yargs") || !cliRecognised(s, cliCmd, "yargs") {
		t.Errorf("recognised %v", s.Recognised)
	}
	for _, src := range []string{"const y = require('yargs'); y.parse();", "require('yargs')(process.argv.slice(2)).parse();"} {
		s = cliRun(t, src)
		if !cliRecognised(s, cliFlag, "yargs") || !cliRecognised(s, cliCmd, "yargs") {
			t.Errorf("%s: recognised %v", src, s.Recognised)
		}
	}
}

func TestYargsPositionalsComeFromTheCommandAndFromPositional(t *testing.T) {
	s := cliRun(t, "import yargs from 'yargs';\nyargs().command('add <name> [dir]', 'a', (y) => y.positional('name', {}).positional('extra', {})).command('rm [id..]', 'r');")
	cliSame(t, "positionals", cliPositionals(s), []string{"add/<name>", "add/[dir]", "add/<extra>", "rm/[id..]"})
	cliNothingUnresolved(t, "yargs positionals", s)
}

func TestNestedYargsBuildersUseThePathAsNameAndScope(t *testing.T) {
	s := cliRun(t, `
        import yargs from "yargs";
        yargs.command("remote", "r", (y) =>
          y.command("add <name>", "a", (z) => z.option("force", {})).option("verbose", {}));
    `)
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"remote", "remote add"})
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"remote add/--force", "remote add/<name>", "remote/--verbose"})
}

func TestAYargsDefaultCommandIsTopLevel(t *testing.T) {
	s := cliRun(t, `
        import yargs from "yargs";
        yargs(process.argv.slice(2))
          .command("$0 [file]", "default", (y) => y.option("watch", { type: "boolean" }))
          .command(["serve", "s", "$0"], "serve", { port: {} })
          .command("*", "catch-all")
          .parse();
    `)
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"serve"})
	if got := cliDetailOf(s, cliCmd, "serve"); got != "alias s; default command" {
		t.Errorf("detail %q", got)
	}
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"--watch", "[file]", "serve/--port"})
}

func TestYargsKeyMethodsMergeIntoOneFlag(t *testing.T) {
	// Not in the reference's unit tests: the merge of `.option`, `.alias` and `.default` of one key.
	s := cliRun(t, `
        import yargs from "yargs";
        yargs().option("port", { type: "number" }).alias("p", "port").default("port", 80).demandOption("host");
    `)
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"--host", "--port"})
	if got := cliDetailOf(s, cliFlag, "--port"); got != "-p (number)" {
		t.Errorf("detail %q", got)
	}
}

// --- util.parseArgs ---

func TestParseArgsOptionsBecomeFlags(t *testing.T) {
	s := cliRun(t, `
        import { parseArgs } from "node:util";
        const { values } = parseArgs({
          args: process.argv.slice(2),
          options: { verbose: { type: "boolean", short: "v" }, out: { type: "string" } },
        });
    `)
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"--out", "--verbose"})
	if got := cliDetailOf(s, cliFlag, "--verbose"); got != "-v (boolean)" {
		t.Errorf("detail %q", got)
	}
	cliNothingUnresolved(t, "parseArgs", s)
}

func TestParseArgsThroughTheModuleAndWithDynamicOptions(t *testing.T) {
	s := cliRun(t, `
        const util = require("util");
        util.parseArgs({ options });
        util.parseArgs({ options: { ...base, a: {} } });
    `)
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"--a"})
	cliCount(t, "flag sites", cliReasons(s, cliFlag), 2)
}

func TestParseArgsWithoutTheUtilImportIsIgnored(t *testing.T) {
	s := cliRun(t, "parseArgs({ options: { x: {} } });")
	if len(s.Found) != 0 {
		t.Errorf("found %v", s.Found)
	}
}

func TestParseArgsWithoutPositionalsRecognisesCommandAndFlag(t *testing.T) {
	for _, src := range []string{
		"import { parseArgs } from 'node:util'; parseArgs({ options: { a: { type: 'boolean' } } });",
		"import { parseArgs } from 'node:util'; parseArgs({ allowPositionals: false, options: {} });",
		"import { parseArgs } from 'node:util'; parseArgs();",
	} {
		s := cliRun(t, src)
		if !cliRecognised(s, cliFlag, "parseArgs") || !cliRecognised(s, cliCmd, "parseArgs") {
			t.Errorf("%s: recognised %v", src, s.Recognised)
		}
		if r := cliReasons(s, cliCmd); len(r) != 0 {
			t.Errorf("%s: command sites %q", src, r)
		}
	}
}

func TestParseArgsWithPositionalsOrUnknownOnesLeavesCommandsUnresolved(t *testing.T) {
	for _, src := range []string{
		"import { parseArgs } from 'node:util'; parseArgs({ allowPositionals: true, options: {} });",
		"import { parseArgs } from 'node:util'; parseArgs({ allowPositionals: flag, options: {} });",
		"import { parseArgs } from 'node:util'; parseArgs({ ...base, options: {} });",
		"import { parseArgs } from 'node:util'; parseArgs(config);",
	} {
		s := cliRun(t, src)
		if !cliRecognised(s, cliFlag, "parseArgs") || cliRecognised(s, cliCmd, "parseArgs") {
			t.Errorf("%s: recognised %v", src, s.Recognised)
		}
		cliSame(t, src, cliReasons(s, cliCmd), []string{"positionals of parseArgs are read by hand"})
	}
}

func TestParseArgsStrictFalseAndTokensAreSites(t *testing.T) {
	// Not in the reference's unit tests: the sites of `strict: false` and `tokens`.
	s := cliRun(t, "import { parseArgs } from 'util'; parseArgs({ strict: false, tokens: true, options: { a: {} } });")
	cliSame(t, "flag sites", cliReasons(s, cliFlag), []string{
		"the parser accepts arguments it does not declare, so they are read by hand",
		"parseArgs tokens are read by hand",
	})
	// Without `strict`, positionals are allowed by default.
	cliSame(t, "command sites", cliReasons(s, cliCmd), []string{"positionals of parseArgs are read by hand"})
}

// --- the libraries in play ---

func TestRecognisedNamesTheParserLibraryConsistently(t *testing.T) {
	// The reference's test also covers the routes and the environment, which other files read.
	s := cliRun(t, "import { parseArgs } from 'util';\nparseArgs({options:{a:{}}});\n")
	if !cliRecognised(s, cliFlag, "parseArgs") {
		t.Errorf("recognised %v", s.Recognised)
	}
}

func TestCommanderWithFlagsAndNoSubcommandRecognisesCommandToo(t *testing.T) {
	s := cliRun(t, "import { program } from 'commander'; program.option('--port <n>'); program.parse();")
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"--port"})
	cliSame(t, "commands", cliItems(s, cliCmd), []string{})
	if !cliRecognised(s, cliCmd, "commander") || !cliRecognised(s, cliFlag, "commander") {
		t.Errorf("recognised %v", s.Recognised)
	}
}

func TestCommanderInUseWithNothingDeclaredIsRecognised(t *testing.T) {
	for _, src := range []string{
		"import { Command } from 'commander'; const p = new Command(); p.parse();",
		"import { createCommand } from 'commander'; const p = createCommand();",
		"import { program } from 'commander'; program.parse();",
		"const { program } = require('commander'); program.parse();",
		"require('commander').program.parse();",
		"import * as c from 'commander'; export default c;",
	} {
		s := cliRun(t, src)
		if !cliRecognised(s, cliCmd, "commander") || !cliRecognised(s, cliFlag, "commander") {
			t.Errorf("%s: recognised %v", src, s.Recognised)
		}
	}
}

func TestAnImportAloneRecognisesNothing(t *testing.T) {
	for _, src := range []string{
		"import { Command } from 'commander'; let c: Command; type T = Command;",
		"import { Command } from 'commander'; function run(c: Command) {} export { Command };",
		"export { program } from 'commander';",
		"import yargs from 'yargs';",
		"import type { Argv } from 'yargs'; function f(a: Argv) {}",
		"const program = require('commander');",
	} {
		s := cliRun(t, src)
		if len(s.Recognised) != 0 || len(s.Found) != 0 || len(s.Unresolved) != 0 {
			t.Errorf("%s: recognised %v found %v unresolved %v", src, s.Recognised, s.Found, s.Unresolved)
		}
	}
}

// --- arguments read by hand, parsers without a detector ---

func TestRawArgvIsUnresolvedWithoutAParser(t *testing.T) {
	for _, src := range []string{
		"const [, , cmd] = process.argv;",
		"const first = process.argv[2];",
		"const args = process.argv.slice(2);",
		"const { argv } = process;",
		"const a = Deno.args;",
		"import { argv } from 'node:process'; const a = argv.slice(2);",
		"const b = Bun.argv;",
	} {
		s := cliRun(t, src)
		cliCount(t, src, cliReasons(s, cliFlag), 1)
	}
	s := cliRun(t, "const a = process.argv.slice(2);")
	cliSame(t, "flag", cliReasons(s, cliFlag), []string{"process.argv is read directly"})
	cliSame(t, "command", cliReasons(s, cliCmd), []string{"process.argv is read directly"})
}

func TestArgvInStringsAndCommentsDoesNotMatch(t *testing.T) {
	s := cliRun(t, "// process.argv\nconst t = 'process.argv';")
	cliNothingUnresolved(t, "strings", s)
}

func TestArgvGivenToParseArgsIsNotUnresolved(t *testing.T) {
	s := cliRun(t, "import { parseArgs } from 'util'; parseArgs({ args: process.argv.slice(2), options: {} });")
	cliNothingUnresolved(t, "parseArgs args", s)
}

func TestRawArgumentReasonsNameTheirSourceUnderCommandAndFlag(t *testing.T) {
	for _, c := range [][2]string{
		{"const a = Deno.args;", "Deno.args is read directly"},
		{"const b = Bun.argv;", "Bun.argv is read directly"},
		{"const c = process.argv;", "process.argv is read directly"},
		{"import meow from 'meow';", "arguments are parsed by meow, which has no detector"},
	} {
		s := cliRun(t, c[0])
		cliSame(t, c[0]+" flag", cliReasons(s, cliFlag), []string{c[1]})
		cliSame(t, c[0]+" command", cliReasons(s, cliCmd), []string{c[1]})
	}
}

func TestParsersWithoutADetectorAreReportedOnceAtTheImport(t *testing.T) {
	s := cliRun(t, "import minimist from 'minimist';\nimport type { X } from 'minimist';\nconst a = minimist(process.argv.slice(2));")
	reason := "arguments are parsed by minimist, which has no detector"
	var got []string
	for _, u := range s.Unresolved {
		got = append(got, fmt.Sprintf("%s:%d:%s", u.Family, u.Line, u.Reason))
	}
	cliSame(t, "sites", got, []string{
		"flag:1:" + reason, "command:1:" + reason,
		// An argv passed to a function we do not read is also a hand-read.
		"flag:3:process.argv is read directly", "command:3:process.argv is read directly",
	})
	for _, pkg := range []string{"meow", "cac", "arg", "command-line-args", "oclif", "@oclif/core", "clipanion", "citty", "sade", "mri", "caporal"} {
		s := cliRun(t, fmt.Sprintf("import x from '%s/sub';", pkg))
		cliSame(t, pkg, cliReasons(s, cliFlag), []string{fmt.Sprintf("arguments are parsed by %s, which has no detector", pkg)})
	}
}

func TestArgvReadByHandNextToAParserIsReported(t *testing.T) {
	for _, src := range []string{
		"import { program } from 'commander'; if (process.argv[2] === 'doctor') {} program.parse(process.argv);",
		"import { program } from 'commander'; const a = process.argv.includes('--x'); program.parse();",
		"import { program } from 'commander'; for (const x of process.argv) {} program.parse();",
		"import { program } from 'commander'; const [, , c] = process.argv; program.parse();",
		"import { program } from 'commander'; const { argv } = process; program.parse();",
		"import { program } from 'commander'; run(process.argv); program.parse();",
		"import { program } from 'commander'; const a = process.argv.indexOf('x'); program.parse();",
		"import yargs from 'yargs'; const n = process.argv[3]; yargs().parse();",
		"import { parseArgs } from 'node:util'; const n = Bun.argv[2]; parseArgs({});",
		"import { program } from 'commander'; const n = Deno.args[0]; program.parse();",
	} {
		s := cliRun(t, src)
		cliCount(t, src+" (commands)", cliReasons(s, cliCmd), 1)
		cliCount(t, src+" (flags)", cliReasons(s, cliFlag), 1)
	}
}

func TestArgvGivenToTheParserOrExecutableSlotsAreNotSites(t *testing.T) {
	for _, src := range []string{
		"import { program } from 'commander'; program.parse(process.argv);",
		"import { program } from 'commander'; program.parse(process.argv.slice(2), { from: 'user' });",
		"import { program } from 'commander'; await program.parseAsync(process.argv);",
		"import { Command } from 'commander'; const p = new Command(); p.command('x'); p.parse(process.argv);",
		"import yargs from 'yargs'; import { hideBin } from 'yargs/helpers'; yargs(hideBin(process.argv)).parse();",
		"import yargs from 'yargs'; yargs(process.argv.slice(2)).parse();",
		"import yargs from 'yargs'; const y = yargs(); y.parse(process.argv.slice(2));",
		"const yargs = require('yargs'); yargs(process.argv.slice(2)).argv;",
		"import { parseArgs } from 'node:util'; parseArgs({ args: process.argv.slice(2), options: {} });",
		"import { program } from 'commander'; const exe = process.argv[0]; const script = process.argv[1]; program.parse();",
	} {
		s := cliRun(t, src)
		for _, r := range cliReasons(s, cliCmd) {
			if r == "process.argv is read directly" {
				t.Errorf("%s: command site %q", src, r)
			}
		}
		if r := cliReasons(s, cliFlag); len(r) != 0 {
			t.Errorf("%s: flag sites %q", src, r)
		}
	}
}

func TestArgvGivenToSomethingElseThanTheParserIsASite(t *testing.T) {
	for _, src := range []string{
		"import { program } from 'commander'; JSON.parse(process.argv[2]); program.parse();",
		"import { program } from 'commander'; other.parse(process.argv); program.parse();",
	} {
		s := cliRun(t, src)
		cliSame(t, src, cliReasons(s, cliFlag), []string{"process.argv is read directly"})
	}
}

func TestProgramArgsReadByHandIsASite(t *testing.T) {
	// Not in the reference's unit tests: commander's `.args` and `.rawArgs`.
	s := cliRun(t, "import { program } from 'commander'; program.parse(); const rest = program.args; const raw = program.rawArgs;")
	cliSame(t, "flag sites", cliReasons(s, cliFlag), []string{
		"arguments the parser does not declare are read from .args by hand",
		"arguments the parser does not declare are read from .rawArgs by hand",
	})
}

func TestAnOptionsBuilderOrAParserHandedInIsReadAsReceived(t *testing.T) {
	// Not in the reference's unit tests: a declaration on a parser that comes from a parameter.
	s := cliRun(t, "import { Command } from 'commander';\nexport function register(program: Command) {\n  program.command('x');\n  program.option('-a');\n}\n")
	// One site per line: the `.command` and the `.option` are two declarations.
	cliSame(t, "command sites", cliReasons(s, cliCmd), []string{cliReceivedReason, cliReceivedReason})
	cliSame(t, "flag sites", cliReasons(s, cliFlag), []string{cliReceivedReason, cliReceivedReason})
	cliSame(t, "commands", cliItems(s, cliCmd), []string{"x"})
	cliSame(t, "flags", cliItems(s, cliFlag), []string{"-a"})
}

const cliReceivedReason = "the parser object comes from a parameter or another module, so the command its declarations belong to is decided elsewhere"

// --- the ledger: families are open or closed by what the detector saw ---

const cliAppSource = `import { Command, Option } from "commander";

const program = new Command();

program
  .name("tool")
  .option("-v, --verbose", "print more")
  .option("--no-color", "disable colours");

program
  .command("serve <dir>")
  .alias("s")
  .description("serve a directory")
  .option("-p, --port <number>", "port to listen on", process.env.PORT ?? "8080")
  .addOption(new Option("-H, --host <name>").env("TOOL_HOST"))
  .action((dir: string) => {
    console.log(dir, process.env.NODE_ENV);
  });

const build = program.command("build");
build.option("-w, --watch");
build.option("--out <dir>");

program.parse(process.argv);
`

func TestACommanderAppListsEveryCommandAndFlag(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{"src/cli.ts": cliAppSource}), core.LangTS)
	cliSame(t, "commands", ids(l, cliCmd), []string{"command:src/cli.ts#build", "command:src/cli.ts#serve"})
	cliSame(t, "flags", ids(l, cliFlag), []string{
		"flag:src/cli.ts#--no-color", "flag:src/cli.ts#--verbose", "flag:src/cli.ts#build/--out",
		"flag:src/cli.ts#build/--watch", "flag:src/cli.ts#serve/--host", "flag:src/cli.ts#serve/--port",
		// A positional is a flag named with its angle brackets.
		"flag:src/cli.ts#serve/<dir>",
	})
	for _, o := range l.Obligations {
		switch o.ID {
		case "command:src/cli.ts#serve":
			if o.Site != "src/cli.ts:11" || o.Detail == nil || *o.Detail != "<dir>; alias s" {
				t.Errorf("serve: %s %v", o.Site, o.Detail)
			}
		case "flag:src/cli.ts#serve/--port":
			if o.Name != "--port" || o.Site != "src/cli.ts:14" || o.Detail == nil || *o.Detail != "-p <number>" {
				t.Errorf("port: %s %s %v", o.Name, o.Site, o.Detail)
			}
		case "flag:src/cli.ts#serve/<dir>":
			if o.Detail == nil || *o.Detail != "positional" {
				t.Errorf("<dir>: %v", o.Detail)
			}
		case "flag:src/cli.ts#--verbose":
			if o.Site != "src/cli.ts:7" {
				t.Errorf("--verbose at %s", o.Site)
			}
		case "flag:src/cli.ts#build/--watch":
			if o.Site != "src/cli.ts:21" {
				t.Errorf("--watch at %s", o.Site)
			}
		}
	}
	for _, f := range []obligations.Family{cliCmd, cliFlag} {
		if got := family(l, f).Completeness; got != obligations.Enumerated {
			t.Errorf("%s is %s", f, got)
		}
		for _, u := range sitesOf(l, f) {
			t.Errorf("%s site %s", f, u)
		}
	}
}

func TestRawArgvLeavesCommandsAndFlagsUnknown(t *testing.T) {
	// The commands and flags of tests/obligations_ts.rs's raw fixture (its routes belong to the
	// route detector).
	l := build(t, tsRepo(t, map[string]string{"src/main.js": `const http = require("http");

const args = process.argv.slice(2);
const port = Number(args[0] || 8080);

http
  .createServer((req, res) => {
    res.end(req.url === "/ping" ? "pong" : "not found");
  })
  .listen(port);
`}), core.LangTS)
	for _, f := range []obligations.Family{cliCmd, cliFlag} {
		if got := family(l, f).Completeness; got != obligations.Unknown {
			t.Errorf("%s is %s", f, got)
		}
		cliSame(t, string(f)+" sites", sitesOf(l, f), []string{"src/main.js:3 process.argv is read directly"})
	}
}

func TestTheCliFixtureReadsArgvByHandSoItsSurfaceIsUnknown(t *testing.T) {
	l, err := obligations.Build("../../testdata/fixtures/analyze/cli/ts", obligations.Options{Lang: core.LangTS})
	if err != nil {
		t.Fatal(err)
	}
	if l.Shape != "cli" {
		t.Errorf("shape %s", l.Shape)
	}
	for _, f := range []obligations.Family{cliCmd, cliFlag} {
		if got := family(l, f).Completeness; got != obligations.Unknown {
			t.Errorf("%s is %s", f, got)
		}
	}
	cliSame(t, "flag sites", sitesOf(l, cliFlag), []string{"tcli.js:51 process.argv is read directly"})
	cliSame(t, "commands", ids(l, cliCmd), nil)
}

func TestArgvReadByHandNextToAParserKeepsCommandsAndFlagsFromComplete(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{"src/cli.ts": `import { Command } from 'commander';
if (process.argv[2] === 'doctor') { console.log('ok'); }
const program = new Command();
program.command('build').option('--out <dir>');
program.parse(process.argv);
`}), core.LangTS)
	cliSame(t, "commands", ids(l, cliCmd), []string{"command:src/cli.ts#build"})
	cliSame(t, "flags", ids(l, cliFlag), []string{"flag:src/cli.ts#build/--out"})
	for _, f := range []obligations.Family{cliCmd, cliFlag} {
		if got := family(l, f).Completeness; got != obligations.Partial {
			t.Errorf("%s is %s", f, got)
		}
		// The read on line 2 is a site; `program.parse(process.argv)` is not one.
		cliSame(t, string(f)+" sites", sitesOf(l, f), []string{"src/cli.ts:2 process.argv is read directly"})
	}
}

func TestANamedCommandBuiltInOneFileAndAttachedInAnotherScopesItsFlags(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/sub.js": "import { Command } from \"commander\";\nexport function makeSub() {\n  return new Command(\"sub\").option(\"--deep\");\n}\n",
		"src/cli.js": "import { Command } from \"commander\";\nimport { makeSub } from \"./sub.js\";\nconst program = new Command();\nprogram.addCommand(makeSub());\nprogram.parse();\n",
	}), core.LangTS)
	cliSame(t, "commands", ids(l, cliCmd), nil)
	cliSame(t, "flags", ids(l, cliFlag), []string{"flag:src/sub.js#sub/--deep"})
	if !anyContains(sitesOf(l, cliCmd), "command sub is declared here but attached elsewhere or nowhere") {
		t.Errorf("command sites %v", sitesOf(l, cliCmd))
	}
	if !family(l, cliCmd).Completeness.IsOpen() || !family(l, cliFlag).Completeness.IsOpen() {
		t.Errorf("command %s flag %s", family(l, cliCmd).Completeness, family(l, cliFlag).Completeness)
	}
}

func TestACommanderCliThatDeclaresNothingIsNoneFoundAndAParserNobodyReadsIsUnknown(t *testing.T) {
	// A parser read in full with no site declares nothing visible: none-found. A file with no
	// detector for its parser stays open.
	l := build(t, tsRepo(t, map[string]string{"src/cli.ts": "import { program } from 'commander';\nprogram.parse(process.argv);\n"}), core.LangTS)
	for _, f := range []obligations.Family{cliCmd, cliFlag} {
		if got := family(l, f).Completeness; got != obligations.NoneFound {
			t.Errorf("commander with nothing declared: %s is %s", f, got)
		}
	}
	l = build(t, tsRepo(t, map[string]string{"src/cli.ts": "import meow from 'meow';\nconst c = meow('help');\n"}), core.LangTS)
	for _, f := range []obligations.Family{cliCmd, cliFlag} {
		if got := family(l, f).Completeness; !got.IsOpen() {
			t.Errorf("meow: %s is %s", f, got)
		}
	}
}
