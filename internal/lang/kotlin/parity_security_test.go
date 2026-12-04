package kotlin

import (
	"os"
	"path/filepath"
	"testing"
)

// Port of rust-anything's tests/security_regressions.rs
// kotlin_expression_body_without_return_type_is_blocked: the return type of `fun add(...) = a + b`
// is inferred, so the bridge cannot know it and keeps the function in Kotlin.
func TestParityKotlinExpressionBodyWithoutReturnTypeIsBlocked(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Demo.kt"), []byte("package demo\nfun add(a: Int, b: Int) = a + b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ux, err := Plugin{}.Exports(root, "Demo.kt")
	if err != nil {
		t.Fatal(err)
	}
	if len(ux.Exports) != 0 || len(ux.Kept) != 1 || ux.Kept[0].Name != "add" {
		t.Fatalf("exports %+v, kept %+v; want add kept", ux.Exports, ux.Kept)
	}
}
