package syntax

import "testing"

func TestJavaParses(t *testing.T) {
	src := []byte("package a;\npublic final class S { public static int f(int x) { return x; } }\n")
	tree, err := Parse(Java, src)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.Root().HasError() || tree.Root().Kind() != "program" {
		t.Fatalf("parse: %s", tree.Root().ToSexp())
	}
}
