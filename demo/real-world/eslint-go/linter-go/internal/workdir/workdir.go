// Package workdir finds the ESLint work folder the comparison tests read their dumps and
// corpora from (made by scripts/setup.sh and the dump scripts; never in git):
// $GO_ANYTHING_ESLINT_WORK when set, else the first `.ref/eslint-work` found walking up from the
// working directory (the repository's root holds `.ref`; a worktree's parents lead to it too).
package workdir

import (
	"os"
	"path/filepath"
	"testing"
)

// EnvVar names the folder explicitly.
const EnvVar = "GO_ANYTHING_ESLINT_WORK"

// Dir is the work folder, or "" when there is none.
func Dir() string {
	if d := os.Getenv(EnvVar); d != "" {
		return d
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		candidate := filepath.Join(dir, ".ref", "eslint-work")
		if st, err := os.Stat(candidate); err == nil && st.IsDir() {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// Path joins parts below the work folder; with no folder it is a path that does not exist, so
// readers fail and the test skips.
func Path(parts ...string) string {
	d := Dir()
	if d == "" {
		return filepath.Join(append([]string{"/nonexistent-eslint-work"}, parts...)...)
	}
	return filepath.Join(append([]string{d}, parts...)...)
}

// Require skips t when the work folder or the path below it is missing, saying how to make it.
func Require(t testing.TB, parts ...string) string {
	t.Helper()
	p := Path(parts...)
	if _, err := os.Stat(p); err != nil {
		t.Skipf("no %s: set %s or create .ref/eslint-work (demo/real-world/eslint-go/scripts/setup.sh and the dump scripts)", filepath.Join(parts...), EnvVar)
	}
	return p
}
