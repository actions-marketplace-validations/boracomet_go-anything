package printer

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"format_go/port/doc"
	"format_go/port/options"
)

type expectRecord struct {
	Filepath   string          `json:"filepath"`
	Options    map[string]any  `json:"options"`
	Text       string          `json:"text"`
	AST        json.RawMessage `json:"ast"`
	Output     *string         `json:"output"`
	OutputTS   *string         `json:"outputTS"`
	ParseError string          `json:"parseError"`
}

func parserFor(fp string) string {
	switch strings.ToLower(filepath.Ext(fp)) {
	case ".ts", ".tsx", ".mts", ".cts":
		return "typescript"
	}
	return "babel"
}

func optionsFor(rec *expectRecord) *options.Options {
	o := options.Defaults()
	o.Filepath = rec.Filepath
	o.Parser = parserFor(rec.Filepath)
	if v := os.Getenv("JSPRINT_PARSER"); v != "" {
		o.Parser = v
	}
	for k, v := range rec.Options {
		switch k {
		case "printWidth":
			o.PrintWidth = int(v.(float64))
		case "tabWidth":
			o.TabWidth = int(v.(float64))
		case "useTabs":
			o.UseTabs = v.(bool)
		case "semi":
			o.Semi = v.(bool)
		case "singleQuote":
			o.SingleQuote = v.(bool)
		case "trailingComma":
			o.TrailingComma = v.(string)
		case "bracketSpacing":
			o.BracketSpacing = v.(bool)
		case "arrowParens":
			o.ArrowParens = v.(string)
		case "quoteProps":
			o.QuoteProps = v.(string)
		}
	}
	return &o
}

// formatRecord prints the record's AST with the port.
func formatRecord(rec *expectRecord) (string, error) {
	prog, err := loadProgram(rec.AST, rec.Text)
	if err != nil {
		return "", err
	}
	o := optionsFor(rec)
	d, err := Doc(prog, o)
	if err != nil {
		return "", err
	}
	return doc.PrintDocToString(d, o.DocOptions()), nil
}

func TestExpectations(t *testing.T) {
	env := os.Getenv("PRETTIER_GO_EXPECT_JSPRINT")
	if env == "" {
		t.Skip("PRETTIER_GO_EXPECT_JSPRINT not set")
	}
	filter := os.Getenv("JSPRINT_FILTER")
	verbose := os.Getenv("JSPRINT_VERBOSE") != ""
	showUnsupported := os.Getenv("JSPRINT_SHOW_UNSUPPORTED") != ""
	debugPanics = os.Getenv("JSPRINT_PANIC") != ""
	for _, file := range strings.Split(env, ",") {
		f, err := os.Open(file)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<20), 64<<20)
		matched, unsupported, wrong, skipped, tsOnly, printedErr := 0, 0, 0, 0, 0, 0
		reasons := map[string]int{}
		for sc.Scan() {
			if len(sc.Bytes()) == 0 {
				continue
			}
			var rec expectRecord
			if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
				t.Fatal(err)
			}
			if filter != "" && !strings.Contains(rec.Filepath, filter) {
				continue
			}
			if rec.AST == nil {
				skipped++
				continue
			}
			if os.Getenv("JSPRINT_PARSER") == "typescript" && rec.OutputTS != nil {
				// the second expectation: what Prettier prints with {parser: "typescript"}
				rec.Output = rec.OutputTS
			}
			if rec.Output == nil {
				// Prettier errors on this file (its parser rejects it); the printer must not
				// print it (the parser port normally rejects it first).
				skipped++
				if _, err := formatRecord(&rec); err == nil {
					printedErr++
					if os.Getenv("JSPRINT_SHOW_ERRORS") != "" {
						t.Logf("prettier errors, port printed: %s", rec.Filepath)
					}
				}
				continue
			}
			got, err := formatRecord(&rec)
			if err != nil {
				if errUnsupported(err) {
					unsupported++
					msg := err.Error()
					if i := strings.Index(msg, ": "); i >= 0 {
						msg = msg[i+2:]
					}
					if len(msg) > 60 {
						msg = msg[:60]
					}
					reasons[msg]++
					if showUnsupported {
						t.Logf("unsupported %s: %v", rec.Filepath, err)
					}
					continue
				}
				t.Errorf("%s: %v", rec.Filepath, err)
				wrong++
				continue
			}
			if got == *rec.Output {
				matched++
				continue
			}
			if rec.OutputTS != nil && got == *rec.OutputTS {
				tsOnly++
			}
			wrong++
			if verbose {
				t.Errorf("WRONG %s\n%s", rec.Filepath, firstDiff(*rec.Output, got))
			} else {
				t.Errorf("WRONG %s", rec.Filepath)
			}
		}
		f.Close()
		type kv struct {
			k string
			v int
		}
		var rs []kv
		for k, v := range reasons {
			rs = append(rs, kv{k, v})
		}
		sort.Slice(rs, func(i, j int) bool { return rs[i].v > rs[j].v })
		var sb strings.Builder
		for i, r := range rs {
			if i >= 25 {
				break
			}
			fmt.Fprintf(&sb, "\n  %4d %s", r.v, r.k)
		}
		t.Logf("%s: matched %d, unsupported %d, wrong %d (of which equal to typescript-parser output %d), skipped %d (Prettier errors but the port prints: %d)%s",
			filepath.Base(file), matched, unsupported, wrong, tsOnly, skipped, printedErr, sb.String())
	}
}

func firstDiff(want, got string) string {
	wl, gl := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < len(wl) || i < len(gl); i++ {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w != g {
			lo := i - 3
			if lo < 0 {
				lo = 0
			}
			var sb strings.Builder
			for j := lo; j < i+4; j++ {
				if j < len(wl) {
					fmt.Fprintf(&sb, "  want %4d| %s\n", j+1, wl[j])
				}
			}
			for j := lo; j < i+4; j++ {
				if j < len(gl) {
					fmt.Fprintf(&sb, "  got  %4d| %s\n", j+1, gl[j])
				}
			}
			return sb.String()
		}
	}
	return ""
}
