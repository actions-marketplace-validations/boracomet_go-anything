package python_test

// The ledger of Python command-line programs, read from the source of the small fixtures in
// testdata/fixtures/obligations: the port of the commands and flags of rust-anything's
// `tests/obligations_python.rs`. They need the whole Python detector (F1's dispatcher with the
// other detectors), so they skip until a registered detector reads the Command family.

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	_ "github.com/boracomet/go-anything/internal/obligations/python"
)

func ledger(t *testing.T, name string) *obligations.Ledger {
	t.Helper()
	reads := false
	for _, d := range obligations.DetectorsFor(core.LangPython) {
		for _, f := range d.Families() {
			reads = reads || f == obligations.Command
		}
	}
	if !reads {
		t.Skip("no registered Python detector reads the commands yet")
	}
	root := filepath.Join("..", "..", "..", "testdata", "fixtures", "obligations", name)
	l, err := obligations.Build(root, obligations.Options{Lang: core.LangPython})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func ids(l *obligations.Ledger, f obligations.Family) []string {
	out := []string{}
	for _, o := range l.Of(f) {
		out = append(out, o.ID)
	}
	return out
}

func of(t *testing.T, l *obligations.Ledger, id string) obligations.Obligation {
	t.Helper()
	for _, o := range l.Obligations {
		if o.ID == id {
			return o
		}
	}
	t.Fatalf("no obligation %s in %v", id, ids(l, obligations.Command))
	return obligations.Obligation{}
}

func detailIs(t *testing.T, l *obligations.Ledger, id, want string) {
	t.Helper()
	o := of(t, l, id)
	if o.Detail == nil || *o.Detail != want {
		t.Errorf("%s: detail %v, want %q", id, o.Detail, want)
	}
}

func sameIDs(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestAnArgparseCLIListsCommandsAndFlags(t *testing.T) {
	l := ledger(t, "py-cli")
	if l.Shape != "cli" {
		t.Errorf("shape %s", l.Shape)
	}
	sameIDs(t, ids(l, obligations.Command), "command:tool/cli.py#build", "command:tool/cli.py#serve")
	sameIDs(t, ids(l, obligations.Flag),
		"flag:tool/cli.py#--verbose", "flag:tool/cli.py#build/--fast", "flag:tool/cli.py#build/--out",
		"flag:tool/cli.py#build/<source>", "flag:tool/cli.py#serve/--host", "flag:tool/cli.py#serve/--port")
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag} {
		if c := l.Family(f).Completeness; c != obligations.Enumerated {
			t.Errorf("%s: %s", f, c)
		}
	}
}

func TestAFlagNamesItsSiteItsOtherSpellingsAndItsDefault(t *testing.T) {
	l := ledger(t, "py-cli")
	port := of(t, l, "flag:tool/cli.py#serve/--port")
	if port.Name != "--port" || port.Site != "tool/cli.py:14" {
		t.Errorf("%+v", port)
	}
	detailIs(t, l, "flag:tool/cli.py#serve/--port", "-p")
	detailIs(t, l, "command:tool/cli.py#serve", "aliases: s")
}

func TestAClickGroupListsNestedCommandsAndScopedOptions(t *testing.T) {
	l := ledger(t, "py-click")
	sameIDs(t, ids(l, obligations.Command),
		"command:shop/cli.py#db", "command:shop/cli.py#db migrate", "command:shop/cli.py#import", "command:shop/cli.py#serve-now")
	sameIDs(t, ids(l, obligations.Flag),
		"flag:shop/cli.py#--debug", "flag:shop/cli.py#db migrate/--steps", "flag:shop/cli.py#import/--dry-run",
		"flag:shop/cli.py#import/<path>", "flag:shop/cli.py#serve-now/--port")
	sameIDs(t, ids(l, obligations.Env), "env:SHOP_PORT")
	detailIs(t, l, "flag:shop/cli.py#--debug", "--no-debug")
	detailIs(t, l, "flag:shop/cli.py#serve-now/--port", "-p")
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Env} {
		if c := l.Family(f).Completeness; c != obligations.Enumerated {
			t.Errorf("%s: %s", f, c)
		}
	}
}

func TestATyperAppListsItsSubApplicationCommands(t *testing.T) {
	l := ledger(t, "py-typer")
	sameIDs(t, ids(l, obligations.Command), "command:app.py#hello", "command:app.py#users", "command:app.py#users add")
	sameIDs(t, ids(l, obligations.Flag),
		"flag:app.py#--verbose", "flag:app.py#hello/--shout", "flag:app.py#hello/<name>",
		"flag:app.py#users add/--admin", "flag:app.py#users add/<name>")
	detailIs(t, l, "flag:app.py#hello/--shout", "--quiet")
	detailIs(t, l, "flag:app.py#users add/--admin", "--no-admin")
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag} {
		if c := l.Family(f).Completeness; c != obligations.Enumerated {
			t.Errorf("%s: %s", f, c)
		}
	}
}

func TestRawArgvLeavesCommandsAndFlagsUnknown(t *testing.T) {
	l := ledger(t, "py-raw")
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag} {
		if c := l.Family(f).Completeness; c != obligations.Unknown {
			t.Errorf("%s: %s", f, c)
		}
		if got := ids(l, f); len(got) != 0 {
			t.Errorf("%s: %v", f, got)
		}
		var sites []string
		for _, u := range l.Unresolved {
			if u.Family == f {
				sites = append(sites, u.Site+" "+u.Reason)
			}
		}
		sameIDs(t, sites, "rawtool/main.py:14 sys.argv is read directly")
	}
}
