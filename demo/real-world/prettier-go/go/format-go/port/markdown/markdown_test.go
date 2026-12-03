package markdown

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

func noEmbed(parser, text string, o *options.Options) (doc.Doc, error) {
	return nil, options.Unsupported("embed %s", parser)
}

func format(t *testing.T, text string, o options.Options) (string, error) {
	t.Helper()
	text = strings.TrimPrefix(text, "\uFEFF")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if o.Parser == "" {
		o.Parser = "markdown"
	}
	if o.Embed == nil {
		o.Embed = noEmbed
	}
	d, err := Doc(text, &o)
	if err != nil {
		return "", err
	}
	return doc.PrintDocToString(d, o.DocOptions()), nil
}

func TestSmall(t *testing.T) {
	cases := []struct{ in, out string }{
		{"# Hello\n", "# Hello\n"},
		{"Hello *world*\n", "Hello _world_\n"},
		{"* a\n* b\n", "- a\n- b\n"},
		{"Title\n===\n\ntext  \nmore\n", "Title\n===\n\ntext  \nmore\n"},
		{"| a | b |\n|-|:-:|\n| ccc | d |\n", "| a   |  b  |\n| --- | :-: |\n| ccc |  d  |\n"},
		{"1. one\n1. two\n", "1. one\n1. two\n"},
		{"[link]( http://x.y \"t\" )\n", "[link](http://x.y \"t\")\n"},
		{"```\ncode\n```\n", "```\ncode\n```\n"},
		{"> quote\ncontinued\n", "> quote\n> continued\n"},
		{"---\n---\n\ntext\n", "---\n---\n\ntext\n"},
	}
	for _, c := range cases {
		got, err := format(t, c.in, options.Defaults())
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if got != c.out {
			t.Errorf("%q:\n got %q\nwant %q", c.in, got, c.out)
		}
	}
	// A code block in a language Prettier formats needs Embed.
	if _, err := format(t, "```js\nlet a\n```\n", options.Defaults()); !errors.Is(err, options.ErrUnsupported) {
		t.Errorf("js code block: want ErrUnsupported, got %v", err)
	}
}

type expectLine struct {
	Name    string         `json:"name"`
	Parser  string         `json:"parser"`
	Options map[string]any `json:"options"`
	Input   string         `json:"input"`
	Output  *string        `json:"output"`
}

func applyOptions(o *options.Options, m map[string]any) bool {
	for k, v := range m {
		switch k {
		case "filepath":
			o.Filepath, _ = v.(string)
		case "proseWrap":
			o.ProseWrap, _ = v.(string)
		case "printWidth":
			f, _ := v.(float64)
			o.PrintWidth = int(f)
		case "tabWidth":
			f, _ := v.(float64)
			o.TabWidth = int(f)
		case "useTabs":
			o.UseTabs, _ = v.(bool)
		case "singleQuote":
			o.SingleQuote, _ = v.(bool)
		default:
			return false
		}
	}
	return true
}

// TestExpectations reads PRETTIER_GO_EXPECT_MARKDOWN (JSONL from scripts/expect.mjs) and
// requires, for each markdown line with an output, the same output or ErrUnsupported.
func TestExpectations(t *testing.T) {
	path := os.Getenv("PRETTIER_GO_EXPECT_MARKDOWN")
	if path == "" {
		t.Skip("PRETTIER_GO_EXPECT_MARKDOWN not set")
	}
	for _, p := range strings.Split(path, string(os.PathListSeparator)) {
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<26), 1<<26)
		matched, unsup, wrong, internal := 0, 0, 0, 0
		reasons := map[string]int{}
		for sc.Scan() {
			var l expectLine
			if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
				t.Fatal(err)
			}
			if l.Output == nil || l.Parser != "markdown" {
				continue
			}
			o := options.Defaults()
			if !applyOptions(&o, l.Options) {
				unsup++
				continue
			}
			got, err := format(t, l.Input, o)
			if err != nil {
				if errors.Is(err, errInternal) {
					internal++
					t.Errorf("%s: %v", l.Name, err)
				}
				if !errors.Is(err, options.ErrUnsupported) {
					t.Errorf("%s: %v", l.Name, err)
				}
				unsup++
				msg := err.Error()
				if i := strings.Index(msg, ": "); i >= 0 {
					msg = msg[i+2:]
				}
				if len(msg) > 60 {
					msg = msg[:60]
				}
				reasons[msg]++
				if os.Getenv("MD_VERBOSE") != "" {
					t.Logf("unsupported %s: %v", l.Name, err)
				}
				continue
			}
			if got != *l.Output {
				wrong++
				t.Errorf("%s: wrong output\n--- got\n%s\n--- want\n%s", l.Name, got, *l.Output)
				continue
			}
			matched++
		}
		f.Close()
		t.Logf("%s: matched=%d unsupported=%d wrong=%d internal=%d", p, matched, unsup, wrong, internal)
		for r, c := range reasons {
			t.Logf("  %4d %s", c, r)
		}
	}
}
