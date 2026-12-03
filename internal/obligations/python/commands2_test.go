package python

// More rules of the commands-and-flags detectors: sys.argv, click and typer positionals,
// context settings, argparse methods, `prefix_chars`. The port of the matching tests of
// rust-anything's `python/tests.rs`.

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

const argvSiteReason = "sys.argv is read directly"

// argvSites counts the sys.argv sites, which are reported on the flags and on the commands alike.
func argvSites(t *testing.T, source string) int {
	t.Helper()
	count := func(f obligations.Family) int {
		n := 0
		for _, r := range unresolvedReasons(source, f) {
			if r == argvSiteReason {
				n++
			}
		}
		return n
	}
	flags, commands := count(flagFamly), count(cmdFamily)
	if flags != commands {
		t.Errorf("%d flag sites, %d command sites in %s", flags, commands, source)
	}
	return flags
}

func TestArgvGivenToAParserIsNotASite(t *testing.T) {
	for _, call := range []string{
		"parser.parse_args(sys.argv[1:])",
		"parser.parse_args(sys.argv)",
		"parser.parse_known_args(args=sys.argv[1:])",
		"parser.parse_args(argv or sys.argv[1:])",
		"parser.parse_args((sys.argv[1:]))",
		"parser.parse_args(argv if argv else sys.argv[1:])",
	} {
		source := "import argparse, sys\nparser = argparse.ArgumentParser()\nargv = None\n" + call + "\n"
		if n := argvSites(t, source); n != 0 {
			t.Errorf("%s: %d sites", call, n)
		}
	}
	// A parser built elsewhere receives the arguments the same way.
	if n := argvSites(t, "import sys\nbuild_parser().parse_args(sys.argv[1:])\n"); n != 0 {
		t.Errorf("built elsewhere: %d", n)
	}
}

func TestTheProgramNameIsNotAnArgument(t *testing.T) {
	if n := argvSites(t, "import sys\nname = sys.argv[0]\n"); n != 0 {
		t.Errorf("%d", n)
	}
	if n := argvSites(t, "import sys\nprint(sys.argv[0], file=sys.stderr)\n"); n != 0 {
		t.Errorf("%d", n)
	}
}

func TestArgvReadByHandNextToAParserIsASite(t *testing.T) {
	source := `import argparse
import sys

parser = argparse.ArgumentParser()
parser.add_argument('--verbose')
if len(sys.argv) > 3:
    pass
args = parser.parse_args()
`
	if n := argvSites(t, source); n != 1 {
		t.Errorf("argparse: %d", n)
	}
	// The parser's flags stay enumerated.
	expectIDs(t, foundIDs(source, flagFamly), "--verbose")
	click := `import click, sys

@click.command()
@click.option('--a')
def run(a):
    pass

if sys.argv[1] == 'x':
    run()
`
	if n := argvSites(t, click); n != 1 {
		t.Errorf("click: %d", n)
	}
	if n := argvSites(t, "import typer, sys\napp = typer.Typer()\nfirst = sys.argv[1]\n"); n != 1 {
		t.Errorf("typer: %d", n)
	}
}

func TestArgvKeptInANameIsASiteUnlessAParserReadsTheName(t *testing.T) {
	for _, c := range []struct {
		name, source string
		want         int
	}{
		{"consumed", "import argparse, sys\nparser = argparse.ArgumentParser()\nargv = sys.argv[1:]\nargs = parser.parse_args(argv)\n", 0},
		{"parameter", "import argparse, sys\nparser = argparse.ArgumentParser()\n\ndef main(argv=sys.argv[1:]):\n    return parser.parse_args(argv)\n", 0},
		{"forwarded", "import argparse, sys\nparser = argparse.ArgumentParser()\n\ndef main(args):\n    return parser.parse_args(args[1:])\n\nif __name__ == '__main__':\n    main(sys.argv)\n", 0},
		{"unused", "import argparse, sys\nparser = argparse.ArgumentParser()\nargv = sys.argv[1:]\nargs = parser.parse_args()\n", 1},
		{"by hand", "import sys\n\ndef main(args):\n    return args[1]\n\nmain(sys.argv)\n", 1},
		{"other", "import sys\napp = QApplication(sys.argv)\n", 1},
		{"looped", "import sys\nfor a in sys.argv[1:]:\n    print(a)\n", 1},
	} {
		if n := argvSites(t, c.source); n != c.want {
			t.Errorf("%s: %d sites, want %d", c.name, n, c.want)
		}
	}
}

func TestAParameterCalledArgvIsNotSysArgv(t *testing.T) {
	if n := argvSites(t, "from sys import argv\n\ndef main(argv):\n    return argv[1]\n"); n != 0 {
		t.Errorf("%d", n)
	}
}

func TestArgvSiteIsReportedOnceAtItsFirstLine(t *testing.T) {
	source := "import sys\n\na = sys.argv[1]\nb = sys.argv[2]\n"
	line := 0
	for _, u := range run(source).Unresolved {
		if u.Family == flagFamly {
			line = u.Line
			break
		}
	}
	if line != 3 {
		t.Errorf("site at line %d", line)
	}
}

func TestClickArgumentsArePositionalFlags(t *testing.T) {
	source := `import click

@click.group()
def cli():
    pass

@cli.command()
@click.argument('src')
@click.argument('dst', nargs=-1)
@click.option('--force')
def copy(src, dst, force):
    pass

@cli.command()
@click.argument(name_of_it)
def other(x):
    pass

if __name__ == '__main__':
    cli()
`
	expectIDs(t, foundIDs(source, flagFamly), "copy/--force", "copy/<dst...>", "copy/<src>")
	expectDetail(t, source, flagFamly, "<src>", "positional")
	expectIDs(t, unresolvedReasons(source, flagFamly), "argument name is not a string literal")
}

func TestTyperOneCommandWithoutCallbackIsTheProgramAndOtherwiseCommandsAreListed(t *testing.T) {
	one := "import typer\napp = typer.Typer()\n@app.command()\ndef make(path: str): pass\napp()\n"
	expectIDs(t, foundIDs(one, cmdFamily))
	expectIDs(t, foundIDs(one, flagFamly), "<path>")
	expectIDs(t, unresolvedReasons(one, flagFamly))
	// Without `app()` in the file, the application is mounted or run elsewhere: its options
	// carry the command name, and a site says so.
	mounted := "import typer\napp = typer.Typer()\n@app.command()\ndef make(path: str): pass\n"
	expectIDs(t, foundIDs(mounted, cmdFamily))
	expectIDs(t, foundIDs(mounted, flagFamly), "make/<path>")
	for _, f := range []obligations.Family{cmdFamily, flagFamly} {
		expectIDs(t, unresolvedReasons(mounted, f), "typer app app is declared here but run or mounted elsewhere")
	}
	callback := `import typer
app = typer.Typer()

@app.callback()
def main(verbose: bool = False): pass

@app.command()
def make(path: str): pass
`
	expectIDs(t, foundIDs(callback, cmdFamily), "make")
	expectIDs(t, foundIDs(callback, flagFamly), "--verbose", "make/<path>")
	two := `import typer
app = typer.Typer()

@app.command()
def a(x: str): pass

@app.command()
def b(): pass
`
	expectIDs(t, foundIDs(two, cmdFamily), "a", "b")
	expectIDs(t, foundIDs(two, flagFamly), "a/<x>")
}

func TestTyperPositionalsFollowTyperRules(t *testing.T) {
	source := `import typer
from typing import Annotated, List

app = typer.Typer()

@app.command()
def run(
    ctx: typer.Context,
    src,
    dst: Annotated[str, typer.Argument(envvar='DST')],
    mode: str = typer.Argument('x'),
    files: List[str],
    rest: List[str] = typer.Argument(None),
    force: bool = False,
    self_like: int = 3,
):
    pass

app()
`
	expectIDs(t, foundIDs(source, flagFamly),
		"--force", "--self-like", "<dst>", "<files...>", "<src>", "[mode]", "[rest...]")
	expectIDs(t, foundIDs(source, envFamily), "DST")
}

func TestArgparsePositionalsNeedAParser(t *testing.T) {
	known := `import argparse
p = argparse.ArgumentParser()
p.add_argument('path')
p.add_argument('files', nargs='*')
sub = p.add_subparsers()
s = sub.add_parser('go')
s.add_argument('target')
`
	expectIDs(t, foundIDs(known, flagFamly), "<path>", "[files...]", "go/<target>")
	expectIDs(t, foundIDs("options.add_argument('headless')\n", flagFamly))
	expectIDs(t, foundIDs("x.add_argument('--headless')\n", flagFamly), "--headless")
}

func TestPositionalNamesShowWhetherTheyAreRequiredOrRepeated(t *testing.T) {
	argparse := `import argparse
p = argparse.ArgumentParser()
p.add_argument('a')
p.add_argument('b', nargs='?')
p.add_argument('c', nargs='*')
p.add_argument('d', nargs='+')
p.add_argument('e', nargs=2)
`
	expectIDs(t, foundIDs(argparse, flagFamly), "<a>", "<d...>", "<e...>", "[b]", "[c...]")
	click := `import click

@click.group()
def cli(): pass

@cli.command()
@click.argument('a')
@click.argument('b', required=False)
@click.argument('c', default='x')
@click.argument('d', nargs=-1)
@click.argument('e', nargs=-1, required=False)
def run(a, b, c, d, e): pass
`
	expectIDs(t, foundIDs(click, flagFamly), "run/<a>", "run/<d...>", "run/[b]", "run/[c]", "run/[e...]")
}

func TestArgumentFilesAndUnpackedOptionsAreNamedOrReported(t *testing.T) {
	files := "import argparse\np = argparse.ArgumentParser(fromfile_prefix_chars='@')\np.add_argument('--x')\np.parse_args()\n"
	expectIDs(t, foundIDs(files, flagFamly), "--x", "@<file>")
	unpacked := "import argparse\nkw = {}\np = argparse.ArgumentParser()\np.add_argument('--a', **kw)\np.parse_args()\n"
	expectIDs(t, foundIDs(unpacked, flagFamly), "--a")
	expectIDs(t, unresolvedReasons(unpacked, flagFamly),
		"option arguments are unpacked from a value; their names or actions are not known")
}

func TestAParserReceivedFromAnotherModuleNamesItsFlagsAndSaysSo(t *testing.T) {
	source := "from base import parser\nparser.add_argument('--extra')\n"
	expectIDs(t, foundIDs(source, flagFamly), "--extra")
	expectIDs(t, unresolvedReasons(source, flagFamly),
		"flag is added to a parser that is not created in this file; its command is not known")
}

func TestClickContextSettingsAndCommandClassesAreSites(t *testing.T) {
	settings := "import click\n@click.command(context_settings={'ignore_unknown_options': True})\n@click.option('--x')\ndef cli(x): pass\ncli()\n"
	expectIDs(t, foundIDs(settings, flagFamly), "--x")
	expectIDs(t, unresolvedReasons(settings, flagFamly), "context_settings may accept arguments the command does not declare")
	plain := "import click\n@click.command(context_settings={'help_option_names': ['-h']})\ndef cli(): pass\ncli()\n"
	expectIDs(t, unresolvedReasons(plain, flagFamly))
	class := "import click\nfrom mine import Special\n@click.group(cls=Special)\ndef cli(): pass\ncli()\n"
	reason := "command class Special may add or rename commands and options"
	expectIDs(t, unresolvedReasons(class, cmdFamily), reason)
	expectIDs(t, unresolvedReasons(class, flagFamly), reason)
}

func TestTyperContextSettingsAreASite(t *testing.T) {
	source := `import typer
app = typer.Typer()
@app.command(context_settings={'allow_extra_args': True})
def go(): pass
@app.command()
def stop(): pass
app()
`
	expectIDs(t, foundIDs(source, cmdFamily), "go", "stop")
	expectIDs(t, unresolvedReasons(source, flagFamly), "context_settings may accept arguments the command does not declare")
}

func TestAClickCommandRunFromMainIsTheProgram(t *testing.T) {
	source := "import click\n@click.command()\n@click.option('--x')\ndef cli(x): pass\ndef main():\n    cli()\nmain()\n"
	expectIDs(t, foundIDs(source, flagFamly), "--x")
	expectIDs(t, unresolvedReasons(source, cmdFamily))
	expectIDs(t, unresolvedReasons(source, flagFamly))
}

func TestAClickClassThatSuppliesCommandsIsASite(t *testing.T) {
	source := `import click
class Plugins(click.MultiCommand):
    def list_commands(self, ctx):
        return []
    def get_command(self, ctx, name):
        return None
cli = Plugins()
`
	reason := "class Plugins extends click.MultiCommand; the commands and options it supplies are not enumerated"
	for _, f := range []obligations.Family{cmdFamily, flagFamly} {
		found := false
		for _, r := range unresolvedReasons(source, f) {
			found = found || r == reason
		}
		if !found {
			t.Errorf("%s: no site %q", f, reason)
		}
	}
}

func TestReadyMadeClickOptionsAreNamed(t *testing.T) {
	source := `import click
@click.command()
@click.password_option()
@click.confirmation_option(prompt='Sure?')
@click.version_option('1.0')
@click.help_option('--aide')
@click.option('--x')
def cli(password, x): pass
cli()
`
	expectIDs(t, foundIDs(source, flagFamly), "--aide", "--password", "--version", "--x", "--yes")
	expectIDs(t, unresolvedReasons(source, flagFamly))
	unknown := "import click\n@click.command()\n@click.some_future_option()\ndef cli(): pass\ncli()\n"
	expectIDs(t, unresolvedReasons(unknown, flagFamly), "decorator click.some_future_option may add options that are not enumerated")
	// Control: pass_context adds nothing.
	neutral := "import click\n@click.command()\n@click.pass_context\ndef cli(ctx): pass\ncli()\n"
	expectIDs(t, unresolvedReasons(neutral, flagFamly))
}

func TestClickContextSettingsKeysAreReadOneByOne(t *testing.T) {
	help := "import click\n@click.command(context_settings={'help_option_names': ['-h', '--help'], 'show_default': True})\n@click.option('--x')\ndef cli(x): pass\ncli()\n"
	expectIDs(t, foundIDs(help, flagFamly), "--help", "--x")
	expectDetail(t, help, flagFamly, "--help", "-h")
	expectIDs(t, unresolvedReasons(help, flagFamly))
	named := "import click\nCONTEXT_SETTINGS = dict(help_option_names=['-h', '--aide'])\n@click.command(context_settings=CONTEXT_SETTINGS)\ndef cli(): pass\ncli()\n"
	expectIDs(t, foundIDs(named, flagFamly), "--aide")
	expectIDs(t, unresolvedReasons(named, flagFamly))
	for _, c := range []struct{ settings, why string }{
		{"{'token_normalize_func': lambda x: x.lower()}", "token_normalize_func changes how options are matched; the spellings accepted are not enumerated"},
		{"{'some_future_key': 1}", "context_settings key some_future_key is not followed; it may change the options the command accepts"},
		{"make_settings()", "context_settings may accept arguments the command does not declare"},
		{"{'help_option_names': NAMES}", "help_option_names is not a list of string literals"},
	} {
		source := "import click\n@click.command(context_settings=" + c.settings + ")\ndef cli(): pass\ncli()\n"
		expectIDs(t, unresolvedReasons(source, flagFamly), c.why)
	}
	group := "import click\n@click.group(context_settings={'help_option_names': ['-h']})\ndef cli(): pass\n@cli.command()\ndef sub(): pass\ncli()\n"
	expectIDs(t, foundIDs(group, flagFamly), "-h")
	expectIDs(t, unresolvedReasons(group, flagFamly),
		"help_option_names of a group also name the help options of its subcommands; they are not listed there")
}

func TestAnArgparseMethodTheDetectorDoesNotReadIsASite(t *testing.T) {
	source := `import argparse
p = argparse.ArgumentParser()
p.add_argument('--x')
p.set_defaults(x=1)
p.print_help()
p.custom_options()
sub = p.add_subparsers()
sub.add_parser('go')
sub.custom_command()
g = p.add_argument_group('g')
g.add_argument('--y')
g.mystery()
p.parse_args()
`
	expectIDs(t, unresolvedReasons(source, flagFamly),
		"argparse method custom_command() is not followed; it may add options that are not enumerated",
		"argparse method custom_options() is not followed; it may add options that are not enumerated",
		"argparse method mystery() is not followed; it may add options that are not enumerated")
	expectIDs(t, unresolvedReasons(source, cmdFamily),
		"argparse method custom_command() is not followed; it may add options that are not enumerated")
	// Control: the methods with no effect stay silent.
	inert := "import argparse\np = argparse.ArgumentParser()\np.add_argument('--x')\np.set_defaults(x=1)\np.print_usage()\np.format_help()\np.register('type', 'n', int)\np.parse_args()\n"
	expectIDs(t, unresolvedReasons(inert, flagFamly))
	expectIDs(t, foundIDs(inert, flagFamly), "--x")
}

func TestAPrefixCharsOtherThanTheDefaultIsAFlagSiteOnAParserAndOnASubparser(t *testing.T) {
	sites := func(text string) []string {
		return unresolvedReasons("import argparse\np = argparse.ArgumentParser(prog='t')\nsub = p.add_subparsers()\n"+text+"\n", flagFamly)
	}
	other := "options may be written with other prefix characters than `-`; " +
		"what an argument means on the command line is not known"
	// The default written explicitly, or a parser without `prefix_chars`: no site.
	expectIDs(t, sites("sub.add_parser('a', prefix_chars='-')"))
	expectIDs(t, sites("sub.add_parser('a')"))
	// Another set, on a subparser or on the parser: a flag site.
	expectIDs(t, sites("sub.add_parser('a', prefix_chars='-+')"), other)
	expectIDs(t, sites("q = argparse.ArgumentParser(prefix_chars='+')"), other)
	// Unreadable: a site too.
	expectIDs(t, sites("sub.add_parser('a', prefix_chars=CHARS)"),
		"prefix_chars is not a string literal; options are not told from positionals")
}

func TestKeywordArgumentsUnpackedIntoAParserAreAFlagSite(t *testing.T) {
	// A `prefix_chars` can hide in `**kwargs`, on `ArgumentParser(...)` as on `add_parser(...)`.
	reason := "parser options are unpacked from a value; its parents and prefixes are not known"
	one := func(text string) []string {
		return unresolvedReasons("import argparse\nKW = {}\np = argparse.ArgumentParser(prog='t')\nsub = p.add_subparsers()\n"+text+"\n", flagFamly)
	}
	expectIDs(t, one("sub.add_parser('a', **KW)"), reason)
	expectIDs(t, one("q = argparse.ArgumentParser(**KW)"), reason)
	expectIDs(t, one("sub.add_parser('a', help='x')"))
}

// Not needed in a string-compare way, but kept honest: the detail of a flag with aliases.
func TestAliasesOfAFlagGoInItsDetail(t *testing.T) {
	source := "import argparse\np = argparse.ArgumentParser()\np.add_argument('-p', '--port', '-P')\n"
	expectDetail(t, source, flagFamly, "--port", "-p, -P")
	if got := strings.Join(foundIDs(source, flagFamly), ","); got != "--port" {
		t.Errorf("%s", got)
	}
}
