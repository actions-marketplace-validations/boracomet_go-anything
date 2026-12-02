package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(t *testing.T, args ...string) (stdout string, err error) {
	t.Helper()
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err = root.Execute()
	return out.String(), err
}

func fixture(name string) string {
	return filepath.Join("..", "..", "testdata", "fixtures", "analyze", name)
}

// The reference's `analyze_cli_names_a_missing_folder_once_and_fails`.
func TestAnalyzeNamesAMissingFolderOnceAndFails(t *testing.T) {
	path := "/no/such/go-anything-analyze-folder"
	for _, args := range [][]string{{"analyze", "--lang", "python", path}, {"analyze", path}} {
		_, err := runCLI(t, args...)
		if err == nil || err.Error() != "no folder "+path {
			t.Errorf("%v: got %v", args, err)
		}
	}
}

func TestAnalyzeRejectsAnUnknownLanguage(t *testing.T) {
	_, err := runCLI(t, "analyze", "--lang", "cobol", fixture("mini"))
	if err == nil || !strings.Contains(err.Error(), "invalid value \"cobol\" for '--lang <LANG>'") {
		t.Errorf("got %v", err)
	}
}

func TestAnalyzePrintsMarkdownAndJSONAndWritesOut(t *testing.T) {
	for _, c := range []struct{ name, lang string }{{"mini", ""}, {"python", ""}, {"python", "python"}} {
		out, err := runCLI(t, "analyze", fixture(c.name))
		if c.lang != "" {
			out, err = runCLI(t, "analyze", "--lang", c.lang, fixture(c.name))
		}
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !strings.HasPrefix(out, "# Go migration plan: "+c.name+" (") || !strings.Contains(out, "## Start here") {
			t.Errorf("%s: not a plan:\n%.300s", c.name, out)
		}
	}
	js, err := runCLI(t, "analyze", "--json", fixture("python"))
	if err != nil || !strings.Contains(js, `"schema": "go-anything/analyze@1"`) || !strings.Contains(js, `"language": "python"`) {
		t.Errorf("json: %v\n%.300s", err, js)
	}
	file := filepath.Join(t.TempDir(), "plan.md")
	out, err := runCLI(t, "analyze", "--out", file, fixture("mini"))
	if err != nil || out != "" {
		t.Fatalf("--out: %v, stdout %q", err, out)
	}
	if data, err := os.ReadFile(file); err != nil || !strings.HasPrefix(string(data), "# Go migration plan: mini") {
		t.Errorf("--out wrote %v: %.100s", err, data)
	}
}

func TestAnalyzeWholeAppPrintsThePlanAndItsJSONParses(t *testing.T) {
	for _, app := range []string{"app-py", "app-ts"} {
		out, err := runCLI(t, "analyze", "--whole-app", fixture(app))
		if err != nil {
			t.Fatalf("%s: %v", app, err)
		}
		for _, want := range []string{"## Whole app", "Shape: **cli**.", "### Every dependency", "### Pieces, in port order", "### Decisions for the user", "**D1** (shape)"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: %q missing", app, want)
			}
		}
		js, err := runCLI(t, "analyze", "--whole-app", "--json", fixture(app))
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			WholeApp struct {
				Shape        string                                  `json:"shape"`
				EntryPoints  []struct{ Kind, Path, Evidence string } `json:"entry_points"`
				Dependencies []struct {
					Name   string  `json:"name"`
					Go     *string `json:"go"`
					Fit    string  `json:"fit"`
					UsedBy int     `json:"used_by"`
				} `json:"dependencies"`
				Pieces    []struct{ Wave int }                                   `json:"pieces"`
				Decisions []struct{ ID, Topic, Question, Recommendation string } `json:"decisions"`
			} `json:"whole_app"`
		}
		if err := json.Unmarshal([]byte(js), &doc); err != nil {
			t.Fatalf("%s: %v", app, err)
		}
		w := doc.WholeApp
		if w.Shape != "cli" || len(w.EntryPoints) == 0 || len(w.Dependencies) == 0 || len(w.Pieces) == 0 || len(w.Decisions) == 0 || w.Decisions[0].ID != "D1" {
			t.Errorf("%s: %+v", app, w)
		}
	}
	// Without the flag the plan has no whole-app section.
	out, err := runCLI(t, "analyze", fixture("app-py"))
	if err != nil || strings.Contains(out, "## Whole app") {
		t.Errorf("whole app without --whole-app: %v", err)
	}
}
