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
		"github.com/jung-kurt/gofpdf", "github.com/mitchellh/mapstructure", "github.com/patrickmn/go-cache",
		"github.com/xeipuuv/gojsonschema", "github.com/jinzhu/gorm", "github.com/gorilla/context",
		"github.com/disintegration/imaging", "github.com/gobwas/glob",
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
	// The reference has ten languages; go-anything's table has the nine whose source plugins
	// read it (Go is the target, and Rust, its counterpart here, has no table yet).
	for _, l := range []string{"ts", "python", "ruby", "c", "php", "swift", "java", "csharp", "kotlin"} {
		if parsed[l] == nil {
			t.Errorf("no %s entries", l)
		}
	}
	if len(parsed) != 9 {
		t.Errorf("languages: %d, want 9", len(parsed))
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

// A row that says there is no fit says so in the same words, so `analyze --whole-app` can print
// "no known fit: write it or keep the unit in the original" and a reader finds the row by them.
// Tooling rows ("Tooling, not runtime.") ask nothing of the port and are exempt.
func TestANoneRowSaysNoKnownFit(t *testing.T) {
	for lang, entries := range table() {
		for row, e := range entries {
			if e.match.Fit != None || e.match.Tooling {
				continue
			}
			if !strings.HasPrefix(e.match.Note, "no known fit:") {
				t.Errorf("%s row %d %v: a none row's note starts with `no known fit:`, got %q", lang, row, e.names, e.match.Note)
			}
		}
	}
}

// Every `go` value names the standard library or a module path that a toolchain can resolve:
// import-path shaped, never a sentence and never a bare word that is neither.
func TestGoValuesAreImportPaths(t *testing.T) {
	for lang, entries := range table() {
		for row, e := range entries {
			if e.match.Go == "" || e.match.Go == "the standard library" {
				continue
			}
			for _, g := range strings.Split(e.match.Go, ",") {
				g = strings.TrimSpace(g)
				first := strings.SplitN(g, "/", 2)[0]
				if g == "" || strings.ContainsAny(g, " \t\"") {
					t.Errorf("%s row %d %v: %q is not an import path", lang, row, e.names, g)
					continue
				}
				// A standard library path has no dot in its first element and is lower case;
				// anything else is a module path with a host.
				if !strings.Contains(first, ".") && first != strings.ToLower(first) {
					t.Errorf("%s row %d %v: %q is neither standard library nor a module", lang, row, e.names, g)
				}
			}
		}
	}
}

func TestTheSecondRoundCoversTheCommonPackages(t *testing.T) {
	for _, c := range []struct {
		lang, name string
		fit        Fit
		tooling    bool
	}{
		{"ts", "@nestjs/core", None, false},
		{"ts", "got", Good, false},
		{"ts", "@aws-sdk/client-sqs", Good, false},
		{"ts", "@azure/storage-blob", Good, false},
		{"ts", "@google-cloud/firestore", Good, false},
		{"ts", "lodash.zip", Partial, false},
		{"ts", "core-js", Good, false},
		{"ts", "@mui/material", None, false},
		{"ts", "cypress", None, true},
		{"ts", "webpack-cli", None, true},
		{"ts", "nock", Good, true},
		{"ts", "stripe", Partial, false},
		{"ts", "rate-limiter-flexible", Partial, false},
		{"ts", "stream-json", Good, false},
		{"python", "bottle", None, false},
		{"python", "werkzeug", None, false},
		{"python", "azure-storage-blob", Partial, false},
		{"python", "google-cloud-firestore", Good, false},
		{"python", "opentelemetry-sdk", Partial, false},
		{"python", "freezegun", None, true},
		{"python", "ipython", None, true},
		{"python", "pypdf", Partial, false},
		{"python", "sqlglot", Partial, false},
		{"python", "yt-dlp", None, false},
		{"python", "ruamel.yaml", Partial, false},
		{"python", "ruamel-yaml", Partial, false},
	} {
		m, ok := Find(c.lang, c.name)
		if !ok {
			t.Errorf("%s %q is not in the table", c.lang, c.name)
			continue
		}
		if m.Fit != c.fit || m.Tooling != c.tooling {
			t.Errorf("%s %q: fit %q tooling %v, want %q %v", c.lang, c.name, m.Fit, m.Tooling, c.fit, c.tooling)
		}
	}
}

func TestTheTableIsMuchLargerThanTheReferences(t *testing.T) {
	// 62 ts and 40 python entries in the reference; the table has several times as many.
	if Count("ts") < 240 || Count("python") < 150 {
		t.Errorf("counts ts=%d python=%d", Count("ts"), Count("python"))
	}
}
