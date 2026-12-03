package php

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
)

func TestPHPTypesMapIntoTheDialect(t *testing.T) {
	for in, want := range map[string]string{
		"?int": "int | undefined", "string|null": "string | undefined", "int[]": "int[]",
		"array<string, int>": "Record<string, int>", "list<float>": "number[]", "\\DateTime": "unknown",
	} {
		if got := ToTS(in); got != want {
			t.Errorf("ToTS(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAPhpdocTypeWithASpaceKeepsItsArguments(t *testing.T) {
	typ, rest, ok := typeAndRest("array<string, int> $counts")
	if !ok || typ != "array<string, int>" || rest != "$counts" {
		t.Fatalf("%q %q %v", typ, rest, ok)
	}
	src := "<?php\n/**\n * @param array<string, int> $counts\n * @return array<string, int>\n */\nfunction double_counts(array $counts): array { return $counts; }\n"
	fns, _ := Read("src/counts.php", []byte(src))
	if len(fns) != 1 || fns[0].Params[0].TSType != "Record<string, int>" || fns[0].Returns != "Record<string, int>" || fns[0].Blocker != "" {
		t.Fatalf("%+v", fns)
	}
}

const sample = `<?php
declare(strict_types=1);
namespace App\Text;

function slugify(string $s, $stop = [], string $sep = '-', ?int $max = null): string { return $s; }

function words($text) { foreach (explode(' ', $text) as $w) { yield $w; } }

function bump(array &$xs): int { $xs[] = 1; echo "bumped"; return count($xs); }

final class Words {
    public static function count(string $s, int ...$rest): int { return 1; }
    public static function scale($x, float $factor = 1.5) { return $x * $factor; }
}
`

func TestFindsFunctionsAndTheirDeclarations(t *testing.T) {
	fns, decls := Read("src/slug.php", []byte(sample))
	var targets []string
	for _, d := range decls {
		targets = append(targets, d.Target())
	}
	want := []string{`App\Text\slugify`, `App\Text\words`, `App\Text\bump`, `App\Text\Words::count`, `App\Text\Words::scale`}
	if !reflect.DeepEqual(targets, want) {
		t.Fatalf("targets %v", targets)
	}
	if decls[0].Params != `string $s, $stop = [], string $sep = '-', ?int $max = null` {
		t.Errorf("params %q", decls[0].Params)
	}
	var types []string
	for _, p := range fns[0].Params {
		types = append(types, p.TSType)
	}
	if !reflect.DeepEqual(types, []string{"string", "unknown[]", "string", "int | undefined"}) || fns[0].Returns != "string" || fns[0].Blocker != "" {
		t.Errorf("slugify: %v %+v", types, fns[0])
	}
	if !strings.Contains(fns[1].Blocker, "generator") {
		t.Errorf("words: %q", fns[1].Blocker)
	}
	if !reflect.DeepEqual(fns[2].Mutates, []string{"xs"}) || !fns[2].Prints {
		t.Errorf("bump: %+v", fns[2])
	}
	// `count` takes `...$rest`, so the whole class stays in PHP, and so does `scale`.
	// The class shares its file with functions, so the file is the reason that keeps it.
	if !strings.Contains(fns[3].Blocker, "...$args") || !strings.Contains(fns[4].Blocker, "shares its file with another declaration") {
		t.Errorf("class: %q / %q", fns[3].Blocker, fns[4].Blocker)
	}
	alone := "<?php\nfinal class Words {\n    public static function count(string $s, int ...$rest): int { return 1; }\n    public static function scale($x, float $factor = 1.5) { return $x * $factor; }\n}\n"
	only, _ := Read("src/Words.php", []byte(alone))
	if !strings.Contains(only[1].Blocker, "`Words` has a method that stays in PHP (`count`: takes `...$args`)") {
		t.Errorf("a class with one method that stays: %q", only[1].Blocker)
	}
}

func TestExportsOfTheFixtureUnit(t *testing.T) {
	root := filepath.Join("..", "..", "..", "testdata", "fixtures", "php")
	ux, err := Plugin{}.Exports(root, "src/text.php")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ux.Exports {
		names = append(names, e.Name)
	}
	if !reflect.DeepEqual(names, []string{"slugify", "words", "top", "count_words"}) {
		t.Fatalf("exports %v", names)
	}
	kept := map[string]string{}
	for _, k := range ux.Kept {
		kept[k.Name] = k.Reason
	}
	if !strings.Contains(kept["each_word"], "Generator") || !strings.Contains(kept["stamp"], "DateTimeInterface") {
		t.Fatalf("kept %v", kept)
	}
	if ws, err := (Plugin{}).Discover(root); err != nil || len(ws.Packages) != 1 || ws.Packages[0].Name != "acme/textfns" {
		t.Fatalf("discover: %+v %v", ws, err)
	}
	if (Plugin{}).Lang() != core.LangPHP {
		t.Fatal("lang")
	}
}

func TestAComposerJSONWithAByteOrderMarkIsRead(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "composer.json"), []byte("\uFEFF{\"name\":\"acme/demo\",\"require\":{\"guzzlehttp/guzzle\":\"^7\",\"php\":\"^8\"},\"autoload\":{\"psr-4\":{\"Acme\\\\\":\"src/\"}}}"), 0o644)
	ws, err := discover(root)
	if err != nil {
		t.Fatal(err)
	}
	p := ws.Packages[0]
	if p.Name != "acme/demo" || !reflect.DeepEqual(p.Deps, []string{"guzzlehttp/guzzle"}) || p.SrcRoot != "src" {
		t.Fatalf("%+v", p)
	}
}

func TestScanFindsRisksAndImports(t *testing.T) {
	facts := scan(sample + "\nrequire_once __DIR__ . '/helpers.php';\neval('1;');\n$x = preg_replace('/(?<=a)b/u', '', $s);\n")
	if len(facts.Imports) != 1 || facts.Imports[0].Specifier != "./helpers.php" {
		t.Errorf("imports %+v", facts.Imports)
	}
	if len(facts.Risks) == 0 {
		t.Error("no risks")
	}
}

func TestAnImportOfTheProjectsOwnNamespaceIsUnresolvedAndAnotherIsExternal(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "composer.json"), []byte(`{"name":"acme/demo","autoload":{"psr-4":{"Acme\\Textkit\\":"src/"}},"autoload-dev":{"psr-4":{"Acme\\Tests\\":"tests/"}}}`), 0o644)
	os.MkdirAll(filepath.Join(root, "src", "Util"), 0o755)
	os.WriteFile(filepath.Join(root, "src", "Util", "Ascii.php"), []byte("<?php\nnamespace Acme\\Textkit\\Util;\nfinal class Ascii {}\n"), 0o644)
	ws, err := discover(root)
	if err != nil {
		t.Fatal(err)
	}
	ix := lang.NewIndex(ws)
	p := Plugin{}
	if r := p.Resolve("src/a.php", `Acme\Textkit\Util\Ascii`, ix); r.Kind != lang.ToFile {
		t.Errorf("a file of the project: %+v", r)
	}
	if r := p.Resolve("src/a.php", `Acme\Textkit\Missing\Thing`, ix); r.Kind != lang.Unresolved {
		t.Errorf("the project's own namespace with no file: %+v", r)
	}
	if r := p.Resolve("src/a.php", `GuzzleHttp\Client`, ix); r.Kind != lang.ToExternal || r.Name != "guzzlehttp/guzzle" {
		t.Errorf("a dependency: %+v", r)
	}
	if r := p.Resolve("src/a.php", `Symfony\Component\HttpFoundation\Request`, ix); r.Name != "symfony/http-foundation" {
		t.Errorf("a Symfony component: %+v", r)
	}
	if r := p.Resolve("src/a.php", `Exception`, ix); r.Kind != lang.ToPlatform {
		t.Errorf("a global name: %+v", r)
	}
}
