package c

import (
	"testing"

	"github.com/boracomet/go-anything/internal/syntax"
)

// Upstream post-6.2 lang/c.rs: one typedef with several declarators, and an unsized char array
// parameter (`const char text[]`) that decays to a string.
func TestParity62PostScalarAliasesAndAdjustedCharArrays(t *testing.T) {
	tree, err := syntax.Parse(syntax.C, []byte("typedef unsigned int Count, *Pointer, Size;"))
	if err != nil {
		t.Fatal(err)
	}
	defs := typedefs(tree)
	if defs["Size"] != "unsigned int" || defs["Count"] != "unsigned int" {
		t.Errorf("%v", defs)
	}
	if _, ok := defs["Pointer"]; ok {
		t.Errorf("a pointer typedef is not a scalar alias: %v", defs)
	}
	found := Prototypes("", "demo.c", []byte("int first(const char text[]) {return text[0];}"))
	if len(found) != 1 || found[0].Blocker != "" || len(found[0].Params) != 1 || found[0].Params[0].Kind != Str {
		t.Errorf("%+v", found)
	}
}
