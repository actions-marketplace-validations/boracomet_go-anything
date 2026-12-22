package analyze

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

// The unit tests of rust-anything's src/sarif.rs.

func TestSamplesParseFromTheRightAndURIsEscapeUTF8(t *testing.T) {
	if path, line, ok := samplePlace("part:one/file.ts:12"); path != "part:one/file.ts" || line != 12 || !ok {
		t.Error(path, line, ok)
	}
	for _, bad := range []string{"file.ts:no", "file.ts:0", "file.ts:-1", ":3", "file.ts"} {
		if _, _, ok := samplePlace(bad); ok {
			t.Errorf("%q is a place", bad)
		}
	}
	for path, want := range map[string]string{
		"a b/%#?/é.ts":           "a%20b/%25%23%3F/%C3%A9.ts",
		`packages/x/a\b.ts`:      "packages/x/a%5Cb.ts",
		"src/[id]/(app)/@x:y.ts": "src/%5Bid%5D/%28app%29/%40x%3Ay.ts",
		"src/a-b_c.~1.ts":        "src/a-b_c.~1.ts",
	} {
		if got := sarifURI(path); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
}

func TestSARIFNotificationsHoldNothingOfTheRepository(t *testing.T) {
	const sentinel = "SECRET-looking-value-2783"
	for _, w := range []string{"unsupported engines.node value " + sentinel, sentinel, noSourceFiles + " (TS/JS) under /private/" + sentinel} {
		if got := SARIFNotification(w); strings.Contains(got, sentinel) || got == "" {
			t.Errorf("%q", got)
		}
	}
	if got := SARIFNotification(noSourceFiles + " (TS/JS) under /private/repo"); got != noSourceFiles {
		t.Errorf("%q", got)
	}
}

func TestSARIFSaysWhenARiskHasMorePlacesThanItNames(t *testing.T) {
	r := RiskReport{Risk: risks.StringOffsets, Severity: risks.High, Count: 3, Samples: []string{"a.ts:4"}}
	got := sarifResults("src/", r, 0, "web/")
	if len(got) != 1 || got[0].Message.Text != "Migration advisory for unit `src/`: String offsets and slicing (high risk), 3 occurrences with 1 sampled location." ||
		got[0].Locations[0].PhysicalLocation.ArtifactLocation.URI != "web/a.ts" {
		t.Errorf("%+v", got)
	}
	r.Count = 1
	if got := sarifResults("src/", r, 0, ""); !strings.HasSuffix(got[0].Message.Text, "(high risk).") {
		t.Errorf("%+v", got)
	}
}

// A folder of a repository git cannot read is told, one outside a repository is not.
func TestTheRepositoryPrefixWarnsOnlyInsideARepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	if prefix, warning := RepositoryPrefix(root); prefix != "" || warning != "" {
		t.Errorf("no repository: %q %q", prefix, warning)
	}
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if prefix, warning := RepositoryPrefix(root); prefix != "" || !strings.Contains(warning, "locations are relative to the analyzed folder") {
		t.Errorf("a broken repository: %q %q", prefix, warning)
	}
	if out, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	web := filepath.Join(root, "apps", "port me")
	if err := os.MkdirAll(web, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", "/nowhere")
	if prefix, warning := RepositoryPrefix(web); prefix != "apps/port me/" || warning != "" {
		t.Errorf("%q %q", prefix, warning)
	}
	if prefix, warning := RepositoryPrefix(root); prefix != "" || warning != "" {
		t.Errorf("the repository's root: %q %q", prefix, warning)
	}
}
