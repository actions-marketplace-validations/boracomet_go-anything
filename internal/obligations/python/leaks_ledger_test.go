package python_test

// The registry-level tests of rust-anything's `tests/obligations_python_leaks.rs`: the Python
// forms that a third review found lost in silence. Each tracked object (environment, parser, click
// group, typer application, settings class) that leaves the file or enters it without being
// consumed by a recognised form leaves a site. They go through the whole registry
// (obligations.Build), so those about parsers, click and typer pass only once the argparse, click
// and typer detectors are merged (marked below).

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	_ "github.com/boracomet/go-anything/internal/obligations/python"
)

const pyproject = "[project]\nname = \"app\"\nversion = \"0.1\"\n"

// pkg writes a Python package `app` with the files and returns the repository.
func pkg(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	all := map[string]string{"pyproject.toml": pyproject, "app/__init__.py": ""}
	for k, v := range files {
		all[k] = v
	}
	for p, text := range all {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func ledgerOf(t *testing.T, root string) *obligations.Ledger {
	t.Helper()
	l, err := obligations.Build(root, obligations.Options{Lang: core.LangPython})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func idsOf(l *obligations.Ledger, f obligations.Family) []string {
	out := []string{}
	for _, o := range l.Of(f) {
		out = append(out, o.ID)
	}
	sort.Strings(out)
	return out
}

func sitesOf(l *obligations.Ledger, f obligations.Family) [][2]string {
	out := [][2]string{}
	for _, u := range l.Unresolved {
		if u.Family == f {
			out = append(out, [2]string{u.Site, u.Reason})
		}
	}
	return out
}

func same[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got  %v\n want %v", what, got, want)
	}
}

func TestASettingsClassInheritingAnImportedSettingsClassIsASite(t *testing.T) {
	root := pkg(t, map[string]string{
		"app/base.py": "from pydantic_settings import BaseSettings\nclass AppSettings(BaseSettings):\n    debug: bool = False\n",
		"app/prod.py": "from .base import AppSettings\n\n\nclass ProdSettings(AppSettings):\n    sentry_dsn: str = \"\"\n",
	})
	l := ledgerOf(t, root)
	same(t, "ids", idsOf(l, obligations.Env), []string{"env:DEBUG"})
	if c := l.Family(obligations.Env).Completeness; c != obligations.Partial {
		t.Errorf("completeness %s", c)
	}
	same(t, "sites", sitesOf(l, obligations.Env), [][2]string{{
		"app/prod.py:4", "settings class inherits from imported AppSettings; its fields are not followed",
	}})
}

func TestNestedSettingsAndCaseSensitiveNamesAreNamedAsPydanticReadsThem(t *testing.T) {
	source := `from pydantic import BaseModel
from pydantic_settings import BaseSettings, SettingsConfigDict
class Db(BaseModel):
    host: str = "x"
    port: int = 5432
class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_nested_delimiter="__", case_sensitive=True)
    db: Db = Db()
    apiKey: str = ""
class Loose(BaseSettings):
    model_config = SettingsConfigDict(env_prefix="L_", env_nested_delimiter="__")
    db: Db = Db()
`
	l := ledgerOf(t, pkg(t, map[string]string{"app/settings.py": source}))
	same(t, "ids", idsOf(l, obligations.Env), []string{
		"env:L_DB", "env:L_DB__HOST", "env:L_DB__PORT", "env:apiKey", "env:db", "env:db__host", "env:db__port",
	})
	if c := l.Family(obligations.Env).Completeness; c != obligations.Enumerated {
		t.Errorf("completeness %s", c)
	}
}

func TestByteEnvironmentsAndThePosixModuleAreTheEnvironment(t *testing.T) {
	source := `import os
import posix
def f():
    return os.environb[b"BYTES"]
def g():
    return posix.environ[b"POSIX"]
def h():
    return os.getenvb(b"GETB")
def k(name):
    return os.environb[name]
`
	l := ledgerOf(t, pkg(t, map[string]string{"app/main.py": source}))
	same(t, "ids", idsOf(l, obligations.Env), []string{"env:BYTES", "env:GETB", "env:POSIX"})
	same(t, "sites", sitesOf(l, obligations.Env), [][2]string{{"app/main.py:10", "environment variable name is not a string literal"}})
}

// ---- needs the argparse, click and typer detectors ---------------------------------------------

func TestParseKnownArgsLeavesUndeclaredArgumentsToTheProgram(t *testing.T) {
	source := `import argparse
def main():
    p = argparse.ArgumentParser()
    p.add_argument("--known")
    args, rest = p.parse_known_args()
    if "--magic" in rest:
        print("m")
if __name__ == "__main__":
    main()
`
	l := ledgerOf(t, pkg(t, map[string]string{"app/cli.py": source}))
	same(t, "ids", idsOf(l, obligations.Flag), []string{"flag:app/cli.py#--known"})
	if c := l.Family(obligations.Flag).Completeness; c != obligations.Partial {
		t.Errorf("completeness %s", c)
	}
	same(t, "sites", sitesOf(l, obligations.Flag), [][2]string{{"app/cli.py:5", "parse_known_args leaves arguments it does not declare to the program"}})
}

func TestParentParsersGiveTheirFlagsToEveryParserThatInheritsThem(t *testing.T) {
	source := `import argparse
PARENT = argparse.ArgumentParser(add_help=False)
PARENT.add_argument("--shared")
def main():
    p = argparse.ArgumentParser(parents=[PARENT])
    p.add_argument("--known")
    sub = p.add_subparsers()
    s = sub.add_parser("run", parents=[PARENT], aliases=["r"])
    s.add_argument("target", nargs="?")
    p.parse_args()
if __name__ == "__main__":
    main()
`
	l := ledgerOf(t, pkg(t, map[string]string{"app/cli.py": source}))
	same(t, "ids", idsOf(l, obligations.Flag), []string{
		"flag:app/cli.py#--known", "flag:app/cli.py#--shared", "flag:app/cli.py#run/--shared", "flag:app/cli.py#run/[target]",
	})
	if c := l.Family(obligations.Flag).Completeness; c != obligations.Enumerated {
		t.Errorf("completeness %s", c)
	}
	// A parser that only serves as the parent of a subcommand gives nothing at the root.
	onlySub := "import argparse\nPARENT = argparse.ArgumentParser(add_help=False)\nPARENT.add_argument(\"--shared\")\np = argparse.ArgumentParser()\nsub = p.add_subparsers()\nsub.add_parser(\"run\", parents=[PARENT])\np.parse_args()\n"
	l = ledgerOf(t, pkg(t, map[string]string{"app/cli.py": onlySub}))
	same(t, "only sub", idsOf(l, obligations.Flag), []string{"flag:app/cli.py#run/--shared"})
	// Parents that come from elsewhere: a site.
	foreign := "import argparse\nfrom .common import COMMON\np = argparse.ArgumentParser(parents=[COMMON])\np.add_argument(\"--known\")\np.parse_args()\n"
	l = ledgerOf(t, pkg(t, map[string]string{"app/cli.py": foreign}))
	if c := l.Family(obligations.Flag).Completeness; c != obligations.Partial {
		t.Errorf("foreign completeness %s", c)
	}
	// `app/common.py` does not exist: the relative import without a file is a site on its own (a
	// compiled or generated module may hide there), in addition to the one for the parents.
	same(t, "foreign sites", sitesOf(l, obligations.Flag), [][2]string{
		{"app/cli.py:2", "import \".common\" is not followed: no file of the repository backs it (a compiled or generated module?)"},
		{"app/cli.py:3", "parent parsers are not all created in this file; the flags they give are not enumerated"},
	})
}

func TestATyperAppMountedFromAnotherFileIsNotTheProgram(t *testing.T) {
	l := ledgerOf(t, pkg(t, map[string]string{
		"app/cli.py":   "import typer\nfrom .users import app as users_app\napp = typer.Typer()\napp.add_typer(users_app, name=\"users\")\n@app.command()\ndef hello(name: str):\n    pass\nif __name__ == \"__main__\":\n    app()\n",
		"app/users.py": "import typer\napp = typer.Typer()\n@app.command()\ndef create(email: str, admin: bool = typer.Option(False, \"--admin\")):\n    pass\n",
	}))
	same(t, "ids", idsOf(l, obligations.Flag), []string{
		"flag:app/cli.py#hello/<name>", "flag:app/users.py#create/--admin", "flag:app/users.py#create/<email>",
	})
	reason := [2]string{"app/users.py:2", "typer app app is declared here but run or mounted elsewhere"}
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag} {
		found := false
		for _, s := range sitesOf(l, f) {
			found = found || s == reason
		}
		if !found {
			t.Errorf("%s: %v", f, sitesOf(l, f))
		}
		if !l.Family(f).Completeness.IsOpen() {
			t.Errorf("%s is not open", f)
		}
	}
}

func TestAClickCommandAttachedNowhereKeepsItsFamiliesFromComplete(t *testing.T) {
	source := `import click
@click.command()
@click.option("--known")
def main(known):
    pass
@click.command()
@click.option("--orphan")
def other(orphan):
    pass
if __name__ == "__main__":
    main()
`
	l := ledgerOf(t, pkg(t, map[string]string{"app/cli.py": source}))
	same(t, "commands", idsOf(l, obligations.Command), []string{})
	same(t, "flags", idsOf(l, obligations.Flag), []string{"flag:app/cli.py#--known", "flag:app/cli.py#other/--orphan"})
	reason := [][2]string{{"app/cli.py:8", "click command other is declared here but attached or run elsewhere"}}
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag} {
		same(t, string(f)+" sites", sitesOf(l, f), reason)
		if !l.Family(f).Completeness.IsOpen() {
			t.Errorf("%s is not open", f)
		}
	}
}
