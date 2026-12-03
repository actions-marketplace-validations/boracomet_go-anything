// Tests for the comment attachment (comments/handle-comments.js port): compares where every
// comment is attached with what Prettier 3.10.1 attaches, from a JSONL file whose records carry
// {filepath, text, ast, options, attach} (attach: Prettier's [commentStart, ownerType,
// ownerStart, ownerEnd, "L"|"T"|"D", marker] rows and ["ignore", type, start, end] rows for
// nodes marked prettierIgnore, sorted by their JSON text, offsets in UTF-16 units).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"testing"

	"format_go/port/js/ast"
	"format_go/port/options"
)

type attachRecord struct {
	Filepath    string          `json:"filepath"`
	Options     map[string]any  `json:"options"`
	Text        string          `json:"text"`
	AST         json.RawMessage `json:"ast"`
	Attach      [][]any         `json:"attach"`
	AttachError string          `json:"attachError"`
}

func dumpAttachment(prog *ast.Program) []string {
	u16 := ast.UTF16Offsets(prog.Text)
	var rows []string
	seen := map[*ast.Node]bool{}
	var walk func(n *ast.Node)
	walk = func(n *ast.Node) {
		if n == nil || seen[n] {
			return
		}
		seen[n] = true
		if n.B("prettierIgnore") {
			b, _ := json.Marshal([]any{"ignore", n.Type, u16[n.Start], u16[n.End]})
			rows = append(rows, string(b))
		}
		for _, c := range n.Comments {
			kind := "D"
			if c.Leading {
				kind = "L"
			} else if c.Trailing {
				kind = "T"
			}
			b, _ := json.Marshal([]any{u16[c.Start], n.Type, u16[n.Start], u16[n.End], kind, commentMarker(c)})
			rows = append(rows, string(b))
		}
		n.Children(func(_ string, _ int, c *ast.Node) { walk(c) })
		// Non-node objects (Type "") are walked by Children too.
	}
	walk(prog.Root)
	sort.Strings(rows)
	return rows
}

func attachFor(prog *ast.Program, o *options.Options) (err error) {
	p := &printer{
		o:               o,
		text:            prog.Text,
		cache:           map[*ast.Node]D{},
		childCache:      map[*ast.Node][]*ast.Node{},
		comments:        prog.Comments,
		printedComments: map[*ast.Node]bool{},
	}
	defer func() {
		if r := recover(); r != nil {
			if u, ok := r.(unsupportedPanic); ok {
				err = u.err
				return
			}
			panic(r)
		}
	}()
	p.attachComments(prog.Root, prog.Comments)
	return nil
}

func TestCommentAttachment(t *testing.T) {
	file := os.Getenv("PRETTIER_GO_EXPECT_JSATTACH")
	if file == "" {
		t.Skip("PRETTIER_GO_EXPECT_JSATTACH not set")
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<28)
	filter := os.Getenv("JSPRINT_FILTER")
	var match, unsupported, wrong int
	for sc.Scan() {
		var rec attachRecord
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatal(err)
		}
		if rec.AST == nil || rec.Attach == nil || (filter != "" && !strings.Contains(rec.Filepath, filter)) {
			continue
		}
		prog, err := loadProgram(rec.AST, rec.Text)
		if err != nil {
			t.Fatalf("%s: %v", rec.Filepath, err)
		}
		o := options.Defaults()
		o.Parser = "typescript"
		if v, ok := rec.Options["experimentalTernaries"].(bool); ok {
			o.ExperimentalTernaries = v
		}
		if err := attachFor(prog, &o); err != nil {
			if !errors.Is(err, options.ErrUnsupported) {
				t.Fatalf("%s: %v", rec.Filepath, err)
			}
			unsupported++
			if os.Getenv("JSPRINT_SHOW_UNSUPPORTED") != "" {
				t.Logf("UNSUPPORTED %s: %v", rec.Filepath, err)
			}
			continue
		}
		got := dumpAttachment(prog)
		var want []string
		for _, r := range rec.Attach {
			b, _ := json.Marshal(r)
			want = append(want, string(b))
		}
		sort.Strings(want)
		if strings.Join(got, "\n") == strings.Join(want, "\n") {
			match++
			continue
		}
		wrong++
		gs, ws := map[string]bool{}, map[string]bool{}
		for _, g := range got {
			gs[g] = true
		}
		for _, w := range want {
			ws[w] = true
		}
		var diff []string
		for _, w := range want {
			if !gs[w] {
				diff = append(diff, "- "+w)
			}
		}
		for _, g := range got {
			if !ws[g] {
				diff = append(diff, "+ "+g)
			}
		}
		if len(diff) > 12 {
			diff = diff[:12]
		}
		t.Errorf("WRONG %s:\n%s", rec.Filepath, strings.Join(diff, "\n"))
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("attachment: match %d, unsupported %d, wrong %d", match, unsupported, wrong)
}
