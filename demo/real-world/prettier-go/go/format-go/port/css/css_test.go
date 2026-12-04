package css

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

func TestSmall(t *testing.T) {
	cases := []struct{ parser, in, out string }{
		{"css", "a{color:red;background:BLUE}", "a {\n  color: red;\n  background: BLUE;\n}\n"},
		{"css", "@media (max-width:100px){a{margin:0 auto}}", "@media (max-width: 100px) {\n  a {\n    margin: 0 auto;\n  }\n}\n"},
		{"scss", "$map: (key: value, other: 1.50px);\n", "$map: (\n  key: value,\n  other: 1.5px,\n);\n"},
		{"less", "@color: #FFF;\n.a { .mixin(); color: @color }\n", "@color: #fff;\n.a {\n  .mixin();\n  color: @color;\n}\n"},
		{"css", "a > b ~ c, d{}\n", "a > b ~ c,\nd {\n}\n"},
	}
	for _, c := range cases {
		o := options.Defaults()
		o.Parser = c.parser
		got, err := format(t, c.in, &o)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got != c.out {
			t.Errorf("%q:\ngot  %q\nwant %q", c.in, got, c.out)
		}
	}
}

type expectLine struct {
	Name    string         `json:"name"`
	Parser  string         `json:"parser"`
	Options map[string]any `json:"options"`
	Input   string         `json:"input"`
	Output  *string        `json:"output"`
	Error   *string        `json:"error"`
}

func applyOptions(o *options.Options, m map[string]any) bool {
	for k, v := range m {
		switch k {
		case "filepath", "parser":
		case "printWidth":
			o.PrintWidth = int(v.(float64))
		case "tabWidth":
			o.TabWidth = int(v.(float64))
		case "useTabs":
			o.UseTabs = v.(bool)
		case "singleQuote":
			o.SingleQuote = v.(bool)
		case "trailingComma":
			o.TrailingComma = v.(string)
		default:
			return false
		}
	}
	return true
}

func TestExpect(t *testing.T) {
	path := os.Getenv("PRETTIER_GO_EXPECT_CSS")
	if path == "" {
		t.Skip("PRETTIER_GO_EXPECT_CSS is not set")
	}
	var matched, unsupported, wrong, errored int
	reasons := map[string]int{}
	for _, file := range strings.Split(path, string(os.PathListSeparator)) {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<20), 64<<20)
		for sc.Scan() {
			var l expectLine
			if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
				t.Fatal(err)
			}
			if l.Parser != "css" && l.Parser != "scss" && l.Parser != "less" {
				continue
			}
			if l.Output == nil {
				// Prettier throws: the port must refuse the input too.
				if l.Error == nil {
					continue
				}
				o := options.Defaults()
				o.Parser = l.Parser
				in := strings.ReplaceAll(strings.TrimPrefix(l.Input, "\ufeff"), "\r\n", "\n")
				if !applyOptions(&o, l.Options) || in == "" {
					continue
				}
				if _, err := Doc(in, &o); err == nil {
					wrong++
					t.Errorf("WRONG %s: Prettier throws (%s) but the port printed", l.Name, *l.Error)
				} else {
					errored++
				}
				continue
			}
			o := options.Defaults()
			o.Parser = l.Parser
			if os.Getenv("CSS_YAML_STUB") != "" {
				// Test-only: front matter "formatted" as its own lines (right only for
				// YAML that Prettier leaves as is); measures the front matter plumbing.
				o.Embed = func(parser, text string, _ *options.Options) (doc.Doc, error) {
					var parts []doc.Doc
					for _, l := range strings.Split(text, "\n") {
						parts = append(parts, l)
					}
					return doc.Join(doc.Hardline, parts), nil
				}
			}
			if !applyOptions(&o, l.Options) {
				unsupported++
				continue
			}
			in := strings.TrimPrefix(l.Input, "\ufeff")
			bom := len(in) != len(l.Input)
			in = strings.ReplaceAll(in, "\r\n", "\n")
			if in == "" {
				continue
			}
			got, err := format(t, in, &o)
			if err != nil {
				if !errors.Is(err, options.ErrUnsupported) {
					t.Errorf("%s: %v", l.Name, err)
				}
				unsupported++
				msg := err.Error()
				if len(msg) > 90 {
					msg = msg[:90]
				}
				reasons[msg]++
				if os.Getenv("CSS_VERBOSE") != "" {
					t.Logf("UNSUPPORTED %s: %v", l.Name, err)
				}
				continue
			}
			want := strings.ReplaceAll(*l.Output, "\r\n", "\n")
			if bom {
				got = "\ufeff" + got
			}
			if got != want {
				wrong++
				t.Errorf("WRONG %s\n--- got\n%s\n--- want\n%s", l.Name, got, want)
				continue
			}
			matched++
		}
		f.Close()
	}
	if os.Getenv("CSS_VERBOSE") != "" {
		for r, c := range reasons {
			t.Logf("%4d %s", c, r)
		}
	}
	t.Logf("matched %d, unsupported %d, wrong %d (Prettier errors refused: %d)", matched, unsupported, wrong, errored)
}
