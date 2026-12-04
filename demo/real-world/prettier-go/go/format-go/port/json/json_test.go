package json

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"format_go/port/doc"
	"format_go/port/options"
)

func format(t testing.TB, text string, o *options.Options) (string, error) {
	d, err := Doc(text, o)
	if err != nil {
		return "", err
	}
	return doc.PrintDocToString(d, o.DocOptions()), nil
}

func opts(parser string) *options.Options {
	o := options.Defaults()
	o.Parser = parser
	return &o
}

func TestSmall(t *testing.T) {
	cases := []struct{ parser, in, out string }{
		{"json", `{"a":1,"b":[1,2]}`, "{ \"a\": 1, \"b\": [1, 2] }\n"},
		{"json", "{\n\"a\":1}", "{\n  \"a\": 1\n}\n"},
		{"json", `{a: 1.50, 'b': .5}`, "{ \"a\": 1.5, \"b\": 0.5 }\n"},
		{"json5", `{"a": 1, "b-c": 'x'}`, "{ a: 1, \"b-c\": \"x\" }\n"},
		{"jsonc", "{\n\"a\": [1, 2], // c\n}", "{\n  \"a\": [1, 2], // c\n}\n"},
		{"json-stringify", `{"a":[],"b":{"c":null}}`, "{\n  \"a\": [],\n  \"b\": {\n    \"c\": null\n  }\n}\n"},
		{"jsonc", "// a\n\n// b", "// a\n\n// b\n"},
		{"json5", `{"a": -/*c*/1}`, "{ a: -(/*c*/ 1) }\n"},
	}
	for _, c := range cases {
		got, err := format(t, c.in, opts(c.parser))
		if err != nil {
			t.Errorf("%s %q: %v", c.parser, c.in, err)
			continue
		}
		if got != c.out {
			t.Errorf("%s %q:\n got %q\nwant %q", c.parser, c.in, got, c.out)
		}
	}
	for _, bad := range []string{`{a}`, `[1+2]`, `(1)`, `{"a": foo}`, "`a${1}`", `{"a": 1n}`, `[1_]`, `"\1"`} {
		if _, err := Doc(bad, opts("json")); !errors.Is(err, options.ErrUnsupported) {
			t.Errorf("%q: want unsupported, got %v", bad, err)
		}
	}
	if _, err := Doc("// c\n1", opts("json-stringify")); !errors.Is(err, options.ErrUnsupported) {
		t.Errorf("comment in json-stringify: want unsupported")
	}
}

func TestParserFor(t *testing.T) {
	for in, want := range map[string]string{
		"a/package.json": "json-stringify", "tsconfig.json": "json", ".babelrc": "json",
		".eslintrc": "", ".releaserc": "", "x.json5": "json5", "x.code-workspace": "jsonc",
		"x.JSON": "json", "x.4DForm": "", "x.js": "", "x.importmap": "json-stringify",
	} {
		if got := ParserFor(in); got != want {
			t.Errorf("ParserFor(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestExpect reads PRETTIER_GO_EXPECT_JSON (JSONL from scripts/expect.mjs, one or more files
// separated by ':') and requires byte-identical output or ErrUnsupported.
func TestExpect(t *testing.T) {
	env := os.Getenv("PRETTIER_GO_EXPECT_JSON")
	if env == "" {
		t.Skip("PRETTIER_GO_EXPECT_JSON not set")
	}
	matched, unsupported, wrong, refused := 0, 0, 0, 0
	reasons := map[string]int{}
	for _, file := range strings.Split(env, ":") {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<20), 64<<20)
		for sc.Scan() {
			var line struct {
				Name    string         `json:"name"`
				Parser  string         `json:"parser"`
				Options map[string]any `json:"options"`
				Input   string         `json:"input"`
				Output  *string        `json:"output"`
				Error   *string        `json:"error"`
			}
			if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
				t.Fatal(err)
			}
			if line.Output == nil && line.Error == nil {
				continue
			}
			o := options.Defaults()
			o.Parser = line.Parser
			skip := false
			for k, v := range line.Options {
				switch k {
				case "filepath":
				case "parser":
					o.Parser = v.(string)
				case "quoteProps":
					o.QuoteProps = v.(string)
				case "trailingComma":
					o.TrailingComma = v.(string)
				case "objectWrap":
					o.ObjectWrap = v.(string)
				case "singleQuote":
					o.SingleQuote = v.(bool)
				case "bracketSpacing":
					o.BracketSpacing = v.(bool)
				case "printWidth":
					o.PrintWidth = int(v.(float64))
				case "tabWidth":
					o.TabWidth = int(v.(float64))
				case "useTabs":
					o.UseTabs = v.(bool)
				default:
					skip = true
				}
			}
			switch o.Parser {
			case "json", "json5", "jsonc", "json-stringify":
			default:
				skip = true
			}
			if skip {
				continue
			}
			want := ""
			if line.Output != nil {
				want = *line.Output
			}
			if strings.HasPrefix(line.Input, "\ufeff") {
				// The dispatcher strips the BOM and puts it back (core.js).
				want = strings.TrimPrefix(want, "\ufeff")
			}
			text := strings.TrimPrefix(line.Input, "\ufeff")
			text = strings.ReplaceAll(text, "\r\n", "\n")
			got, err := format(t, text, &o)
			if line.Output == nil {
				// Prettier refuses the input: so must the port.
				if err == nil {
					wrong++
					t.Errorf("%s (%s): Prettier fails (%s), the port printed:\n%s", line.Name, o.Parser, *line.Error, got)
				} else {
					refused++
				}
				continue
			}
			switch {
			case err != nil && errors.Is(err, options.ErrUnsupported):
				unsupported++
				reasons[err.Error()]++
			case err != nil:
				wrong++
				t.Errorf("%s: %v", line.Name, err)
			case got != want:
				wrong++
				t.Errorf("%s (%s):\ninput:\n%s\ngot:\n%s\nwant:\n%s", line.Name, o.Parser, line.Input, got, want)
			default:
				matched++
			}
		}
		f.Close()
	}
	var rs []string
	for r, n := range reasons {
		rs = append(rs, fmt.Sprintf("%d %s", n, r))
	}
	t.Logf("matched %d, unsupported %d, wrong %d (Prettier errors also refused: %d)\n%s", matched, unsupported, wrong, refused, strings.Join(rs, "\n"))
}
