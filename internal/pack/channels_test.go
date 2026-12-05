package pack

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSums is a SHA256SUMS of a release as release.yml writes it: one line per archive.
func fakeSums(t *testing.T, version string, extra ...string) string {
	t.Helper()
	var b strings.Builder
	for i, key := range []string{"darwin-arm64", "darwin-x64", "linux-arm64", "linux-x64"} {
		b.WriteString(strings.Repeat(string(rune('a'+i)), 64) + "  go-anything-v" + version + "-" + key + ".tar.gz\n")
	}
	b.WriteString(strings.Repeat("e", 64) + "  go-anything-v" + version + "-win32-x64.zip\n")
	for _, line := range extra {
		b.WriteString(line + "\n")
	}
	path := filepath.Join(t.TempDir(), "SHA256SUMS")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHomebrewFormula(t *testing.T) {
	need(t, "sh", "awk")
	sums := fakeSums(t, "1.2.3")
	formula := run(t, "", nil, "sh", "../../scripts/homebrew-formula.sh", "v1.2.3", sums)
	for _, want := range []string{
		"class GoAnything < Formula",
		`version "1.2.3"`,
		`license "MIT"`,
		`url "https://github.com/boracomet/go-anything/releases/download/v1.2.3/go-anything-v1.2.3-darwin-arm64.tar.gz"`,
		`sha256 "` + strings.Repeat("a", 64) + `"`,
		`sha256 "` + strings.Repeat("d", 64) + `"`,
		`bin.install "go-anything"`,
		`shell_output("#{bin}/go-anything --version")`,
	} {
		if !strings.Contains(formula, want) {
			t.Errorf("the formula lacks %s:\n%s", want, formula)
		}
	}
	if strings.Contains(formula, "win32") {
		t.Error("the formula names the Windows archive")
	}
	if _, err := lookPath("ruby"); err == nil {
		path := filepath.Join(t.TempDir(), "go-anything.rb")
		if err := os.WriteFile(path, []byte(formula), 0o644); err != nil {
			t.Fatal(err)
		}
		run(t, "", nil, "ruby", "-c", path)
	}
	// A release whose SHA256SUMS lacks an archive gives no formula.
	if out, err := runErr("", "sh", "../../scripts/homebrew-formula.sh", "2.0.0", sums); err == nil || !strings.Contains(out, "no sha256 for go-anything-v2.0.0-darwin-arm64.tar.gz") {
		t.Errorf("a missing checksum: %v\n%s", err, out)
	}
}

func lookPath(name string) (string, error) { return exec.LookPath(name) }

// runErr runs a command and returns its combined output and error, without failing the test.
func runErr(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func TestScoopManifest(t *testing.T) {
	need(t, "sh", "awk")
	sums := fakeSums(t, "1.2.3")
	out := run(t, "", nil, "sh", "../../scripts/scoop-manifest.sh", "1.2.3", sums)
	var m struct {
		Version, License, Bin, Checkver string
		Architecture                    map[string]struct{ URL, Hash, ExtractDir string } `json:"architecture"`
		Autoupdate                      struct {
			Architecture map[string]struct {
				URL  string
				Hash struct{ URL string }
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	x := m.Architecture["64bit"]
	if m.Version != "1.2.3" || m.License != "MIT" || m.Bin != "go-anything.exe" || m.Checkver != "github" ||
		x.URL != "https://github.com/boracomet/go-anything/releases/download/v1.2.3/go-anything-v1.2.3-win32-x64.zip" ||
		x.Hash != strings.Repeat("e", 64) {
		t.Errorf("manifest:\n%s", out)
	}
	if !strings.Contains(out, `"extract_dir": "go-anything-v1.2.3-win32-x64"`) {
		t.Errorf("extract_dir:\n%s", out)
	}
	if a := m.Autoupdate.Architecture["64bit"]; !strings.Contains(a.URL, "v$version/go-anything-v$version-win32-x64.zip") || a.Hash.URL != "$baseurl/SHA256SUMS" {
		t.Errorf("autoupdate:\n%s", out)
	}
	if out, err := runErr("", "sh", "../../scripts/scoop-manifest.sh", "2.0.0", sums); err == nil || !strings.Contains(out, "no sha256 for go-anything-v2.0.0-win32-x64.zip") {
		t.Errorf("a missing checksum: %v\n%s", err, out)
	}
}
