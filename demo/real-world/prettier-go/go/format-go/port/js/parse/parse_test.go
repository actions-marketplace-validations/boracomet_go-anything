package parse

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"format_go/port/options"
)

// TestExpect compares Parse+ToJSON with Prettier's typescript AST for every line of the JSONL
// file in $PRETTIER_GO_EXPECT_JSPARSE ({filepath, text, ast}; a null ast means Prettier rejects
// the text, and Parse must then fail too).
func TestExpect(t *testing.T) {
	path := os.Getenv("PRETTIER_GO_EXPECT_JSPARSE")
	if path == "" {
		t.Skip("PRETTIER_GO_EXPECT_JSPARSE not set")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<30)
	matched, unsupported, different := 0, 0, 0
	reasons := map[string]int{}
	for sc.Scan() {
		var line struct {
			Filepath string          `json:"filepath"`
			Text     string          `json:"text"`
			AST      json.RawMessage `json:"ast"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatal(err)
		}
		prog, err := Parse(line.Text, line.Filepath)
		if len(line.AST) == 0 || string(line.AST) == "null" {
			// Prettier rejects this input: it must not parse.
			if err == nil {
				different++
				t.Errorf("%s: Prettier rejects this input, Parse accepted it: %.80q", line.Filepath, line.Text)
			} else {
				unsupported++
			}
			continue
		}
		if err != nil {
			if !errors.Is(err, options.ErrUnsupported) {
				t.Errorf("%s: %v", line.Filepath, err)
			}
			unsupported++
			msg := err.Error()
			if i := strings.Index(msg, " at "); i > 0 {
				msg = msg[:i]
			}
			reasons[msg]++
			if os.Getenv("JSPARSE_VERBOSE") != "" {
				t.Logf("unsupported %s: %v: %.80q", line.Filepath, err, line.Text)
			}
			continue
		}
		got, _ := ToJSON(prog)
		var a, b any
		if err := json.Unmarshal(got, &a); err != nil {
			t.Errorf("%s: bad JSON: %v", line.Filepath, err)
			different++
			continue
		}
		json.Unmarshal(line.AST, &b)
		if d := diff("", a, b); d != "" {
			different++
			t.Errorf("%s: AST differs: %s", line.Filepath, d)
			continue
		}
		matched++
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("matched %d, unsupported %d, different %d", matched, unsupported, different)
	if os.Getenv("JSPARSE_VERBOSE") != "" {
		type kv struct {
			k string
			v int
		}
		var l []kv
		for k, v := range reasons {
			l = append(l, kv{k, v})
		}
		sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v })
		for _, x := range l {
			t.Logf("%4d %s", x.v, x.k)
		}
	}
}

// diff returns a description of the first difference between got and want ("" if equal).
func diff(path string, got, want any) string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return fmt.Sprintf("%s: got %s, want object", path, short(got))
		}
		keys := map[string]bool{}
		for k := range w {
			keys[k] = true
		}
		for k := range g {
			keys[k] = true
		}
		var ks []string
		for k := range keys {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			gv, gok := g[k]
			wv, wok := w[k]
			if !gok || !wok {
				return fmt.Sprintf("%s.%s: got %s (present %v), want %s (present %v) [type %v]", path, k, short(gv), gok, short(wv), wok, w["type"])
			}
			if d := diff(path+"."+k, gv, wv); d != "" {
				return d
			}
		}
		return ""
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return fmt.Sprintf("%s: got %s, want %s", path, short(got), short(want))
		}
		for i := range w {
			if d := diff(fmt.Sprintf("%s[%d]", path, i), g[i], w[i]); d != "" {
				return d
			}
		}
		return ""
	}
	if !reflect.DeepEqual(got, want) {
		return fmt.Sprintf("%s: got %s, want %s", path, short(got), short(want))
	}
	return ""
}

func short(v any) string {
	b, _ := json.Marshal(v)
	if len(b) > 300 {
		b = append(b[:300], "..."...)
	}
	return string(b)
}

func TestSmall(t *testing.T) {
	// wants are Prettier 3.10.1's __debug.parse output for the same text and file.
	cases := []struct{ file, src, want string }{
		{"a.ts", "a ?? b;", `{"type":"Program","range":[0,7],"body":[{"type":"ExpressionStatement","expression":{"type":"LogicalExpression","operator":"??","left":{"type":"Identifier","decorators":[],"name":"a","optional":false,"range":[0,1]},"right":{"type":"Identifier","decorators":[],"name":"b","optional":false,"range":[5,6]},"range":[0,6]},"range":[0,7],"__contentEnd":6}],"comments":[],"sourceType":"module"}`},
		{"a.js", "// c\nx = `a${1}b`", `{"type":"Program","range":[0,17],"body":[{"type":"ExpressionStatement","expression":{"type":"AssignmentExpression","operator":"=","left":{"type":"Identifier","decorators":[],"name":"x","optional":false,"range":[5,6]},"right":{"type":"TemplateLiteral","expressions":[{"type":"Literal","raw":"1","value":1,"range":[13,14]}],"quasis":[{"type":"TemplateElement","tail":false,"value":{"cooked":"a","raw":"a"},"range":[10,11]},{"type":"TemplateElement","tail":true,"value":{"cooked":"b","raw":"b"},"range":[15,16]}],"range":[9,17]},"range":[5,17]},"range":[5,17]}],"comments":[{"type":"Line","range":[0,4],"value":" c"}],"sourceType":"module"}`},
		{"a.tsx", `<div a="&#65;">{x}</div>;`, `{"type":"Program","range":[0,25],"body":[{"type":"ExpressionStatement","expression":{"type":"JSXElement","children":[{"type":"JSXExpressionContainer","expression":{"type":"Identifier","decorators":[],"name":"x","optional":false,"range":[16,17]},"range":[15,18]}],"closingElement":{"type":"JSXClosingElement","name":{"type":"JSXIdentifier","name":"div","range":[20,23]},"range":[18,24]},"openingElement":{"type":"JSXOpeningElement","attributes":[{"type":"JSXAttribute","name":{"type":"JSXIdentifier","name":"a","range":[5,6]},"value":{"type":"Literal","raw":"\"&#65;\"","value":"A","range":[7,14]},"range":[5,14]}],"name":{"type":"JSXIdentifier","name":"div","range":[1,4]},"selfClosing":false,"range":[0,15]},"range":[0,24]},"range":[0,25],"__contentEnd":24}],"comments":[],"sourceType":"module"}`},
	}
	for _, c := range cases {
		prog, err := Parse(c.src, c.file)
		if err != nil {
			t.Fatalf("%q: %v", c.src, err)
		}
		got, _ := ToJSON(prog)
		var a, b any
		json.Unmarshal(got, &a)
		json.Unmarshal([]byte(c.want), &b)
		if d := diff("", a, b); d != "" {
			t.Errorf("%q: %s\n%s", c.src, d, got)
		}
	}
	for _, bad := range []string{"let = ;", "a b", "class {", "x = <div>", "for (var x = 1 in y);", "@dec enum E {}"} {
		if _, err := Parse(bad, "a.ts"); !errors.Is(err, options.ErrUnsupported) {
			t.Errorf("%q: want ErrUnsupported, got %v", bad, err)
		}
	}
}
