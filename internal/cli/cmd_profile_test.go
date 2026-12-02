package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfileHelpListsOnlyTheProfiledLanguages(t *testing.T) {
	out, err := measureRun(t, "profile", "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"ts", "python", "node", "cProfile"} {
		if !strings.Contains(out, lang) {
			t.Errorf("--help is missing %q:\n%s", lang, out)
		}
	}
	for _, lang := range []string{"csharp", "php", "kotlin", "powershell", "swift"} {
		if strings.Contains(out, lang) {
			t.Errorf("--help should not list %q:\n%s", lang, out)
		}
	}
}

func TestProfileLangPHPStillNamesTheProfilerToUse(t *testing.T) {
	_, err := measureRun(t, "profile", t.TempDir(), "--lang", "php", "--", "php", "x.php")
	if err == nil || !strings.Contains(err.Error(), "`profile` does not run PHP workloads yet; use SPX") {
		t.Fatalf("got %v", err)
	}
}

func TestProfileNeedsAWorkload(t *testing.T) {
	_, err := measureRun(t, "profile", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "after `--`") {
		t.Fatalf("got %v", err)
	}
}

func TestProfilePrintsAReportAndJSONForRealWorkloads(t *testing.T) {
	for _, c := range []struct {
		fixture, bin string
		command      []string
		hot          string
	}{
		{"python", "python3", []string{"python3", "bench.py"}, "crunch"},
		{"ts", "node", []string{"node", "bench.mjs"}, "crunch"},
	} {
		if _, err := exec.LookPath(c.bin); err != nil {
			t.Logf("%s is not installed", c.bin)
			continue
		}
		src := filepath.Join("..", "..", "testdata", "fixtures", "profile", c.fixture)
		dst := t.TempDir()
		err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			if d.IsDir() {
				return os.MkdirAll(filepath.Join(dst, rel), 0o755)
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
		})
		if err != nil {
			t.Fatal(err)
		}
		md, err := measureRun(t, append([]string{"profile", dst, "--"}, c.command...)...)
		if err != nil || !strings.Contains(md, "# Profile: `"+strings.Join(c.command, " ")+"`") || !strings.Contains(md, "## What to port") {
			t.Fatalf("%s: %v\n%s", c.fixture, err, md)
		}
		out, err := measureRun(t, append([]string{"profile", dst, "--json", "--"}, c.command...)...)
		if err != nil {
			t.Fatal(err)
		}
		// The workload's own output goes to stderr, so stdout is the report alone.
		var v struct {
			Schema string `json:"schema"`
			Hot    []struct {
				Name string `json:"name"`
			} `json:"hot"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil || v.Schema != "go-anything/profile@1" || len(v.Hot) == 0 {
			t.Fatalf("%s: %v\n%s", c.fixture, err, out)
		}
	}
}
