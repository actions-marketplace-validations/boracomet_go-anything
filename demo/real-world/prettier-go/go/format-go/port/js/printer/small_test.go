package printer

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"

	"format_go/port/js/ast"
	"format_go/port/options"
)

// TestSmall prints the snippets of testdata/small.jsonl (ASTs and outputs from Prettier
// 3.10.1) and needs no environment.
func TestSmall(t *testing.T) {
	f, err := os.Open("testdata/small.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	n := 0
	for sc.Scan() {
		var rec expectRecord
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatal(err)
		}
		got, err := formatRecord(&rec)
		if err != nil {
			t.Errorf("%s: %v", rec.Filepath, err)
			continue
		}
		if got != *rec.Output {
			t.Errorf("%s:\n%s", rec.Filepath, firstDiff(*rec.Output, got))
		}
		n++
	}
	if n == 0 {
		t.Fatal("no cases")
	}
}

// TestUnsupported checks that refused input is an ErrUnsupported error, not a panic.
func TestUnsupported(t *testing.T) {
	o := options.Defaults()
	o.Parser = "typescript"
	root := ast.New("Program", 0, 3)
	root.Set("body", []*ast.Node{ast.New("NoSuchStatement", 0, 3)})
	_, err := Doc(&ast.Program{Root: root, Text: "abc"}, &o)
	if !errUnsupported(err) {
		t.Fatalf("got %v, want ErrUnsupported", err)
	}
	o.ExperimentalTernaries = true
	if _, err := Doc(&ast.Program{Root: ast.New("Program", 0, 0)}, &o); !errUnsupported(err) {
		t.Fatalf("experimentalTernaries: got %v", err)
	}
}
