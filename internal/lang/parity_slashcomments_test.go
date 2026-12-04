package lang

import (
	"strings"
	"testing"
)

// Ports of the without_slash_comments tests of rust-anything's src/lang/syntax.rs.

func TestParityABlockCommentMarkerInsideALineCommentDoesNotSwallowTheNextLines(t *testing.T) {
	out := WithoutSlashComments("// generated into build/*.jar\nimplementation(\"a:b:1\")\nimplementation(\"c:d:2\")\n")
	if !strings.Contains(out, `implementation("a:b:1")`) || !strings.Contains(out, `implementation("c:d:2")`) {
		t.Errorf("%q", out)
	}
}

func TestParitySlashCommentsAreRemovedAndBlockCommentsStillAre(t *testing.T) {
	out := WithoutSlashComments("// implementation(\"old:one:1\")\nimplementation(\"a:b:1\") // trailing note\n" +
		"/* implementation(\"gone:two:2\") */\nimplementation(\"c:d:2\")")
	for _, gone := range []string{"old:one", "trailing note", "gone:two"} {
		if strings.Contains(out, gone) {
			t.Errorf("%s stayed: %q", gone, out)
		}
	}
	if !strings.Contains(out, "a:b:1") || !strings.Contains(out, "c:d:2") {
		t.Errorf("%q", out)
	}
}

func TestParityASlashPairInsideAStringStays(t *testing.T) {
	out := WithoutSlashComments("implementation(\"a:b:1\")\nval url = \"https://example.test/x\"\n")
	if !strings.Contains(out, "https://example.test/x") || !strings.Contains(out, "a:b:1") {
		t.Errorf("%q", out)
	}
}
