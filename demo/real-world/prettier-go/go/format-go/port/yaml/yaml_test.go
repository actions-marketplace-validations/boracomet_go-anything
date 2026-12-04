package yaml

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

func format(text string, o *options.Options) (string, error) {
	d, err := Doc(text, o)
	if err != nil {
		return "", err
	}
	return doc.PrintDocToString(d, o.DocOptions()), nil
}

func defaults() *options.Options {
	o := options.Defaults()
	o.Parser = "yaml"
	return &o
}

func TestSmall(t *testing.T) {
	cases := []struct{ in, out string }{
		{"a:   1\nb:\n    - x\n    - y # c\n", "a: 1\nb:\n  - x\n  - y # c\n"},
		{"key: 'it''s'\n", "key: \"it's\"\n"},
		{"{a: 1,   b: [1,2]}\n", "{ a: 1, b: [1, 2] }\n"},
		{"--- # doc\nfoo: |\n    text\n    more\n...\n", "--- # doc\nfoo: |\n  text\n  more\n...\n"},
		{"# c1\n\n\na: &x 1\nb: *x\n", "# c1\n\na: &x 1\nb: *x\n"},
		{"%YAML 1.2\n---\n!!map\nx: y\n", "%YAML 1.2\n---\n!!map\nx: y\n"},
	}
	for _, c := range cases {
		got, err := format(c.in, defaults())
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got != c.out {
			t.Errorf("%q:\n got %q\nwant %q", c.in, got, c.out)
		}
	}
	for _, bad := range []string{"a: b: c\n", "[1, 2\n", "key: \"\\q\"\n", "- a\nb: c\n", "a: !<!> x\n"} {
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
		case "singleQuote":
			o.SingleQuote = v.(bool)
		case "proseWrap":
			o.ProseWrap = v.(string)
		case "trailingComma":
			o.TrailingComma = v.(string)
		default:
			return false
		}
	}
	return true
}

func TestExpectations(t *testing.T) {
	paths := os.Getenv("PRETTIER_GO_EXPECT_YAML")
	if paths == "" {
		t.Skip("PRETTIER_GO_EXPECT_YAML not set")
	}
	for _, p := range strings.Split(paths, string(os.PathListSeparator)) {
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
			if l.Parser != "yaml" {
				continue
			}
			text := strings.TrimPrefix(l.Input, "\uFEFF")
			text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
			if strings.TrimSpace(text) == "" {
				empty++
				continue
			}
			o := defaults()
			o.Filepath = l.Name
			if !applyOptions(o, l.Options) {
				unsupported++
				continue
			}
			got, err := format(text, o)
			if l.Output == nil {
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
				if os.Getenv("YAML_VERBOSE") != "" {
					t.Logf("unsupported %s: %v", l.Name, err)
				}
			case err != nil:
				wrong++
				t.Errorf("%s: unexpected error %v", l.Name, err)
			case got != *l.Output:
				wrong++
				t.Errorf("%s: wrong output\n--- input\n%s\n--- got\n%s\n--- want\n%s", l.Name, text, got, *l.Output)
			default:
				matched++
			}
		}
		f.Close()
		t.Logf("%s: matched %d, unsupported %d, wrong %d (Prettier errors refused %d, blank inputs skipped %d)", p, matched, unsupported, wrong, refused, empty)
	}
}
