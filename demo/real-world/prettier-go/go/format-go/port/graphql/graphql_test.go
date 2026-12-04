package graphql

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"format_go/port/doc"
	"format_go/port/options"
)

func format(t *testing.T, text string, o *options.Options) (string, error) {
	t.Helper()
	d, err := Doc(text, o)
	if err != nil {
		return "", err
	}
	return doc.PrintDocToString(d, o.DocOptions()), nil
}

func defaults() *options.Options {
	o := options.Defaults()
	o.Parser = "graphql"
	return &o
}

func TestSmall(t *testing.T) {
	cases := []struct{ in, out string }{
		{"query   Q($a:Int=1){a(x:$a){b,c}}", "query Q($a: Int = 1) {\n  a(x: $a) {\n    b\n    c\n  }\n}\n"},
		{"{a}", "{\n  a\n}\n"},
		{"# top\ntype T implements A & B @d { f: [String!]! # trailing\n}\n", "# top\ntype T implements A & B @d {\n  f: [String!]! # trailing\n}\n"},
		{"union U = A | B", "union U = A | B\n"},
		{`"""  doc  """ scalar S`, "\"\"\"\ndoc\n\"\"\"\nscalar S\n"},
		{"{ a(o: {x: 1, y: [1,2]}) }", "{\n  a(o: { x: 1, y: [1, 2] })\n}\n"},
		{"query {\n  # only\n}\n", "query {\n  # only\n}\n"},
	}
	for _, c := range cases {
		got, err := format(t, c.in, defaults())
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got != c.out {
			t.Errorf("%q:\n got %q\nwant %q", c.in, got, c.out)
		}
	}
	for _, bad := range []string{"{", "query Q { a(x: ) }", "type T implements A, B { a: Int }"} {
		if _, err := Doc(bad, defaults()); !errors.Is(err, options.ErrUnsupported) {
			t.Errorf("%q: want ErrUnsupported, got %v", bad, err)
		}
	}
}

type expectLine struct {
	Name    string         `json:"name"`
	Parser  string         `json:"parser"`
	Options map[string]any `json:"options"`
	Input   string         `json:"input"`
	Output  *string        `json:"output"`
	Error   string         `json:"error"`
}

func applyOptions(o *options.Options, m map[string]any) bool {
	for k, v := range m {
		switch k {
		case "filepath":
		case "printWidth":
			o.PrintWidth = int(v.(float64))
		case "tabWidth":
			o.TabWidth = int(v.(float64))
		case "useTabs":
			o.UseTabs = v.(bool)
		case "bracketSpacing":
			o.BracketSpacing = v.(bool)
		case "trailingComma":
			o.TrailingComma = v.(string)
		case "endOfLine":
			o.EndOfLine = v.(string)
		default:
			return false
		}
	}
	return true
}

func TestExpectations(t *testing.T) {
	path := os.Getenv("PRETTIER_GO_EXPECT_GRAPHQL")
	if path == "" {
		t.Skip("PRETTIER_GO_EXPECT_GRAPHQL not set")
	}
	for _, p := range strings.Split(path, string(os.PathListSeparator)) {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<20), 64<<20)
		matched, unsupported, wrong, empty, refused := 0, 0, 0, 0, 0
		for sc.Scan() {
			var l expectLine
			if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
				t.Fatal(err)
			}
			if l.Parser != "graphql" {
				continue
			}
			if jsTrim(l.Input) == "" {
				// Prettier's core returns "" before parsing: the dispatcher's job.
				empty++
				continue
			}
			o := defaults()
			o.Filepath = l.Name
			if !applyOptions(o, l.Options) {
				unsupported++
				continue
			}
			text := strings.TrimPrefix(strings.ReplaceAll(l.Input, "\r\n", "\n"), "\uFEFF")
			got, err := format(t, text, o)
			if l.Output == nil {
				// Prettier throws (a syntax error): only ErrUnsupported is right.
				if errors.Is(err, options.ErrUnsupported) {
					refused++
				} else {
					wrong++
					t.Errorf("%s: Prettier fails (%s) but the port returned %v", l.Name, l.Error, err)
				}
				continue
			}
			switch {
			case errors.Is(err, options.ErrUnsupported):
				unsupported++
				if os.Getenv("GRAPHQL_VERBOSE") != "" {
					t.Logf("unsupported %s: %v", l.Name, err)
				}
			case err != nil:
				wrong++
				t.Errorf("%s: unexpected error %v", l.Name, err)
			case got != *l.Output:
				wrong++
				t.Errorf("%s: wrong output\n--- got\n%s\n--- want\n%s", l.Name, got, *l.Output)
			default:
				matched++
			}
		}
		f.Close()
		t.Logf("%s: matched %d, unsupported %d, wrong %d (Prettier errors refused %d, blank inputs skipped %d)", p, matched, unsupported, wrong, refused, empty)
	}
}
