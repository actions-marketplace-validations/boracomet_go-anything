package python

// The tests of rust-anything's `python/tests.rs` that concern the dispatcher itself: imports,
// star imports, dynamic code and imports, module-level aliases, scopes that shadow, one site per
// function, unknown packages and the parsers that have no detector. Most of them go through the
// detectors of the sibling files (env, argparse, click...), so they pass only with the whole
// package in place.

import (
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

const deep = 20_000

func eq(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

func TestAFileWithSyntaxErrorsStillGivesWhatCanBeRead(t *testing.T) {
	source := "import os\nx = os.environ[\"A\"]\ndef broken(:\n    y = os.getenv(\"B\")\n"
	names := found(source, obligations.Env)
	if !in(names, "A") {
		t.Errorf("%q", names)
	}
	eq(t, "empty", found("", obligations.Env), none())
	if got := run("\x00\x01((((").Found; len(got) != 0 {
		t.Errorf("%v", got)
	}
}

func TestDeeplyNestedCodeDoesNotOverflowTheStack(t *testing.T) {
	run("x = " + strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300) + "\n")
	run("x = " + strings.Join(strings.Split(strings.Repeat("a,", 20000), ",")[:20000], " + ") + "\n")
}

func TestAChainOfAttributesDoesNotOverflowTheStack(t *testing.T) {
	if got := run("import os\nx = os" + strings.Repeat(".a", deep) + "\n").Found; len(got) != 0 {
		t.Errorf("%v", got)
	}
}

func TestAChainOfCallsDoesNotOverflowTheStack(t *testing.T) {
	run("import argparse\np = argparse.ArgumentParser()\nx = p" + strings.Repeat(".add_subparsers()", deep) + "\n")
}

func TestAChainOfParenthesesDoesNotOverflowTheStack(t *testing.T) {
	run("x = " + strings.Repeat("(", deep) + "1" + strings.Repeat(")", deep) + "\n")
}

func TestNestedListsInUrlpatternsDoNotOverflowTheStack(t *testing.T) {
	run("import django\nurlpatterns = " + strings.Repeat("[", deep) + "1" + strings.Repeat("]", deep) + "\n")
}

func TestNestedAnnotationsDoNotOverflowTheStack(t *testing.T) {
	run("import typer\napp = typer.Typer()\n@app.command()\ndef f(a: " + strings.Repeat("list[", deep) + "int" + strings.Repeat("]", deep) + "): pass\n")
}

func TestAParenthesizedRequestPathDoesNotOverflowTheStack(t *testing.T) {
	run("def app(environ, start_response):\n    x = environ['PATH_INFO']\n    y = " + strings.Repeat("(", deep) + "x" + strings.Repeat(")", deep) + "\n")
	eq(t, "control", found("import os\nx = os.environ['A']\n", obligations.Env), []string{"A"})
}

func TestAnEnvironmentExportedThroughAllIsASite(t *testing.T) {
	eq(t, "sites", unresolved("from os import environ\n__all__ = ['environ']\n", obligations.Env),
		[]string{"os.environ is exported as environ; what importers read is not enumerated"})
}

func TestANameReusedInAnotherFunctionIsNotTheParser(t *testing.T) {
	source := "import argparse\nimport csv\ndef f():\n    parser = argparse.ArgumentParser()\n    parser.add_argument('--a')\n    parser.parse_args()\n" +
		"def g(path):\n    parser = csv.reader(open(path))\n    parser.add_argument('--x')\nclass SomethingElse:\n    pass\ndef h():\n    parser = SomethingElse()\n    parser.add_argument('--y')\n"
	eq(t, "flags", found(source, obligations.Flag), []string{"--a"})
	eq(t, "unresolved", unresolved(source, obligations.Flag), none())
}

func TestAFunctionThatReusesTheNameDoesNotHideTheParser(t *testing.T) {
	source := "import argparse\nimport csv\nparser = argparse.ArgumentParser()\ndef g(path):\n    parser = csv.reader(open(path))\n    return list(parser)\n" +
		"parser.add_argument('--a')\ndef setup():\n    global parser\n    parser.add_argument('--b')\nparser.parse_args()\n"
	eq(t, "flags", found(source, obligations.Flag), []string{"--a", "--b"})
	eq(t, "unresolved", unresolved(source, obligations.Flag), none())
}

func TestEnvironmentAliasesAreReadInTheirOwnScope(t *testing.T) {
	source := "import os\n_env = os.environ\ndef g():\n    _env = {}\n    return _env['X']\ndef f():\n    env = os.environ\n    return env['A']\nB = _env['B']\n"
	eq(t, "found", found(source, obligations.Env), []string{"A", "B"})
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
	handed := "import os\ndef f():\n    env = os.environ\n    return env\n"
	eq(t, "handed", unresolved(handed, obligations.Env), []string{"the whole environment is read, not named variables"})
}

func TestAParameterOrLocalNamedLikeAModuleHidesIt(t *testing.T) {
	source := "import os\ndef f(os):\n    return os.environ['X']\ndef g():\n    os = Fake()\n    return os.environ['Y']\nZ = os.environ['Z']\n"
	eq(t, "found", found(source, obligations.Env), []string{"Z"})
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
}

func TestNamesBoundAtRunTimeAreASite(t *testing.T) {
	source := "import argparse\np = argparse.ArgumentParser()\nglobals()['p'] = make()\np.add_argument('--a')\np.parse_args()\n"
	reason := "names are bound at run time (exec, globals()); which object a name holds is not known"
	eq(t, "flags", unresolved(source, obligations.Flag), []string{reason})
	eq(t, "commands", unresolved(source, obligations.Command), []string{reason})
}

func TestAPublicModuleAliasOfTheEnvironmentIsASite(t *testing.T) {
	for name, source := range map[string]string{
		"env":     "import os\nenv = os.environ\nA = env['A']\n",
		"environ": "import os\nenviron = os.environ\nA = environ.get('A')\n",
	} {
		eq(t, name+" found", found(source, obligations.Env), []string{"A"})
		eq(t, name+" site", unresolved(source, obligations.Env),
			[]string{"module-level alias " + name + " of the whole environment can be read from other modules"})
	}
	listed := "import os\n__all__ = ['main']\nenv = os.environ\nA = env['A']\n"
	eq(t, "listed found", found(listed, obligations.Env), []string{"A"})
	eq(t, "listed site", unresolved(listed, obligations.Env), none())
	for _, source := range []string{"import os\nget = os.getenv\n", "import os\nget = os.environ.get\n"} {
		if n := len(unresolved(source, obligations.Env)); n != 1 {
			t.Errorf("%q: %d sites", source, n)
		}
	}
	var reasons []string
	for _, u := range surface("pkg/__init__.py", "from os import environ\n").Unresolved {
		reasons = append(reasons, u.Reason)
	}
	eq(t, "package", reasons, []string{"os.environ is exported as environ; what importers read is not enumerated"})
}

func TestImportedPackagesNothingClassifiesAreListedOnce(t *testing.T) {
	source := "import os, sys, json\nimport argparse\nimport requests\nimport numpy as np\nfrom . import local\nfrom .sibling import thing\n" +
		"from mystery.sub import x\nimport mystery\ndef f():\n    import otherpkg.inner\n    import importlib\n" +
		"    importlib.import_module('plugin_pkg.cmds')\n    __import__('legacy')\n    importlib.import_module('.relative', __package__)\n" +
		"import click\nimport flask\nimport dotenv\nimport fire\n"
	eq(t, "unknown", unknown(source), []string{"legacy:13", "mystery:7", "otherpkg:10", "plugin_pkg:12"})
}

func TestAPackageThatReadsTheEnvironmentIsNoLongerInert(t *testing.T) {
	eq(t, "unknown", unknown("import psycopg2\nimport math\nimport numpy\n"), []string{"psycopg2:1"})
}

func TestAModuleImportedByAComputedNameOrFromEntryPointsIsASite(t *testing.T) {
	source := "import importlib\nfor name in ['a', 'b']:\n    importlib.import_module('cmds.' + name)\n"
	reason := "a module is imported by a computed name; what it declares is not enumerated"
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Route, obligations.Env} {
		eq(t, string(f), unresolved(source, f), []string{reason})
	}
	plugins := "from importlib.metadata import entry_points\nfor ep in entry_points(group='app.commands'):\n    ep.load()\n"
	if n := len(unresolved(plugins, obligations.Command)); n != 1 {
		t.Errorf("commands: %d", n)
	}
	if n := len(unresolved(plugins, obligations.Flag)); n != 1 {
		t.Errorf("flags: %d", n)
	}
}

func TestClickAutoEnvvarPrefixIsAnEnvironmentSite(t *testing.T) {
	reason := "options are read from environment variables under auto_envvar_prefix; their names are not enumerated"
	for _, source := range []string{
		"import click\n@click.command()\n@click.option('--name')\ndef cli(name): pass\ncli(auto_envvar_prefix='GREETER')\n",
		"import click\n@click.command()\n@click.option('--name')\ndef cli(name): pass\ncli.main(auto_envvar_prefix='GREETER')\n",
		"import click\n@click.command(context_settings={'auto_envvar_prefix': 'GREETER'})\n@click.option('--name')\ndef cli(name): pass\ncli()\n",
	} {
		eq(t, source, unresolved(source, obligations.Env), []string{reason})
	}
}

func TestAStarImportFromOsBindsGetenvAndEnviron(t *testing.T) {
	source := "from os import *\na = getenv('A')\nb = environ['B']\n"
	eq(t, "found", found(source, obligations.Env), []string{"A", "B"})
	eq(t, "sites", sites(source), none())
	local := sites("from mymodule import *\n")
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Route, obligations.Env} {
		ok := false
		for _, s := range local {
			ok = ok || strings.HasPrefix(s, string(f)+" ")
		}
		if !ok {
			t.Errorf("%s not in %q", f, local)
		}
	}
	// Control: a star import of an inert stdlib module leaves nothing.
	eq(t, "math", sites("from math import *\n"), none())
}

func TestCodeRunFromAStringIsASiteOnEverySurfaceFamily(t *testing.T) {
	source := "import runpy\nns = {}\nexec(open('plugin.py').read(), ns)\nrunpy.run_path('tool.py')\n"
	all := sites(source)
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Route, obligations.Env} {
		for _, what := range []string{"exec", "runpy.run_path"} {
			want := string(f) + " code is run from a string or another file (" + what + "); what it declares or reads is not enumerated"
			if !in(all, want) {
				t.Errorf("%s %s missing in %q", f, what, all)
			}
		}
	}
	// Control: an exec method of another object (SQL cursor) is not Python code.
	eq(t, "cursor", sites("cursor.execute('x')\nq.exec('y')\n"), none())
	// A local function named eval is not eval.
	eq(t, "local eval", sites("def eval(x): return x\neval('1')\n"), none())
}

func TestParsersWithoutADetectorAreOneUnresolvedSiteEach(t *testing.T) {
	for _, pkg := range []string{"docopt", "fire", "optparse", "getopt", "cleo", "cement", "plac", "cyclopts", "tap"} {
		source := "import " + pkg + "\n"
		want := []string{"arguments are parsed by " + pkg + ", which has no detector"}
		eq(t, pkg+" flags", unresolved(source, obligations.Flag), want)
		eq(t, pkg+" commands", unresolved(source, obligations.Command), want)
	}
	from := "from optparse import OptionParser\nimport sys\nx = sys.argv\n"
	// The import and the by-hand read of `sys.argv` are two sites.
	if n := len(unresolved(from, obligations.Flag)); n != 2 {
		t.Errorf("flags: %d", n)
	}
	if n := len(unresolved(from, obligations.Command)); n != 2 {
		t.Errorf("commands: %d", n)
	}
}

// The detector is registered once, under the name the reference gives the Python reading, and it
// reads the four families.
func TestTheSurfaceDetectorIsRegistered(t *testing.T) {
	var names []string
	for _, d := range obligations.DetectorsFor("python") {
		names = append(names, d.Name())
	}
	if !in(names, "tree-sitter-surface") {
		t.Fatalf("detectors: %q", names)
	}
}
