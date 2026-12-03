package codegen

import "testing"

// test_c_decl (codegen_c.rs:1036): a declaration of name with a C type of the prototypes. The
// pointer part from the first `*` stays as written, so an inner `const` is kept.
func TestParityCDecl(t *testing.T) {
	for _, c := range []struct{ cType, name, want string }{
		{"int", "count", "int count"},
		{"uint32_t", "len", "uint32_t len"},
		{"int *", "out", "int *out"},
		{"char **", "argv", "char **argv"},
		{"const uint8_t *", "in", "const uint8_t *in"},
		{"const char **", "names", "const char **names"},
		{"void *", "ptr", "void *ptr"},
		{"const void *", "data", "const void *data"},
		{"const char *const *", "argv", "const char *const *argv"},
		// The spellings the C plugin's prototypes give (typedefs resolved, no spaces).
		{"const char*", "s", "const char *s"},
		{"int64_t*", "hi", "int64_t *hi"},
		{"_Bool", "ok", "bool ok"},
	} {
		if got := CDecl(c.cType, c.name); got != c.want {
			t.Errorf("CDecl(%q, %q) = %q, want %q", c.cType, c.name, got, c.want)
		}
	}
}
