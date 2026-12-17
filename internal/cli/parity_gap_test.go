package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Upstream 5.3.0 #1350 (`--version --json` lists the schemas of analyze, profile, obligations and
// the evidence, standing and fallbacks reports) and #1975 (`result` writes its errors on stdout
// as the error envelope, code `result_not_kept` when nothing is kept).
func TestGapVersionJSONListsTheReportSchemasAndResultErrorsAreEnvelopes(t *testing.T) {
	out, _, status := pcliExecute(t, "--version", "--json")
	var v struct {
		Schemas map[string]string `json:"schemas"`
	}
	if err := json.Unmarshal([]byte(out), &v); status != 0 || err != nil {
		t.Fatalf("status %d: %v\n%s", status, err, out)
	}
	for _, c := range []string{"analyze", "profile", "obligations", "evidence", "standing", "fallbacks", "confidence", "mutate", "next", "contract"} {
		if v.Schemas[c] != "go-anything/"+c+"@1" {
			t.Errorf("schemas[%s] = %q", c, v.Schemas[c])
		}
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	out, _, status = pcliExecute(t, "result", strings.Repeat("a", 64))
	var env struct {
		Schema string `json:"schema"`
		Error  struct{ Code, Message string }
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || status != 2 {
		t.Fatalf("status %d: %v\n%s", status, err, out)
	}
	if env.Schema != "go-anything/error@1" || env.Error.Code != "result_not_kept" || env.Error.Message == "" {
		t.Errorf("%+v", env)
	}
}

// Upstream 5.3.0 #1358: `new` ends with a `spec approve` command that names the app's folder,
// quoted when it needs to be, so it works from where `new` was run.
func TestGapNewNamesTheFolderInItsSpecApproveCommand(t *testing.T) {
	dir := t.TempDir() + "/my app"
	out, stderr, status := pcliExecute(t, "new", "--name", "hello", dir)
	if status != 0 {
		t.Fatalf("status %d: %s", status, stderr)
	}
	if !strings.Contains(out, "spec approve '"+dir+"'`") || !strings.Contains(out, dir+"/spec/SPEC.md") || !strings.Contains(out, dir+"/spec/cases") {
		t.Errorf("%s", out)
	}
}

// Upstream 5.3.0 #1707, #1740: `map --write` and `obligations --write` refuse a folder with nothing
// to map or list, and exit 2, instead of creating a file that holds only "nothing".
func TestGapWriteRefusesAFolderWithNothingInIt(t *testing.T) {
	for _, args := range [][]string{{"map", "--write"}, {"obligations", "--write"}} {
		dir := t.TempDir()
		_, stderr, status := pcliExecute(t, append(args, dir)...)
		if status != 2 || !strings.Contains(stderr, "nothing") {
			t.Errorf("%v: status %d, %s", args, status, stderr)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%v wrote %v", args, entries)
		}
	}
}
