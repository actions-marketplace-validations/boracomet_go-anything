package mcp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSecurityMCPToolListDemoAndRun(t *testing.T) {
	dir := t.TempDir()
	planPath := filepath.Join(dir, "cors.toml")
	planText := `version = 1
[cors]
enabled = true
path = "/api"
`
	if err := os.WriteFile(planPath, []byte(planText), 0o600); err != nil {
		t.Fatal(err)
	}

	origSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer origSrv.Close()

	fixedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer fixedSrv.Close()

	brokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer brokenSrv.Close()

	got := session(t, Config{},
		callLine(1, "security", `{"action":"list"}`),
		callLine(2, "security", `{"action":"demo","check":"cors"}`),
		callLine(3, "security", fmt.Sprintf(`{"action":"run","plan":%q,"original":%q,"port":%q}`, planPath, origSrv.URL, fixedSrv.URL)),
		callLine(4, "security", fmt.Sprintf(`{"action":"run","plan":%q,"original":%q,"port":%q}`, planPath, origSrv.URL, brokenSrv.URL)),
		callLine(5, "security", fmt.Sprintf(`{"action":"run","plan":%q,"original":"http://example.com","port":%q}`, planPath, fixedSrv.URL)),
	)

	// 1. list
	if r := resultOf(t, got["1"]); r["isError"] == true {
		t.Fatalf("security list failed: %v", r)
	}
	listData := structured(t, got["1"])
	checks, _ := listData["checks"].([]any)
	if len(checks) != 11 {
		t.Fatalf("expected 11 checks from MCP security list, got %d", len(checks))
	}

	// 2. demo
	if r := resultOf(t, got["2"]); r["isError"] == true {
		t.Fatalf("security demo failed: %v", r)
	}
	demoData := structured(t, got["2"])
	if demoData["passed"] != true {
		t.Fatalf("expected demo passed=true, got %v", demoData)
	}

	// 3. run (fixed port -> passes)
	if r := resultOf(t, got["3"]); r["isError"] == true {
		t.Fatalf("security run fixed failed: %v", r)
	}
	passData := structured(t, got["3"])
	if passData["passed"] != true {
		t.Fatalf("expected run passed=true, got %v", passData)
	}

	// 4. run (broken port -> regression refused, isError=true, verdict="fail")
	r4 := resultOf(t, got["4"])
	if r4["isError"] != true {
		t.Fatalf("expected broken port regression to return isError=true, got %v", r4)
	}
	failData := structured(t, got["4"])
	if failData["verdict"] != "fail" {
		t.Fatalf("expected verdict=fail, got %v", failData)
	}

	// 5. run (non-loopback refused)
	r5 := resultOf(t, got["5"])
	if r5["isError"] != true {
		t.Fatalf("expected non-loopback target to return isError=true, got %v", r5)
	}
}
