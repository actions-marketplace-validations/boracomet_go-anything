package python

// Rules of the commands-and-flags detectors (argparse, click, typer, sys.argv), on small
// snippets of code: the port of the matching tests of rust-anything's `python/tests.rs`.
// They call `surface` (python.rs), as the reference's do.

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

func run(source string) obligations.Surface { return surface("app.py", source) }

// foundIDs are the items found for a family, `scope/name`, sorted.
func foundIDs(source string, family obligations.Family) []string {
	out := []string{}
	for _, f := range run(source).Found {
		if f.Family != family {
			continue
		}
		if f.Scope != "" {
			out = append(out, f.Scope+"/"+f.Name)
		} else {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

// unresolvedReasons are the reasons of the unenumerated sites of a family, sorted.
func unresolvedReasons(source string, family obligations.Family) []string {
	out := []string{}
	for _, u := range run(source).Unresolved {
		if u.Family == family {
			out = append(out, u.Reason)
		}
	}
	sort.Strings(out)
	return out
}

// detailOf is the detail of the first item of a family with this name; ok is false when there is
// none or it has no detail.
func detailOf(source string, family obligations.Family, name string) (string, bool) {
	for _, f := range run(source).Found {
		if f.Family == family && f.Name == name {
			return f.Detail, f.Detail != ""
		}
	}
	return "", false
}

func expectIDs(t *testing.T, got []string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func expectDetail(t *testing.T, source string, family obligations.Family, name, want string) {
	t.Helper()
	got, ok := detailOf(source, family, name)
	if want == "" {
		if ok {
			t.Errorf("%s: detail %q, want none", name, got)
		}
		return
	}
	if !ok || got != want {
		t.Errorf("%s: detail %q (present %v), want %q", name, got, ok, want)
	}
}

const (
	cmdFamily = obligations.Command
	flagFamly = obligations.Flag
	envFamily = obligations.Env
)

const argparseSource = `import argparse

parser = argparse.ArgumentParser(prog='tool')
parser.add_argument('-v', '--verbose', action='store_true')
parser.add_argument('path')
sub = parser.add_subparsers(dest='cmd')
serve = sub.add_parser('serve', aliases=['s', 'run'])
serve.add_argument('-p', '--port', type=int)
serve.add_argument('--host')
build = sub.add_parser('build')
group = build.add_mutually_exclusive_group()
group.add_argument('--fast', action='store_true')
build.add_argument('-q')
`

func TestArgparseCommandsFlagsAndScopes(t *testing.T) {
	expectIDs(t, foundIDs(argparseSource, cmdFamily), "build", "serve")
	expectIDs(t, foundIDs(argparseSource, flagFamly),
		"--verbose", "<path>", "build/--fast", "build/-q", "serve/--host", "serve/--port")
	expectIDs(t, unresolvedReasons(argparseSource, flagFamly))
	expectIDs(t, unresolvedReasons(argparseSource, cmdFamily))
	expectDetail(t, argparseSource, cmdFamily, "serve", "aliases: s, run")
	expectDetail(t, argparseSource, flagFamly, "--port", "-p")
	rec := map[obligations.Recognised]bool{}
	for _, r := range run(argparseSource).Recognised {
		rec[r] = true
	}
	if !rec[obligations.Recognised{Family: cmdFamily, Name: "argparse"}] || !rec[obligations.Recognised{Family: flagFamly, Name: "argparse"}] {
		t.Errorf("recognised %v", rec)
	}
}

func TestArgparseNamesResolveThroughAliasesAndFromImports(t *testing.T) {
	source := `import argparse as ap
from argparse import ArgumentParser as AP, BooleanOptionalAction
p = ap.ArgumentParser()
p.add_argument('--a')
q = AP()
q.add_argument('--color', action=BooleanOptionalAction)
`
	expectIDs(t, foundIDs(source, flagFamly), "--a", "--color")
	source = "import argparse\np = argparse.ArgumentParser()\np.add_argument('--color', action=argparse.BooleanOptionalAction)\n"
	expectDetail(t, source, flagFamly, "--color", "--no-color")
}

func TestNestedSubparsersAndChainedCallsKeepTheirScope(t *testing.T) {
	source := `import argparse
p = argparse.ArgumentParser()
sub = p.add_subparsers()
remote = sub.add_parser('remote')
rsub = remote.add_subparsers()
rsub.add_parser('add').add_argument('--tags')
sub.add_parser('log').add_argument('-n')
`
	expectIDs(t, foundIDs(source, cmdFamily), "log", "remote", "remote add")
	expectIDs(t, foundIDs(source, flagFamly), "log/-n", "remote add/--tags")
}

func TestAParserStoredOnSelfIsFollowed(t *testing.T) {
	source := `import argparse
class Cli:
    def __init__(self):
        self.parser = argparse.ArgumentParser()
        self.parser.add_argument('--debug')
`
	expectIDs(t, foundIDs(source, flagFamly), "--debug")
	expectIDs(t, unresolvedReasons(source, flagFamly))
}

func TestFlagsAddedToAParserParameterAreGlobalAndUnresolvedOncePerFunction(t *testing.T) {
	source := `import argparse
def common(parser):
    parser.add_argument('--one')
    parser.add_argument('--two')
def other(p):
    p.add_argument('--three')
`
	expectIDs(t, foundIDs(source, flagFamly), "--one", "--three", "--two")
	reasons := unresolvedReasons(source, flagFamly)
	if len(reasons) != 2 || !strings.Contains(reasons[0], "passed as a parameter; its command is not known") {
		t.Errorf("%q", reasons)
	}
}

func TestACommandRegisteredThroughASubparsersParameterIsFound(t *testing.T) {
	source := `def register(sub):
    p = sub.add_parser('init')
    p.add_argument('--force')
`
	expectIDs(t, foundIDs(source, cmdFamily), "init")
	expectIDs(t, foundIDs(source, flagFamly), "init/--force")
}

func TestNonLiteralArgparseNamesAreUnresolved(t *testing.T) {
	source := `import argparse
p = argparse.ArgumentParser()
for name in names:
    p.add_argument(f'--{name}')
p.add_argument(*spec)
sub = p.add_subparsers()
sub.add_parser(command_name)
`
	expectIDs(t, foundIDs(source, flagFamly))
	if n := len(unresolvedReasons(source, flagFamly)); n != 2 {
		t.Errorf("flag sites %d", n)
	}
	if n := len(unresolvedReasons(source, cmdFamily)); n != 1 {
		t.Errorf("command sites %d", n)
	}
}

func TestPositionalArgumentsAreFlagsAndUnrelatedAddArgumentCallsAreSkipped(t *testing.T) {
	source := "import argparse\np = argparse.ArgumentParser()\np.add_argument('path', nargs='?')\n"
	expectIDs(t, foundIDs(source, flagFamly), "[path]")
	expectDetail(t, source, flagFamly, "[path]", "positional")
	expectIDs(t, foundIDs("x.add_argument('name')\n", flagFamly))
	expectIDs(t, unresolvedReasons("x.add_argument(name)\n", flagFamly))
}

func TestAPositionalThatTakesTheRestOfTheLineIsMarkedInItsDetail(t *testing.T) {
	source := `import argparse
from argparse import PARSER
p = argparse.ArgumentParser()
p.add_argument('a', nargs=argparse.REMAINDER)
p.add_argument('b', nargs='...')
p.add_argument('c', nargs=PARSER)
p.add_argument('d', nargs='A...')
p.add_argument('e', nargs='*')
p.add_argument('f', nargs='?')
p.add_argument('g', nargs='+')
p.add_argument('h', nargs=2)
p.add_argument('i')
p.add_argument('j', nargs=None)
p.add_argument('k', nargs=argparse.ZERO_OR_MORE)
`
	for _, name := range []string{"[a...]", "[b...]", "<c...>", "<d...>"} {
		expectDetail(t, source, flagFamly, name, "positional remainder")
	}
	for _, name := range []string{"[e...]", "[f]", "<g...>", "<h...>", "<i>", "<j>", "[k...]"} {
		expectDetail(t, source, flagFamly, name, "positional")
	}
}

func TestAnOptionThatTakesTheRestOfTheLineSaysSoInItsDetail(t *testing.T) {
	source := `import argparse
from argparse import PARSER
N = compute()
p = argparse.ArgumentParser()
p.add_argument('--a', nargs=argparse.REMAINDER)
p.add_argument('-b', '--bee', nargs='...')
p.add_argument('--c', nargs=PARSER)
p.add_argument('--d', nargs='A...')
p.add_argument('--e', nargs=N)
p.add_argument('--f', nargs=argparse.SUPPRESS)
p.add_argument('--g', nargs='*')
p.add_argument('--h', nargs='?')
p.add_argument('--i', nargs='+')
p.add_argument('--j', nargs=2)
p.add_argument('--k')
p.add_argument('--l', nargs=None)
p.add_argument('--m', nargs=argparse.ZERO_OR_MORE)
p.add_argument('--n', action=argparse.BooleanOptionalAction, nargs='...')
`
	for _, name := range []string{"--a", "--c", "--d", "--e", "--f"} {
		expectDetail(t, source, flagFamly, name, "takes the rest of the line")
	}
	// Aliases stay first, the segment comes after them.
	expectDetail(t, source, flagFamly, "--bee", "-b; takes the rest of the line")
	expectDetail(t, source, flagFamly, "--n", "--no-n; takes the rest of the line")
	for _, name := range []string{"--g", "--h", "--i", "--j", "--k", "--l", "--m"} {
		expectDetail(t, source, flagFamly, name, "")
	}
}

func TestAnOptionThatTakesTheRestOfTheLineKeepsItsMarkThroughParentsAndSubcommands(t *testing.T) {
	source := `import argparse
common = argparse.ArgumentParser(add_help=False)
common.add_argument('--rest', nargs=argparse.REMAINDER)
p = argparse.ArgumentParser()
sub = p.add_subparsers()
build = sub.add_parser('build', parents=[common])
remote = sub.add_parser('remote')
rsub = remote.add_subparsers()
rsub.add_parser('add').add_argument('--tail', nargs='...')
rsub.add_parser('rm').add_argument('--tail', nargs='*')
p.parse_args()
`
	marks := map[string]string{}
	for _, f := range run(source).Found {
		if f.Family == flagFamly {
			marks[f.Scope+"/"+f.Name] = f.Detail
		}
	}
	const rest = "takes the rest of the line"
	for id, want := range map[string]string{"build/--rest": rest, "remote add/--tail": rest, "remote rm/--tail": ""} {
		got, ok := marks[id]
		if !ok {
			t.Errorf("%s not in %v", id, marks)
		}
		if got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}

func TestANargsTheDetectorCannotReadMayTakeTheRestOfTheLine(t *testing.T) {
	source := `import argparse
N = compute()
p = argparse.ArgumentParser()
p.add_argument('a', nargs=N)
p.add_argument('b', nargs=argparse.SUPPRESS)
`
	expectDetail(t, source, flagFamly, "<a>", "positional remainder")
	expectDetail(t, source, flagFamly, "<b>", "positional remainder")
}

func TestArgparseTextInStringsAndCommentsIsNotCode(t *testing.T) {
	source := "import argparse\n# parser.add_argument('--commented')\nDOC = \"parser.add_argument('--quoted')\"\n"
	expectIDs(t, foundIDs(source, flagFamly))
}

func TestParseArgsOfSysArgvInAnArgparseFileIsNotUnresolved(t *testing.T) {
	source := "import argparse, sys\np = argparse.ArgumentParser()\nargs = p.parse_args(sys.argv[1:])\n"
	expectIDs(t, unresolvedReasons(source, flagFamly))
}

func TestRawSysArgvIsUnresolvedWhenNoParserIsImported(t *testing.T) {
	source := "import sys\nname = sys.argv[1]\nother = sys.argv[2]\n"
	expectIDs(t, unresolvedReasons(source, cmdFamily), "sys.argv is read directly")
	expectIDs(t, unresolvedReasons(source, flagFamly), "sys.argv is read directly")
	from := "from sys import argv\nx = argv[1:]\n"
	expectIDs(t, unresolvedReasons(from, cmdFamily), "sys.argv is read directly")
	expectIDs(t, unresolvedReasons(from, flagFamly), "sys.argv is read directly")
	quoted := "x = 'sys.argv'\n# sys.argv\n"
	expectIDs(t, unresolvedReasons(quoted, flagFamly))
	expectIDs(t, unresolvedReasons(quoted, cmdFamily))
}

const clickSource = `import click

@click.group()
@click.option('--debug', is_flag=True)
def cli():
    pass

@cli.command()
@click.option('--port', '-p', default=80, envvar='APP_PORT')
@click.option('--shout/--no-shout')
@click.argument('name')
def serve_now(port, shout, name):
    pass

@cli.command('wipe')
@click.option('--force')
def clean():
    pass

@cli.group()
def db():
    pass

@db.command()
@click.option('--dry-run')
def migrate():
    pass

def main():
    cli(obj={})

if __name__ == '__main__':
    main()
`

func TestClickGroupsCommandsAndOptions(t *testing.T) {
	expectIDs(t, foundIDs(clickSource, cmdFamily), "db", "db migrate", "serve-now", "wipe")
	expectIDs(t, foundIDs(clickSource, flagFamly),
		"--debug", "db migrate/--dry-run", "serve-now/--port", "serve-now/--shout", "serve-now/<name>", "wipe/--force")
	expectIDs(t, foundIDs(clickSource, envFamily), "APP_PORT")
	expectIDs(t, unresolvedReasons(clickSource, cmdFamily))
	expectIDs(t, unresolvedReasons(clickSource, flagFamly))
	expectDetail(t, clickSource, flagFamly, "--port", "-p")
	expectDetail(t, clickSource, flagFamly, "--shout", "--no-shout")
}

func TestAClickCommandCalledInTheFileIsTheProgram(t *testing.T) {
	for _, call := range []string{"hello()", "hello(args=['x'])", "hello.main(['x'])"} {
		source := fmt.Sprintf(`import click

@click.command()
@click.option('--name', '-n')
@click.version_option()
def hello(name):
    pass

if __name__ == '__main__':
    %s
`, call)
		expectIDs(t, foundIDs(source, cmdFamily))
		expectIDs(t, foundIDs(source, flagFamly), "--name", "--version")
	}
}

func TestClickCommandsNotAttachedNorCalledHaveFlagsScopedByTheirName(t *testing.T) {
	source := `import click

@click.command()
@click.option('--level')
def first():
    pass

@click.command('second')
@click.option('--level')
def other():
    pass
`
	expectIDs(t, foundIDs(source, cmdFamily))
	expectIDs(t, foundIDs(source, flagFamly), "first/--level", "second/--level")
	// A call inside a function does not make the command the program.
	inner := `import click

@click.command()
@click.option('--level')
def first():
    pass

def run():
    first()
`
	expectIDs(t, foundIDs(inner, cmdFamily))
	expectIDs(t, foundIDs(inner, flagFamly), "first/--level")
}

func TestACommandAddedToAnImportedGroupKeepsItsUnresolvedSite(t *testing.T) {
	source := `import click
from .groups import main

@click.command()
@click.option('--level')
def extra():
    pass

main.add_command(imported_command)
`
	expectIDs(t, foundIDs(source, cmdFamily))
	expectIDs(t, foundIDs(source, flagFamly), "extra/--level")
	// `extra` is neither attached nor run here: a site says so, next to the `add_command` one.
	expectIDs(t, unresolvedReasons(source, cmdFamily),
		"click command extra is declared here but attached or run elsewhere",
		"command added with add_command is not defined in this file")
}

func TestAddCommandAttachesACommandToAGroup(t *testing.T) {
	source := `import click

@click.group()
def cli():
    pass

@click.command()
@click.option('--x')
def status():
    pass

@click.group()
def tools():
    pass

cli.add_command(status)
cli.add_command(tools, name='tl')
cli.add_command(imported_cmd, name='remote')
cli.add_command(unknown_cmd)
cli()
`
	expectIDs(t, foundIDs(source, cmdFamily), "remote", "status", "tl")
	expectIDs(t, foundIDs(source, flagFamly), "status/--x")
	expectIDs(t, unresolvedReasons(source, cmdFamily), "command added with add_command is not defined in this file")
}

func TestClickDecoratorsFromOtherModulesAndCustomOnesAreReported(t *testing.T) {
	source := `import click
from .common import cli, shared_options

@cli.command()
@shared_options
@click.pass_context
def deploy(ctx):
    pass
`
	expectIDs(t, foundIDs(source, cmdFamily), "deploy")
	// The group comes from elsewhere: the place of `deploy` under it is not known here.
	reasons := unresolvedReasons(source, flagFamly)
	if len(reasons) != 2 || !strings.HasPrefix(reasons[0], "click group cli is not created in this file") || !strings.Contains(reasons[1], "shared_options") {
		t.Fatalf("%q", reasons)
	}
	expectIDs(t, unresolvedReasons(source, cmdFamily), reasons[0])
}

func TestClickConstructorsAndNonLiteralNamesAreUnresolved(t *testing.T) {
	source := `import click

@click.command(NAME)
def one():
    pass

cmd = click.Command('built', callback=f)
opt = click.Option(['--x'])
`
	// The non-literal name, the constructor, and `one`, which is run nowhere here.
	if n := len(unresolvedReasons(source, cmdFamily)); n != 3 {
		t.Errorf("command sites %d", n)
	}
	if n := len(unresolvedReasons(source, flagFamly)); n != 2 {
		t.Errorf("flag sites %d", n)
	}
}

func TestClickAliasedImportsAndOptionNamesAreResolved(t *testing.T) {
	source := `from click import group, option, command as cmd

@group()
def main():
    pass

@main.command()
@option('-v', '--verbose')
@option(*names)
def run():
    pass
`
	expectIDs(t, foundIDs(source, cmdFamily), "run")
	expectIDs(t, foundIDs(source, flagFamly), "run/--verbose")
	// `@option(*names)` and the `main` group, which is run nowhere here.
	if n := len(unresolvedReasons(source, flagFamly)); n != 2 {
		t.Errorf("flag sites %d", n)
	}
}

const typerSource = `import typer
from typing import Annotated

app = typer.Typer()

@app.callback()
def main(verbose: bool = False):
    pass

@app.command()
def create_user(name: str, age: int = 3, admin: bool = False,
                email: Annotated[str, typer.Option('--mail', '-m', envvar='USER_EMAIL')] = 'x'):
    pass

@app.command('drop')
def remove(force: Annotated[bool, typer.Option()] = False, path: str = typer.Argument('.')):
    pass

if __name__ == '__main__':
    app()
`

func TestTyperCommandsOptionsAndPositionals(t *testing.T) {
	expectIDs(t, foundIDs(typerSource, cmdFamily), "create-user", "drop")
	expectIDs(t, foundIDs(typerSource, flagFamly),
		"--verbose", "create-user/--admin", "create-user/--age", "create-user/--mail", "create-user/<name>",
		"drop/--force", "drop/[path]")
	expectIDs(t, foundIDs(typerSource, envFamily), "USER_EMAIL")
	expectDetail(t, typerSource, flagFamly, "--admin", "--no-admin")
	expectDetail(t, typerSource, flagFamly, "--mail", "-m")
	expectIDs(t, unresolvedReasons(typerSource, cmdFamily))
}

func TestTyperRunIsTheProgram(t *testing.T) {
	source := "import typer\ndef main(name: str, loud: bool = False): pass\ntyper.run(main)\n"
	expectIDs(t, foundIDs(source, cmdFamily))
	expectIDs(t, foundIDs(source, flagFamly), "--loud", "<name>")
}

func TestTyperSubApplicationsAreResolvedWhenDefinedHere(t *testing.T) {
	source := `import typer
app = typer.Typer()
users = typer.Typer()
app.add_typer(users, name='users')

@app.command()
def version(): pass

@users.command('create')
def make(admin: bool = False): pass

if __name__ == '__main__':
    app()
`
	expectIDs(t, foundIDs(source, cmdFamily), "users", "users create", "version")
	expectIDs(t, foundIDs(source, flagFamly), "users create/--admin")
	expectIDs(t, unresolvedReasons(source, cmdFamily))
}

func TestTyperSubApplicationsFromElsewhereAreNoted(t *testing.T) {
	source := `import typer
from .users import app as users_app
app = typer.Typer()
app.add_typer(users_app, name='users')

@app.command()
def other(): pass

@app.command()
def third(): pass

app()
`
	expectIDs(t, foundIDs(source, cmdFamily), "other", "third", "users")
	expectIDs(t, unresolvedReasons(source, cmdFamily),
		"sub-application \"users\" commands are nested; listed commands under it are relative")
}

func TestTyperCommandsRegisteredByHandAndUnnamedSubApps(t *testing.T) {
	source := `import typer
app = typer.Typer()
def go(x: int = 1): pass
def stop(): pass
app.command('go')(go)
app.command()(stop)
app.command()(missing)
app.add_typer(sub)
app()
`
	expectIDs(t, foundIDs(source, cmdFamily), "go", "stop")
	expectIDs(t, foundIDs(source, flagFamly), "go/--x")
	if n := len(unresolvedReasons(source, cmdFamily)); n != 2 {
		t.Errorf("command sites %d", n)
	}
}
