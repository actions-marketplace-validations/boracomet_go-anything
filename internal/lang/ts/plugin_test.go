package ts

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
)

func fixture(name string) string {
	return filepath.Join("..", "..", "..", "testdata", "fixtures", "analyze", name)
}

func TestIsRegisteredAsTheTSPlugin(t *testing.T) {
	p, err := core.PluginFor(core.LangTS)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.(lang.Analyzer); !ok {
		t.Fatal("the TS plugin is not a lang.Analyzer")
	}
}

func TestMiniDiscoveryGroupsUnitsAndSkipsFixtures(t *testing.T) {
	ws, err := (&Plugin{}).Discover(fixture("mini"))
	if err != nil {
		t.Fatal(err)
	}
	units := map[string]bool{}
	var tests int
	for _, f := range ws.Files {
		if f.Kind == lang.Test {
			tests++
			continue
		}
		units[lang.UnitID(ws.Packages[f.Package], f.Path)] = true
	}
	for _, want := range []string{"packages/a/src/fs.ts", "packages/a/src/parse/", "packages/a/src/svelte.ts",
		"packages/a/src/util.ts", "packages/a/src/view/", "packages/b/src/index.ts"} {
		if !units[want] {
			t.Errorf("no unit %s in %v", want, units)
		}
	}
	if len(units) != 6 || tests != 1 {
		t.Errorf("units %v, tests %d", units, tests)
	}
	var names []string
	for _, p := range ws.Packages {
		names = append(names, p.Name)
	}
	if !reflect.DeepEqual(names, []string{"mini-root", "a", "b"}) {
		t.Errorf("packages %v", names)
	}
}

func TestMiniImportsResolve(t *testing.T) {
	p := &Plugin{}
	ws, _ := p.Discover(fixture("mini"))
	ix := lang.NewIndex(ws)
	r := p.Resolve("packages/a/src/fs.ts", "./util.js", ix)
	if r.Kind != lang.ToFile || ws.Files[r.File].Path != "packages/a/src/util.ts" {
		t.Errorf("./util.js -> %+v", r)
	}
	if r := p.Resolve("packages/a/src/fs.ts", "node:fs", ix); r.Kind != lang.ToPlatform {
		t.Errorf("node:fs -> %+v", r)
	}
	if r := p.Resolve("packages/b/src/index.ts", "a", ix); r.Kind != lang.ToWorkspacePackage || r.Name != "a" {
		t.Errorf("a -> %+v", r)
	}
	if r := p.Resolve("packages/a/src/svelte.ts", "svelte/compiler", ix); r.Kind != lang.ToExternal || r.Name != "svelte" {
		t.Errorf("svelte/compiler -> %+v", r)
	}
	if r := p.Resolve("packages/a/src/fs.ts", "virtual:x", ix); r.Kind != lang.Unresolved {
		t.Errorf("virtual:x -> %+v", r)
	}
}

func TestMiniExports(t *testing.T) {
	p := &Plugin{}
	if _, err := p.Discover(fixture("mini")); err != nil {
		t.Fatal(err)
	}
	ue, err := p.Exports(fixture("mini"), "packages/a/src/util.ts")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ue.Exports {
		names = append(names, e.Name)
	}
	if !reflect.DeepEqual(names, []string{"rangeOf", "words", "count"}) {
		t.Errorf("exports %v, kept %v", names, ue.Kept)
	}
	svelte, err := p.Exports(fixture("mini"), "packages/a/src/svelte.ts")
	if err != nil {
		t.Fatal(err)
	}
	if len(svelte.Exports)+len(svelte.Kept) < 1 {
		t.Errorf("svelte exports nothing: %+v", svelte)
	}
}
