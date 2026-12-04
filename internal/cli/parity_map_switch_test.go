package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/enabletest"
)

// Port of rust-anything's tests/json_output.rs map_says_which_units_are_on_and_which_port_version_it_saw:
// `map --json` names each port's language, whether it is switched on and the version of the port
// it saw (16 hex digits, new when port/ changes); `enable --json` and `disable --json` carry their
// schema and time, and map follows them.
func TestParityMapSaysWhichUnitsAreOnAndWhichPortVersionItSaw(t *testing.T) {
	defer enabletest.Cleanup()
	u := enabletest.New(t, core.LangTS)
	mapOf := func() map[string]any {
		t.Helper()
		out, err := switchRun("map", u.Repo, "--json")
		if err != nil {
			t.Fatalf("map: %v\n%s", err, out)
		}
		var v map[string]any
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return v
	}
	firstPort := func(v map[string]any) map[string]any {
		t.Helper()
		ports, _ := v["ports"].([]any)
		if len(ports) == 0 {
			t.Fatalf("no ports: %v", v)
		}
		return ports[0].(map[string]any)
	}
	before := mapOf()
	if before["schema"] != "go-anything/map@1" {
		t.Errorf("schema %v", before["schema"])
	}
	p := firstPort(before)
	if p["language"] != "ts" || p["language_name"] != "TypeScript/JavaScript" || p["enabled"] != false {
		t.Errorf("port %v", p)
	}
	version, _ := p["port"].(string)
	if len(version) != 16 {
		t.Errorf("port version %q is not 16 hex digits", version)
	}
	if _, ok := p["last_gate"]; ok {
		t.Errorf("a port no gate ran on has a last_gate: %v", p)
	}

	out, err := switchRun("enable", u.Module, "--force", "--json")
	if err != nil {
		t.Fatalf("enable: %v\n%s", err, out)
	}
	var on map[string]any
	if err := json.Unmarshal([]byte(out), &on); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if on["schema"] != "go-anything/enable@1" || on["at"] == "" || on["at"] == nil {
		t.Errorf("enable --json: %v", on)
	}
	if firstPort(mapOf())["enabled"] != true {
		t.Error("map does not say the port is on after enable")
	}

	portFile := filepath.Join(u.Module, core.PortFile)
	text, err := os.ReadFile(portFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(portFile, append(text, "\n// changed\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	if firstPort(mapOf())["port"] == version {
		t.Error("editing port.go is not a new port version")
	}

	out, err = switchRun("disable", u.Module, "--json")
	if err != nil {
		t.Fatalf("disable: %v\n%s", err, out)
	}
	var off map[string]any
	if err := json.Unmarshal([]byte(out), &off); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if off["schema"] != "go-anything/disable@1" {
		t.Errorf("disable --json: %v", off)
	}
	if firstPort(mapOf())["enabled"] != false {
		t.Error("map says the port is on after disable")
	}
}
