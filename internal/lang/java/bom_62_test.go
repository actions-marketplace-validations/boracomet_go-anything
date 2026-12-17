package java

import "testing"

func TestParity62JavaSourceWithBOM(t *testing.T) {
	src := "\xEF\xBB\xBFpackage p;\npublic class C {\n  public static int f(int x) { return x + 1; }\n}\n"
	fns := FileExports("C.java", []byte(src))
	if len(fns) != 1 || fns[0].Name != "f" {
		t.Fatalf("%+v", fns)
	}
}
