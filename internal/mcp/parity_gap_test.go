package mcp

import (
	"encoding/json"
	"testing"
)

// Upstream 6.0.0 #1247: protocol revision 2026-07-28. `server/discover` lists the versions; a
// request with the version in `_meta` is served without `initialize` and its result has
// `resultType`, the server's name in `_meta`, and `ttlMs` and `cacheScope` on lists; an unknown
// version is -32022 with the supported ones; a missing `_meta` field is -32602.
func TestGapStatelessProtocolRevision(t *testing.T) {
	s := New(Config{Version: "9.9.9"})
	ask := func(method, meta string) map[string]any {
		t.Helper()
		params := `{}`
		if meta != "" {
			params = `{"_meta":` + meta + `}`
		}
		resp := s.Handle(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + params + `}`))
		data, _ := json.Marshal(resp)
		var out map[string]any
		_ = json.Unmarshal(data, &out)
		return out
	}
	good := `{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	d := ask("server/discover", good)["result"].(map[string]any)
	if v := d["supportedVersions"].([]any); v[0] != "2026-07-28" || len(v) != 4 || d["resultType"] != "complete" {
		t.Errorf("%v", d)
	}
	list := ask("tools/list", good)["result"].(map[string]any)
	if list["resultType"] != "complete" || list["ttlMs"] == nil || list["cacheScope"] == nil || len(list["tools"].([]any)) == 0 {
		t.Errorf("tools/list keys: %v", list["resultType"])
	}
	info := list["_meta"].(map[string]any)["io.modelcontextprotocol/serverInfo"].(map[string]any)
	if info["name"] != "go-anything" || info["version"] != "9.9.9" {
		t.Errorf("%v", info)
	}
	old := `{"io.modelcontextprotocol/protocolVersion":"1999-01-01","io.modelcontextprotocol/clientCapabilities":{}}`
	e := ask("tools/list", old)["error"].(map[string]any)
	if e["code"].(float64) != -32022 || e["data"].(map[string]any)["supported"].([]any)[0] != "2026-07-28" {
		t.Errorf("%v", e)
	}
	if code := ask("server/discover", "")["error"].(map[string]any)["code"].(float64); code != -32602 {
		t.Errorf("missing _meta: %v", code)
	}
	if code := ask("tools/list", `{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}`)["error"].(map[string]any)["code"].(float64); code != -32602 {
		t.Errorf("missing capabilities: %v", code)
	}
	// A session client is served as before.
	plain := ask("tools/list", "")["result"].(map[string]any)
	if plain["resultType"] != nil || plain["ttlMs"] != nil {
		t.Errorf("an initialize-era list gained stateless fields: %v", plain["resultType"])
	}
}

// Upstream 5.3.0 #1470, #1561: a missing folder is `not_found`, a module never bridged is
// `not_bridged`, a recording that no longer matches is `cases_mismatch` with `diff` as the next step.
func TestGapFailureCodesNameTheKindOfFailure(t *testing.T) {
	for text, want := range map[string]string{
		"no folder /x/y": "not_found",
		"reading /x/go-anything.json (run `go-anything bridge` first): open /x/go-anything.json: no such file or directory": "not_bridged",
		"not every recorded cases match; switch it on once they all do":                                                     "",
		"3 of 5 recorded cases match; switch it on once they all do":                                                        "cases_mismatch",
		"something else broke": "failed",
	} {
		if got := failure(text, map[string]any{"module": "m"})["code"]; want != "" && got != want {
			t.Errorf("%q: %v, want %s", text, got, want)
		}
	}
	if next := failure("3 of 5 recorded cases match; switch it on once they all do", map[string]any{"module": "m"})["next"]; next != "go-anything diff m" {
		t.Errorf("next %v", next)
	}
}
