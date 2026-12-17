package codegen

import "testing"

func TestParity62TemplateLiteralMapsToString(t *testing.T) {
	if got := ParseType("`user-${number}`"); got.Kind != Str {
		t.Fatalf("template literal type: got %v, want Str", got)
	}
}
