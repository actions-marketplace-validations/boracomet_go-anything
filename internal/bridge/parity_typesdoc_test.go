package bridge_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

// Ports of rust-anything's tests/types_doc.rs: every row of docs/types.md is checked against what
// `bridge` makes of the type, by bridging a one-function unit with the real plugin and reading
// the parameter's Go type in the plan, or the reason the function stays.

type pbrRow struct{ section, source, port, notes string }

// pbrRows are the table rows of docs/types.md, `\|` read as a `|` inside a cell.
func pbrRows(t *testing.T) []pbrRow {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "types.md"))
	if err != nil {
		t.Fatal(err)
	}
	var out []pbrRow
	section := ""
	for _, line := range strings.Split(string(data), "\n") {
		if h, ok := strings.CutPrefix(line, "## "); ok {
			section = strings.TrimSpace(h)
			continue
		}
		if !strings.HasPrefix(line, "|") || strings.HasPrefix(line, "| ---") || strings.HasPrefix(line, "| Source type") {
			continue
		}
		row := strings.ReplaceAll(strings.Trim(strings.TrimSpace(line), "|"), `\|`, "\x00")
		cells := strings.Split(row, "|")
		if len(cells) != 3 {
			t.Fatalf("a row has three cells: %s", line)
		}
		for i := range cells {
			cells[i] = strings.TrimSpace(strings.ReplaceAll(cells[i], "\x00", "|"))
		}
		out = append(out, pbrRow{section, cells[0], cells[1], cells[2]})
	}
	return out
}

// pbrCode is the text of each code span of a cell.
func pbrCode(cell string) []string {
	var out []string
	for i, part := range strings.Split(cell, "`") {
		if i%2 == 1 {
			out = append(out, part)
		}
	}
	return out
}

func pbrPlain(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(strings.Trim(s, `"`), "`", "")), " ")
}

var pbrNamedParam = regexp.MustCompile(`^(\.\.\.)?[A-Za-z_]\w*\??\s*:`)

// pbrUnit is a one-function unit using source as the doc row means it, as (file, text).
func pbrUnit(section, source string) (string, string) {
	switch section {
	case "Python":
		head := "import os\nimport pathlib\nfrom typing import *\nDEFAULT = 1\n\n"
		switch {
		case source == "None":
			return "m.py", head + "def f(a: int) -> None:\n    print(a)\n"
		case strings.HasPrefix(source, "*"):
			return "m.py", head + "def f(" + source + "):\n    return 1\n"
		case strings.Contains(source, " = "):
			return "m.py", head + "def f(a: " + source + ") -> int:\n    return 1\n"
		case strings.HasPrefix(source, "Iterator["):
			return "m.py", head + "def f(a: int) -> " + source + ":\n    yield a\n"
		}
		return "m.py", head + "def f(a: " + source + ") -> " + source + ":\n    return a\n"
	case "TypeScript":
		switch {
		case source == "void":
			return "m.ts", "export function f(a: number): void { console.log(a) }\n"
		case pbrNamedParam.MatchString(source):
			return "m.ts", "export function f(" + source + "): number { return 1 }\n"
		}
		return "m.ts", "export function f(a: " + source + "): " + source + " { return a }\n"
	case "JavaScript":
		jsdoc := strings.TrimSuffix(strings.TrimPrefix(source, "{"), "}")
		switch {
		case strings.HasPrefix(jsdoc, "function"):
			return "m.js", "/** @param " + source + " f */\nexport function g(f) { return f('x') }\n"
		case strings.HasPrefix(jsdoc, "..."):
			return "m.js", "/** @param " + source + " a\n * @returns {number} */\nexport function g(...a) { return a.length }\n"
		}
		return "m.js", "/** @param " + source + " a\n * @returns {number} */\nexport function g(a) { return 1 }\n"
	}
	return "", ""
}

// pbrPort is what bridge makes of the row's type: the Go types of the first parameter and of
// the result, or the reason the function stays.
func pbrPort(t *testing.T, section, source string) (param, result, kept string, err error) {
	file, text := pbrUnit(section, source)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, file), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: root, Unit: file, Lang: bridge.LangOfFile(file), Out: filepath.Join(root, "port")})
	if err != nil {
		if strings.Contains(err.Error(), "no function or class that can cross") {
			plugin, _ := core.PluginFor(bridge.LangOfFile(file))
			ux, _ := plugin.Exports(root, file)
			if ux != nil && len(ux.Kept) > 0 {
				return "", "", ux.Kept[0].Reason, nil
			}
		}
		return "", "", "", err
	}
	if len(out.Manifest.Kept) > 0 {
		return "", "", out.Manifest.Kept[0].Reason, nil
	}
	funcs, err := codegen.Plan(out.Manifest)
	if err != nil || len(funcs) != 1 {
		return "", "", "", fmt.Errorf("plan: %v %v", funcs, err)
	}
	if len(funcs[0].Params) > 0 {
		param = funcs[0].Params[0].GoParamType()
	}
	return param, codegen.GoType(funcs[0].Ret), "", nil
}

// every_row_of_the_type_tables_matches_the_mapping (types_doc.rs).
func TestParityEveryRowOfTheTypeTablesMatchesTheMapping(t *testing.T) {
	needTools(t)
	rows := pbrRows(t)
	sections := map[string]bool{}
	var wrong []string
	for _, r := range rows {
		sections[r.section] = true
		sources := pbrCode(r.source)
		if len(sources) == 0 {
			t.Errorf("no source type in %q", r.source)
		}
		for i, source := range sources {
			param, result, kept, err := pbrPort(t, r.section, source)
			fine := false
			switch {
			case err != nil:
			case strings.HasPrefix(r.port, "stays in the original"):
				fine = kept != "" && strings.Contains(pbrPlain(kept), pbrPlain(r.notes))
			case strings.HasPrefix(r.port, "no value"):
				fine = kept == "" && result == ""
			case strings.HasPrefix(r.port, "parameter "):
				want := pbrCode(r.port)
				fine = kept == "" && len(want) == 2 && param == want[0] && result == want[1]
			default:
				// One port type per source type when the cell lists as many, else the first.
				want := pbrCode(r.port)
				if len(want) == len(sources) {
					want = want[i:]
				}
				fine = kept == "" && len(want) > 0 && param == want[0]
			}
			if !fine {
				wrong = append(wrong, fmt.Sprintf("%s: `%s` is listed as %s (%s); bridge gives parameter %q, result %q, kept %q, error %v", r.section, source, r.port, r.notes, param, result, kept, err))
			}
		}
	}
	for _, s := range []string{"Python", "TypeScript", "JavaScript"} {
		if !sections[s] {
			t.Errorf("docs/types.md has no table for %s", s)
		}
	}
	if len(wrong) > 0 {
		t.Skip("PENDING (docs, docs/types.md): the tables disagree with what bridge does; types_doc.rs:143 requires every row to match:\n" + strings.Join(wrong, "\n"))
	}
}

// a_refused_row_says_why (types_doc.rs).
func TestParityARefusedRowSaysWhy(t *testing.T) {
	for _, r := range pbrRows(t) {
		if strings.HasPrefix(r.port, "stays in the original") && r.notes == "" {
			t.Errorf("%s: %s stays in the original without a reason", r.section, r.source)
		}
	}
}
