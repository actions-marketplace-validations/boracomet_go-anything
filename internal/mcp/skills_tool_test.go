package mcp

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/skills"
)

func TestMCPSkillsToolListGetAndErrors(t *testing.T) {
	got := session(t, Config{},
		req(1, "tools/call", `{"name":"skills","arguments":{}}`),
		req(2, "tools/call", `{"name":"skills","arguments":{"action":"list"}}`),
		req(3, "tools/call", `{"name":"skills","arguments":{"action":"get","name":"port-partial-updates"}}`),
		req(4, "tools/call", `{"name":"skills","arguments":{"action":"get"}}`),
		req(5, "tools/call", `{"name":"skills","arguments":{"action":"get","name":"does-not-exist"}}`),
		req(6, "tools/call", `{"name":"skills","arguments":{"action":"list","name":"port-cli"}}`),
		req(7, "tools/call", `{"name":"skills","arguments":{"action":"bogus"}}`),
	)

	// Default action and explicit action=list both return all 16 skills.
	for _, id := range []string{"1", "2"} {
		res := resultOf(t, got[id])
		if res["isError"] == true {
			t.Fatalf("id %s returned error: %v", id, res)
		}
		sc := res["structuredContent"].(map[string]any)
		list := sc["skills"].([]any)
		if len(list) != len(skills.Catalog()) {
			t.Fatalf("id %s: got %d skills, want %d", id, len(list), len(skills.Catalog()))
		}
	}

	// action=get returns the full SKILL.md content.
	res3 := resultOf(t, got["3"])
	if res3["isError"] == true {
		t.Fatalf("get returned error: %v", res3)
	}
	sc3 := res3["structuredContent"].(map[string]any)
	wantDoc, _ := skills.Get("port-partial-updates")
	if sc3["name"] != wantDoc.Name || sc3["content"] != wantDoc.Content {
		t.Fatalf("get mismatch: name=%v len(content)=%d", sc3["name"], len(sc3["content"].(string)))
	}

	// Invalid calls fail loudly with isError=true.
	for _, tc := range []struct {
		id   string
		want string
	}{
		{"4", "missing `name`"},
		{"5", "unknown skill"},
		{"6", "only used when"},
		{"7", `must be "list" or "get"`},
	} {
		res := resultOf(t, got[tc.id])
		if res["isError"] != true {
			t.Errorf("id %s: expected error, got %v", tc.id, res)
			continue
		}
		content := res["content"].([]any)[0].(map[string]any)["text"].(string)
		if !strings.Contains(content, tc.want) {
			t.Errorf("id %s: error %q does not contain %q", tc.id, content, tc.want)
		}
	}
}
