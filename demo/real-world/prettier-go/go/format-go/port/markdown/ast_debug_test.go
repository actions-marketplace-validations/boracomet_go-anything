package markdown

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func jstr(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

func optStr(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func dumpAST(n *Node, d int, out *[]string) {
	f := []string{n.Type, fmt.Sprintf("%d-%d", n.Pos.start.offset, n.Pos.end.offset),
		fmt.Sprintf("%d:%d", n.Pos.start.line, n.Pos.start.column), fmt.Sprintf("%d:%d", n.Pos.end.line, n.Pos.end.column)}
	add := func(k string, v any) { f = append(f, k+"="+jstr(v)) }
	t := n.Type
	if t != "frontMatter" {
		if n.hasValueField() {
			if t == "wikiLink" && n.Value == "" {
				add("value", nil)
			} else {
				add("value", n.Value)
			}
		}
		if t == "link" || t == "image" || t == "definition" {
			add("url", n.URL)
		}
		if t == "heading" {
			add("depth", n.Depth)
		}
		if t == "list" {
			add("ordered", n.Ordered)
			if n.HasStart {
				add("start", n.Start)
			} else {
				add("start", nil)
			}
			add("spread", n.Spread)
		}
		if t == "listItem" {
			add("spread", n.Spread)
			switch n.Checked {
			case 0:
				add("checked", nil)
			case 1:
				add("checked", false)
			case 2:
				add("checked", true)
			}
		}
		if t == "code" {
			add("lang", optStr(n.Lang))
			add("meta", optStr(n.Meta))
		}
		if t == "math" {
			add("meta", optStr(n.Meta))
		}
		if t == "link" || t == "image" || t == "definition" {
			add("title", optStr(n.Title))
		}
		if t == "image" || t == "imageReference" {
			add("alt", optStr(n.Alt))
		}
		if t == "definition" || t == "linkReference" || t == "imageReference" || t == "footnoteReference" || t == "footnoteDefinition" {
			add("label", optStr(n.Label))
			add("identifier", n.Identifier)
		}
		if t == "linkReference" || t == "imageReference" {
			add("referenceType", n.ReferenceType)
		}
		if t == "table" {
			a := make([]any, len(n.Align))
			for i, x := range n.Align {
				if x != "" {
					a[i] = x
				}
			}
			add("align", a)
		}
	}
	*out = append(*out, strings.Repeat("  ", d)+strings.Join(f, " "))
	for _, c := range n.Children {
		dumpAST(c, d+1, out)
	}
}

// TestASTDump compares the parse tree with one dumped by Prettier (dumpast.mjs):
// PRETTIER_GO_MD_AST=<ast.jsonl>:<expect.jsonl>.
func TestASTDump(t *testing.T) {
	spec := os.Getenv("PRETTIER_GO_MD_AST")
	if spec == "" {
		t.Skip("PRETTIER_GO_MD_AST not set")
	}
	parts := strings.SplitN(spec, ":", 2)
	inputs := map[string]string{}
	f, _ := os.Open(parts[1])
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<26), 1<<26)
	for sc.Scan() {
		var l struct{ Name, Input string }
		_ = json.Unmarshal(sc.Bytes(), &l)
		inputs[l.Name] = l.Input
	}
	f.Close()
	f, _ = os.Open(parts[0])
	sc = bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<26), 1<<26)
	ok, bad := 0, 0
	for sc.Scan() {
		var l struct{ Name, Ast, Err string }
		_ = json.Unmarshal(sc.Bytes(), &l)
		text := strings.TrimPrefix(inputs[l.Name], "\uFEFF")
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
		var got string
		func() {
			defer func() {
				if r := recover(); r != nil {
					got = fmt.Sprint("PANIC ", r)
				}
			}()
			root, err := parseMarkdown(text)
			if err != nil {
				got = "ERR " + err.Error()
				return
			}
			var out []string
			dumpAST(root, 0, &out)
			got = strings.Join(out, "\n")
		}()
		if got == l.Ast {
			ok++
			continue
		}
		bad++
		if bad <= 5 {
			gl, wl := strings.Split(got, "\n"), strings.Split(l.Ast, "\n")
			for i := 0; i < len(gl) || i < len(wl); i++ {
				var g, w string
				if i < len(gl) {
					g = gl[i]
				}
				if i < len(wl) {
					w = wl[i]
				}
				if g != w {
					t.Errorf("%s line %d:\n got: %s\nwant: %s", l.Name, i, g, w)
					break
				}
			}
		} else {
			t.Errorf("%s differs", l.Name)
		}
	}
	t.Logf("ast ok=%d bad=%d", ok, bad)
}
