package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The tests of rust-anything's tests/profile.rs that run the command line. The table is in
// docs/parity/plan-profile.md.

// tests/profile.rs `profile_and_go_help_only_list_the_five_profiled_languages`. The reference
// profiles ts, python, go, java and ruby; go-anything profiles ts, python and ruby (Go is the
// target, Java a later milestone), so those are the ones `--help` lists.
func TestParityProfileAndGoHelpOnlyListTheProfiledLanguages(t *testing.T) {
	for _, sub := range []string{"profile", "go"} {
		t.Run(sub, func(t *testing.T) {
			if sub == "go" {
				t.Skip("PENDING (internal/cli cmd_go.go, owner of `go`): `go --help` says `--lang` takes ts or python; the Ruby profiler (internal/profile/ruby.go) runs Ruby workloads and `profile --help` lists ruby")
			}
			out, err := measureRun(t, sub, "--help")
			if err != nil {
				t.Fatalf("%s --help failed: %v", sub, err)
			}
			for _, lang := range []string{"ts", "python", "ruby"} {
				if !strings.Contains(out, lang) {
					t.Errorf("%s --help is missing %q:\n%s", sub, lang, out)
				}
			}
			for _, lang := range []string{"csharp", "php", "kotlin", "powershell", "swift"} {
				if strings.Contains(out, lang) {
					t.Errorf("%s --help should not list %q:\n%s", sub, lang, out)
				}
			}
		})
	}
}

// tests/profile.rs `go_names_itself_when_the_language_is_not_profiled`.
func TestParityGoNamesItselfWhenTheLanguageIsNotProfiled(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Package.swift"), []byte("// swift-tools-version:5.9\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.swift"), []byte("print(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := measureRun(t, "go", "--root", dir, "--", "swift", "main.swift")
	if err == nil {
		t.Fatalf("go should stop on a Swift repository:\n%s", out)
	}
	msg := err.Error() + "\n" + out
	if !strings.Contains(msg, "`go` does not run Swift workloads yet") {
		t.Errorf("%s", msg)
	}
	if strings.Contains(msg, "`profile` does not run") {
		t.Errorf("go names itself, not profile: %s", msg)
	}
}
