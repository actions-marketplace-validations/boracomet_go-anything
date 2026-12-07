package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/delivery"
)

// resultRepo is a repository of 30 units of two exports each.
func resultRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for i := 0; i < 30; i++ {
		dir := filepath.Join(root, "src", fmt.Sprintf("m%d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		src := fmt.Sprintf("export function f%d(s: string): string {\n  return s + \"%d\";\n}\nexport function g%d(n: number): number {\n  return n * %d;\n}\n", i, i, i, i)
		if err := os.WriteFile(filepath.Join(dir, "index.ts"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"name":"synth","version":"1.0.0","type":"module"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("LocalAppData", filepath.Join(home, "cache"))
	t.Setenv(delivery.EnvBudget, "5000")
	return root
}

func jsonOut(t *testing.T, args ...string) map[string]any {
	t.Helper()
	out, err := switchRun(args...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return v
}

func TestDetailOnTheCommandLineAndResultReadsWhatItKept(t *testing.T) {
	root := resultRepo(t)
	// The command line's default is everything at once, whatever the budget.
	whole := jsonOut(t, "obligations", root, "--json")
	if whole["schema"] != "go-anything/obligations@1" || whole["delivery"] != nil {
		t.Fatalf("the default is not complete: %v", whole["schema"])
	}
	if n := len(whole["obligations"].([]any)); n < 60 {
		t.Fatalf("%d obligations", n)
	}
	if got := jsonOut(t, "obligations", root, "--json", "--detail", "complete"); got["schema"] != whole["schema"] {
		t.Errorf("--detail complete: %v", got["schema"])
	}
	// auto and summary give the summary view when the result is over the budget.
	for _, detail := range []string{"auto", "summary"} {
		got := jsonOut(t, "obligations", root, "--json", "--detail", detail)
		if got["schema"] != "go-anything/obligations-summary@1" {
			t.Fatalf("%s: %v", detail, got["schema"])
		}
	}
	summary := jsonOut(t, "obligations", root, "--json", "--detail", "auto")
	d := summary["delivery"].(map[string]any)
	id := d["result_id"].(string)
	if want := "go-anything result " + id + " --pointer /obligations"; d["cli"] != want {
		t.Errorf("cli %v, want %q", d["cli"], want)
	}
	// result reads what was kept: the exports, filtered and limited.
	page := jsonOut(t, "result", id, "--pointer", "/obligations", "--match", "family=export", "--limit", "2", "--offset", "1")
	items := page["items"].([]any)
	if len(items) != 2 || page["offset"] != float64(1) || page["next_offset"] != float64(3) {
		t.Fatalf("%v", page)
	}
	if items[0].(map[string]any)["at"] == nil {
		t.Errorf("%v", items[0])
	}
	// A summary of what fits is the result itself.
	t.Setenv(delivery.EnvBudget, "0")
	if got := jsonOut(t, "obligations", root, "--json", "--detail", "auto"); got["schema"] != "go-anything/obligations@1" {
		t.Errorf("budget 0: %v", got["schema"])
	}
	// analyze and obligations --check take --detail too.
	t.Setenv(delivery.EnvBudget, "3000")
	if got := jsonOut(t, "analyze", root, "--json", "--detail", "auto"); got["schema"] != "go-anything/analyze-summary@1" {
		t.Errorf("analyze: %v", got["schema"])
	}
	out, err := switchRun("obligations", root, "--check", "--json", "--detail", "auto")
	if err == nil || !strings.Contains(out, "go-anything/standing-summary@1") {
		t.Errorf("--check: %v\n%.300s", err, out)
	}
}

func TestDetailAndResultRefuseWhatCannotWork(t *testing.T) {
	root := resultRepo(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"analyze", root, "--detail", "auto"}, "--detail applies to the JSON output"},
		{[]string{"obligations", root, "--detail", "summary"}, "--detail applies to the JSON output"},
		{[]string{"analyze", root, "--json", "--detail", "much"}, "possible values: auto, summary, complete"},
		{[]string{"result", "zz"}, "`id` must be the 64 hexadecimal digits"},
		{[]string{"result", strings.Repeat("c", 64)}, "no kept result"},
		{[]string{"result", strings.Repeat("c", 64), "--limit", "0"}, "--limit"},
		{[]string{"result", strings.Repeat("c", 64), "--match", "family"}, "`match` must be `field=value`"},
		{[]string{"result"}, "accepts 1 arg"},
	} {
		out, err := switchRun(c.args...)
		if err == nil || !strings.Contains(err.Error()+out, c.want) {
			t.Errorf("%v: %v\n%s", c.args, err, out)
		}
	}
}
