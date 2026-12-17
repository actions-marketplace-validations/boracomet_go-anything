package mcp

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/boracomet/go-anything/internal/deps"
)

func TestDepsToolThroughMCPServer(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"dependencies":{"axios":"^1.7.0","unknown-pkg":"^0.1.0"},"devDependencies":{"vitest":"^2.0.0"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	got := session(t, Config{},
		callLine(1, "deps", `{"target":"axios"}`),
		callLine(2, "deps", `{"target":"requests","ecosystem":"pypi"}`),
		callLine(3, "deps", `{"target":`+strconv.Quote(dir)+`}`),
		callLine(4, "deps", `{"list":true,"ecosystem":"pypi"}`),
	)

	// 1. Lookup axios
	axios := structured(t, got["1"])
	if axios["schema"] != deps.Schema || axios["mode"] != "lookup" || axios["found"] != true {
		t.Fatalf("unexpected axios result: %v", got["1"])
	}
	if resultOf(t, got["1"])["isError"] == true {
		t.Fatalf("unexpected error on axios lookup: %v", got["1"])
	}

	// 2. Lookup requests --ecosystem pypi
	req := structured(t, got["2"])
	if req["mode"] != "lookup" || req["ecosystem"] != "pypi" || req["found"] != true {
		t.Fatalf("unexpected requests result: %v", got["2"])
	}

	// 3. Scan repository
	scan := structured(t, got["3"])
	if scan["mode"] != "scan" {
		t.Fatalf("unexpected scan result: %v", got["3"])
	}
	counts, _ := scan["counts"].(map[string]any)
	if counts["known"] != float64(2) || counts["unknown"] != float64(1) || counts["dev"] != float64(1) {
		t.Fatalf("unexpected scan counts: %v", counts)
	}

	// 4. List pypi catalog
	listed := structured(t, got["4"])
	if listed["mode"] != "list" || listed["ecosystem"] != "pypi" {
		t.Fatalf("unexpected list result: %v", got["4"])
	}
}
