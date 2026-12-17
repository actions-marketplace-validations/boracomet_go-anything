package csharp

import "testing"

func TestParity62CSharpSourceWithBOM(t *testing.T) {
	src := "\xEF\xBB\xBFnamespace N { public static class C { public static int F(int x) { return x + 1; } } }\n"
	fns, _ := Read("C.cs", []byte(src), nil)
	if len(fns) != 1 || fns[0].Name != "F" {
		t.Fatalf("%+v", fns)
	}
}
