package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/spec"
)

func TestEvidenceMCPToolsEndToEnd(t *testing.T) {
	// 1. explain (list and single topic) — read-only, offline.
	got := session(t, Config{},
		req(1, "initialize", `{"protocolVersion":"2025-03-26"}`),
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		req(2, "tools/call", `{"name":"explain","arguments":{}}`),
		req(3, "tools/call", `{"name":"explain","arguments":{"topic":"typed-nil"}}`),
	)
	listRes := structured(t, got["2"])
	if topics, ok := listRes["topics"].([]any); !ok || len(topics) < 10 {
		t.Fatalf("explain list missing topics: %v", listRes)
	}
	topicRes := structured(t, got["3"])
	topicObj, ok := topicRes["topic"].(map[string]any)
	if !ok || topicObj["id"] != "typed-nil" {
		t.Fatalf("explain topic mismatch: %v", topicRes)
	}

	// 2. bench with compare — offline comparison of two saved bench --json files.
	dir := t.TempDir()
	before := filepath.Join(dir, "before.json")
	after := filepath.Join(dir, "after.json")
	if err := os.WriteFile(before, []byte(`[{"fn":"f","cases":3,"original_ns":100,"go_ns":20,"speedup":5}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(after, []byte(`[{"fn":"f","cases":3,"original_ns":100,"go_ns":10,"speedup":10}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	compareArgs, _ := json.Marshal(map[string]any{"name": "bench", "arguments": map[string]any{"compare": []string{before, after}}})

	// 3. confidence, next, app_report on a real fixture repo.
	repo := copyEvidenceFixture(t)
	mod := filepath.Join(repo, "go", "textkit-go")
	confArgs, _ := json.Marshal(map[string]any{"name": "confidence", "arguments": map[string]any{"module": mod}})
	nextArgs, _ := json.Marshal(map[string]any{"name": "next", "arguments": map[string]any{"target": repo}})
	repArgs, _ := json.Marshal(map[string]any{"name": "app_report", "arguments": map[string]any{"repo": repo}})

	got2 := session(t, Config{},
		req(1, "initialize", `{"protocolVersion":"2025-03-26"}`),
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		req(2, "tools/call", string(compareArgs)),
		req(3, "tools/call", string(confArgs)),
		req(4, "tools/call", string(nextArgs)),
		req(5, "tools/call", string(repArgs)),
	)

	benchRes := structured(t, got2["2"])
	if rows, ok := benchRes["rows"].([]any); !ok || len(rows) != 1 {
		t.Fatalf("bench compare rows: %v", benchRes)
	}
	confRes := structured(t, got2["3"])
	if confRes["schema"] != "go-anything/confidence@1" {
		t.Fatalf("confidence schema: %v", confRes)
	}
	nextRes := structured(t, got2["4"])
	if nextRes["code"] != "diff" {
		t.Fatalf("next code: %v", nextRes)
	}
	appRepRes := structured(t, got2["5"])
	if appRepRes["schema"] != "go-anything/app-report@1" {
		t.Fatalf("app_report schema: %v", appRepRes)
	}

	// 4. gate with junit parameter and mutate tool schema presence.
	s := &Server{}
	gateTool, ok := s.tool("gate")
	if !ok {
		t.Fatal("gate tool missing")
	}
	if _, hasJUnit := gateTool.Param("junit"); !hasJUnit {
		t.Fatal("gate tool missing junit param")
	}
	if _, ok := s.tool("mutate"); !ok {
		t.Fatal("mutate tool missing")
	}
	// Verify mutate command-line encoding.
	argv, err := commandLine(mustTool(t, s, "mutate"), map[string]any{"module": mod, "limit": json.Number("5"), "seed": json.Number("9")})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(argv, " ")
	if !strings.Contains(joined, "--limit=5") || !strings.Contains(joined, "--seed=9") || !strings.Contains(joined, "--json") {
		t.Fatalf("unexpected mutate argv: %v", argv)
	}
}

func mustTool(t *testing.T, s *Server, name string) spec.Tool {
	t.Helper()
	tool, ok := s.tool(name)
	if !ok {
		t.Fatalf("missing tool %q", name)
	}
	return tool
}

func copyEvidenceFixture(t *testing.T) string {
	t.Helper()
	src := "../../testdata/fixtures/gate/repo"
	dst := t.TempDir()
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}
