package modules

import (
	"strings"
	"testing"
)

// A row that says "a maintained package does the same job" must not hedge in its own note, and
// no row may name a module that is deprecated or unmaintained.
func TestAGoodFitDoesNotHedgeAndNoRowNamesADeprecatedModule(t *testing.T) {
	deprecated := []string{
		"gopkg.in/yaml.v2", "gopkg.in/yaml.v3", "github.com/pkg/errors", "github.com/dgrijalva/jwt-go",
		"github.com/golang/protobuf", "github.com/satori/go.uuid", "github.com/pmezard/go-difflib",
		"github.com/AlecAivazis/survey", "github.com/nhooyr/websocket", "github.com/go-gota/gota",
		"github.com/sergi/go-diff", "github.com/disintegration/imaging", "github.com/gobwas/glob",
		"github.com/sabhiram/go-gitignore", "github.com/reactivex/rxgo", "github.com/go-redis/redis",
		"github.com/mongodb/mongo-go-driver", "go.mongodb.org/mongo-driver/mongo",
	}
	for lang, entries := range table() {
		for _, e := range entries {
			if e.match.Fit == Good && strings.HasPrefix(strings.ToLower(e.match.Note), "check") {
				t.Errorf("%s: %v is good but its note hedges: %s", lang, e.names, e.match.Note)
			}
			for _, g := range strings.Split(e.match.Go, ",") {
				g = strings.TrimSpace(g)
				for _, d := range deprecated {
					if g == d || strings.HasPrefix(g, d+"/") {
						t.Errorf("%s: %v names %s, which is deprecated", lang, e.names, g)
					}
				}
			}
		}
	}
}

func TestTheTableParsesAndEveryEntryNamesSomething(t *testing.T) {
	parsed, err := parse(tableText)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) != 2 || parsed["ts"] == nil || parsed["python"] == nil {
		t.Fatalf("languages: %d, want ts and python only", len(parsed))
	}
	for lang, entries := range parsed {
		for _, e := range entries {
			if len(e.names) == 0 && len(e.prefixes) == 0 {
				t.Errorf("%s: an entry with %q names nothing", lang, e.match.Go)
			}
			if e.match.Fit == "" {
				t.Errorf("%s: %v has no fit", lang, e.names)
			}
			if e.match.Go == "" && e.match.Fit != None {
				t.Errorf("%s: %v is %s but names no Go package", lang, e.names, e.match.Fit)
			}
		}
	}
}

func TestNoNameOrPrefixAppearsInTwoEntries(t *testing.T) {
	for lang, entries := range table() {
		seen := map[string]int{}
		for row, e := range entries {
			for _, n := range append(append([]string{}, e.names...), e.prefixes...) {
				if prev, dup := seen[n]; dup {
					t.Errorf("%s: %q is in rows %d and %d", lang, n, prev, row)
				}
				seen[n] = row
			}
		}
	}
}

func TestTheReferencesRowsAreAllCovered(t *testing.T) {
	// Every name rust-anything's crates.toml lists for ts and python, one per entry (the first).
	first := map[string][]string{
		"ts": {"yaml", "json5", "jsonc-parser", "oxc-parser", "typescript", "valibot", "ajv", "picomatch",
			"tinyglobby", "ignore", "chokidar", "cac", "vscode-languageserver", "vscode-languageserver-textdocument",
			"vscode-jsonrpc", "jiti", "@vue/compiler-sfc", "svelte", "semver", "pathe", "picocolors", "ws",
			"express", "fast-xml-parser", "smol-toml", "dotenv", "uuid", "dayjs", "diff", "lru-cache", "p-limit",
			"ofetch", "pino", "lodash", "fuse.js", "magic-string", "devframe", "fluent-ffmpeg", "@discordjs/opus",
			"lamejs", "joi", "graphql", "mongoose", "ioredis", "rxjs", "socket.io", "puppeteer", "sharp", "bcrypt",
			"jsonwebtoken", "execa", "pg", "mysql2", "better-sqlite3", "csv-parse", "cheerio", "marked", "helmet",
			"multer", "inquirer", "ora", "@prisma/client"},
		"python": {"requests", "numpy", "pandas", "pyyaml", "regex", "click", "toml", "pydantic", "jinja2", "lxml",
			"python-dateutil", "orjson", "rich", "tqdm", "cryptography", "pillow", "sqlalchemy", "django", "pytest",
			"av", "opuslib", "redis", "websockets", "pyjwt", "authlib", "bcrypt", "grpcio", "protobuf", "tenacity",
			"structlog", "aiofiles", "anyio", "motor", "boto3", "celery", "paramiko", "scipy", "scikit-learn",
			"matplotlib", "uvicorn"},
	}
	for lang, names := range first {
		for _, n := range names {
			if _, ok := Find(lang, n); !ok {
				t.Errorf("%s: %q is not in the table", lang, n)
			}
		}
	}
	// The reference's rows keep their positions: its 62 ts and 40 python entries come first.
	if m, _ := Find("ts", "@prisma/client"); m.Row != 61 {
		t.Errorf("the last ts row of the reference is at %d, want 61", m.Row)
	}
	if m, _ := Find("python", "uvicorn"); m.Row != 39 {
		t.Errorf("the last python row of the reference is at %d, want 39", m.Row)
	}
	if Count("ts") < 62 || Count("python") < 40 {
		t.Errorf("counts ts=%d python=%d", Count("ts"), Count("python"))
	}
}

func TestTheFirstMatchWins(t *testing.T) {
	if m, ok := Find("ts", "json5"); !ok || m.Go != "github.com/tailscale/hujson" || m.Fit != Partial {
		t.Errorf("json5: %+v %v", m, ok)
	}
	if m, ok := Find("ts", "jiti"); !ok || m.Fit != None || m.Go != "" {
		t.Errorf("jiti: %+v", m)
	}
	// `@babel/parser` has its own row, before the `@babel/` tooling prefix.
	if m, _ := Find("ts", "@babel/parser"); m.Tooling || m.Fit != Partial {
		t.Errorf("@babel/parser: %+v", m)
	}
	if m, _ := Find("ts", "@babel/core"); !m.Tooling || m.Fit != None {
		t.Errorf("@babel/core: %+v", m)
	}
	if _, ok := Find("ts", "left-pad-but-new"); ok {
		t.Error("an unknown package was guessed")
	}
	if _, ok := Find("nope", "json5"); ok {
		t.Error("an unknown language answered")
	}
	// The same library spelled two ways is one row.
	a, _ := Find("python", "pyyaml")
	b, _ := Find("python", "yaml")
	if a.Row != b.Row {
		t.Errorf("pyyaml row %d, yaml row %d", a.Row, b.Row)
	}
}

func TestFixtureDependencies(t *testing.T) {
	for _, c := range []struct {
		lang, name string
		fit        Fit
		tooling    bool
	}{
		{"ts", "yaml", Partial, false}, {"ts", "svelte", None, false}, {"ts", "vue", None, false},
		{"ts", "vitest", None, true}, {"python", "regex", Partial, false}, {"python", "requests", Good, false},
		{"python", "flask", None, false}, {"python", "six", Good, false}, {"python", "pytest", None, true},
		{"python", "ruff", None, true}, {"python", "numpy", Partial, false},
	} {
		m, ok := Find(c.lang, c.name)
		if !ok || m.Fit != c.fit || m.Tooling != c.tooling {
			t.Errorf("%s %s: %+v %v", c.lang, c.name, m, ok)
		}
	}
}

func TestFfmpegBindingsMapInBothLanguages(t *testing.T) {
	for lang, name := range map[string]string{"ts": "fluent-ffmpeg", "python": "av"} {
		m, ok := Find(lang, name)
		if !ok || m.Go != "github.com/asticode/go-astiav" || m.Fit != Partial {
			t.Errorf("%s %s: %+v", lang, name, m)
		}
	}
}

func TestLongestPrefix(t *testing.T) {
	if p, ok := LongestPrefix("ts", "@types/node"); !ok || p != "@types/" {
		t.Errorf("@types/node: %q %v", p, ok)
	}
	if p, ok := LongestPrefix("python", "pytest-asyncio"); !ok || p != "pytest-" {
		t.Errorf("pytest-asyncio: %q %v", p, ok)
	}
	if _, ok := LongestPrefix("ts", "react"); ok {
		t.Error("react has no prefix row")
	}
	// A prefix ending in a dot covers a namespace and is never returned.
	e := entry{prefixes: []string{"com.acme."}}
	parsed["x"] = []entry{e}
	defer delete(parsed, "x")
	if _, ok := LongestPrefix("x", "com.acme.Thing"); ok {
		t.Error("a namespace prefix was returned")
	}
}

func TestPackageName(t *testing.T) {
	for in, want := range map[string]string{
		"yaml": "yaml", "svelte/compiler": "svelte", "@x18n/core": "@x18n/core",
		"@x18n/builtins/presets": "@x18n/builtins",
	} {
		if got := PackageName(in); got != want {
			t.Errorf("PackageName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParserSubset(t *testing.T) {
	got, err := parse("# c\n[[a]]\nnames = [\n  \"x\", \"y\\\"z\",\n]\ngo = \"p/q\"\nfit = \"good\"\nnote = \"n\"\ntooling = true\n")
	if err != nil {
		t.Fatal(err)
	}
	e := got["a"][0]
	if len(e.names) != 2 || e.names[1] != `y"z` || e.match.Go != "p/q" || e.match.Fit != Good || !e.match.Tooling || e.match.Note != "n" {
		t.Errorf("%+v", e)
	}
	for _, bad := range []string{"names = [\"a\"]\n", "[[a]]\nfit = \"great\"\n", "[[a]]\nwhat = \"x\"\n", "[[a]]\nnames = [\"a\"\n"} {
		if _, err := parse(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}
