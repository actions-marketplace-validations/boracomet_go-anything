package mcp

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// The `new` and `spec_check` tools, run through the server as an agent runs them.
func TestNewAndSpecCheckThroughTheTools(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a real app")
	}
	dir := filepath.Join(t.TempDir(), "greet")
	// One session each: a server runs the calls of one session side by side.
	got := session(t, Config{}, callLine(1, "new", `{"dir":`+strconv.Quote(dir)+`,"name":"greet"}`))
	for k, v := range session(t, Config{}, callLine(2, "spec_check", `{"dir":`+strconv.Quote(dir)+`}`)) {
		got[k] = v
	}
	made := structured(t, got["1"])
	if made["name"] != "greet" {
		t.Fatalf("%v", got["1"])
	}
	if _, err := os.Stat(filepath.Join(dir, "spec", "SPEC.md")); err != nil {
		t.Fatal(err)
	}
	check := structured(t, got["2"])
	if check["done"] != false || check["schema"] != "go-anything/spec-check@1" || resultOf(t, got["2"])["isError"] != true {
		t.Fatalf("%v", got["2"])
	}
}
