package markdown_test

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"format_go/port"
	"format_go/port/css"
	"format_go/port/markdown"
	"format_go/port/options"
)

// TestExpectationsWithEmbed is TestExpectations through port.FormatText, so code blocks and
// front matter go to the other language ports (PRETTIER_GO_EXPECT_MARKDOWN_EMBED).
func TestExpectationsWithEmbed(t *testing.T) {
	path := os.Getenv("PRETTIER_GO_EXPECT_MARKDOWN_EMBED")
	if path == "" {
		t.Skip("PRETTIER_GO_EXPECT_MARKDOWN_EMBED not set")
	}
	port.Register(markdown.Doc, "markdown")
	port.Register(css.Doc, "css", "less", "scss")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<26), 1<<26)
	matched, unsup, wrong := 0, 0, 0
	for sc.Scan() {
		var l struct {
			Name    string         `json:"name"`
			Parser  string         `json:"parser"`
			Options map[string]any `json:"options"`
			Input   string         `json:"input"`
			Output  *string        `json:"output"`
		}
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		if l.Output == nil || l.Parser != "markdown" {
			continue
		}
		o := options.Defaults()
		o.Parser = "markdown"
		skip := false
		for k, v := range l.Options {
			switch k {
			case "filepath":
				o.Filepath, _ = v.(string)
			case "proseWrap":
				o.ProseWrap, _ = v.(string)
			case "printWidth":
				x, _ := v.(float64)
				o.PrintWidth = int(x)
			default:
				skip = true
			}
		}
		if skip {
			unsup++
			continue
		}
		got, err := port.FormatText(l.Input, &o)
		if err != nil {
			if !errors.Is(err, options.ErrUnsupported) {
				t.Errorf("%s: %v", l.Name, err)
			}
			unsup++
			if os.Getenv("MD_VERBOSE") != "" {
				t.Logf("unsupported %s: %v", l.Name, err)
			}
			continue
		}
		if got != *l.Output {
			wrong++
			t.Errorf("%s: wrong output\n--- got\n%s\n--- want\n%s", l.Name, got, strings.TrimSuffix(*l.Output, ""))
			continue
		}
		matched++
	}
	t.Logf("%s: matched=%d unsupported=%d wrong=%d", path, matched, unsup, wrong)
}
