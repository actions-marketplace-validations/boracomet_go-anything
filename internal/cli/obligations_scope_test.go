package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/obligations/standing"
)

// rust-anything's tests/obligations_scope.rs. One thing is not the same: there a plain ledger
// leaves out what a plain `analyze` does (a private package), and here both cover everything, so
// a ledger or a decision written before stays right.

const (
	scopeGreet  = "export:cli/main.js#greet"
	scopeSample = "export:research/sample.mjs#sample"
	scopeWords  = "export:research/sample.mjs#words"
)

// scopeRepo is a published CLI and a private package of data scripts, each reading the
// environment.
func scopeRepo(t *testing.T, more map[string]string) string {
	t.Helper()
	files := map[string]string{
		"package.json": `{ "name": "tool", "version": "1.0.0", "bin": { "tool": "cli/main.js" }, "files": ["cli"] }`,
		"cli/main.js": "#!/usr/bin/env node\nfunction greet(name) { return `hello ${name}`; }\n" +
			"console.log(greet(process.argv[2] || \"world\"));\nmodule.exports = { greet };\n",
		"research/package.json": `{ "name": "tool-research", "private": true, "type": "module" }`,
		"research/sample.mjs": "export function sample(list, n) { return list.slice(0, n); }\n" +
			"export function words(text) { return text.split(/\\s+/); }\n",
	}
	for path, text := range more {
		files[path] = text
	}
	return appRepo(t, files)
}

func scopedIDs(t *testing.T, repo string, args ...string) []string {
	t.Helper()
	out, stderr, status := appRun(t, repo, append([]string{"obligations", "--json"}, args...)...)
	if status != 0 {
		t.Fatalf("%q: %s", args, stderr)
	}
	var ledger obligations.Ledger
	if err := json.Unmarshal([]byte(out), &ledger); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, o := range ledger.Obligations {
		ids = append(ids, o.ID)
	}
	return ids
}

func wantIDs(t *testing.T, repo string, want []string, args ...string) {
	t.Helper()
	if got := scopedIDs(t, repo, args...); !slices.Equal(got, want) {
		t.Errorf("%q lists %q, want %q", args, got, want)
	}
}

func scopeSource(t *testing.T, repo, text string) {
	t.Helper()
	os.MkdirAll(filepath.Join(repo, "go"), 0o755)
	if err := os.WriteFile(filepath.Join(repo, obligations.SourceFile), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAPlainLedgerCoversEverythingAndDoesNotMentionAScope(t *testing.T) {
	repo := scopeRepo(t, nil)
	wantIDs(t, repo, []string{scopeGreet, scopeSample, scopeWords})
	out, _, _ := appRun(t, repo, "obligations", "--json")
	if strings.Contains(out, `"scope"`) {
		t.Errorf("a ledger of everything changed:\n%s", out)
	}
	if out, _, _ := appRun(t, repo, "obligations"); strings.Contains(out, "Left out") {
		t.Errorf("nothing was left out:\n%s", out)
	}
}

func TestPackageIncludeAndExcludeScopeTheLedgerAsTheyScopeThePlan(t *testing.T) {
	repo := scopeRepo(t, nil)
	wantIDs(t, repo, []string{scopeSample, scopeWords}, "--package", "tool-research")
	wantIDs(t, repo, []string{scopeSample, scopeWords}, "--package", "research")
	wantIDs(t, repo, []string{scopeGreet, scopeSample, scopeWords}, "--include", "**")
	wantIDs(t, repo, []string{scopeGreet}, "--include", "**", "--exclude", "research/")
	wantIDs(t, repo, []string{scopeGreet}, "--exclude", "research/sample.mjs")

	if _, stderr, status := appRun(t, repo, "obligations", "--package", "nope"); status != 2 || !strings.Contains(stderr, "--package nope names no package") {
		t.Errorf("an unknown package: %d, %s", status, stderr)
	}
	out, _, _ := appRun(t, repo, "obligations", "--package", "tool-research")
	if want := "Left out: 1 file in a package that was not asked for (for example `cli/main.js`)."; !strings.Contains(out, want) {
		t.Errorf("no %q in\n%s", want, out)
	}
	if out, _, _ := appRun(t, repo, "obligations", "--package", "tool-research", "--json"); !strings.Contains(out, `"reason": "other-package"`) {
		t.Errorf("the JSON does not say what was left out:\n%s", out)
	}
}

// What discovery skips by name (a `*.config.js`, another language) is outside the scope too, and
// a file the scope leaves out is read when one it holds imports it.
func TestAScopeCoversTheFilesDiscoverySkipsAndFollowsImports(t *testing.T) {
	repo := scopeRepo(t, map[string]string{
		"vite.config.js":          "module.exports = { base: process.env.ROOT_BASE };\n",
		"tools/old.py":            "def old():\n    return 1\n",
		"research/vite.config.js": "export default { base: process.env.RESEARCH_BASE };\n",
		"research/uses.mjs":       "import { shared } from '../shared/shared.js';\nexport function uses() { return shared(); }\n",
		"shared/shared.js":        "export function shared() { return process.env.SHARED; }\n",
	})
	want := []string{scopeSample, "export:research/uses.mjs#uses", scopeWords, "env:RESEARCH_BASE", "env:SHARED", "export:shared/shared.js#shared"}
	got := scopedIDs(t, repo, "--package", "tool-research")
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	out, _, _ := appRun(t, repo, "obligations", "--package", "tool-research")
	if strings.Contains(out, "old.py") {
		t.Errorf("a file of another package keeps the families open:\n%s", out)
	}
	if out, _, _ := appRun(t, repo, "obligations"); !strings.Contains(out, "old.py") {
		t.Errorf("without a scope it does:\n%s", out)
	}
}

func TestTheSourceFileScopesTheCheckAndTheRecordSummary(t *testing.T) {
	repo := scopeRepo(t, nil)
	scopeSource(t, repo, "include = [\"**\"]\nexclude = [\"cli/\"]\n")
	wantIDs(t, repo, []string{scopeSample, scopeWords})
	wantIDs(t, repo, []string{scopeGreet}, "--package", "tool") // an option replaces the file's scope
	found, err := standing.Check(repo)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, u := range found.Blocking.Uncovered {
		ids = append(ids, u.ID)
	}
	if !slices.Equal(ids, []string{scopeSample, scopeWords}) {
		t.Errorf("--check: %q", ids)
	}
	if len(found.Notes) == 0 || !strings.Contains(found.Notes[0], "part of the repository. Left out: 1 file matching an `--exclude` pattern") {
		t.Errorf("the check does not say it is of a part: %q", found.Notes)
	}
	if got := evidence.AfterRecord(repo); !strings.HasPrefix(got, "Obligations without a recorded case: 2 of 2") {
		t.Errorf("%s", got)
	}
	if out, stderr, status := appRun(t, repo, "obligations", "--check", "--include", "**", "--exclude", "cli/"); status != 1 || strings.Contains(out, scopeGreet) {
		t.Errorf("the file's own scope: %d\n%s%s", status, out, stderr)
	}
}

func TestCheckWithAScopeTheFileDoesNotHoldPointsToTheFile(t *testing.T) {
	repo := scopeRepo(t, nil)
	refused := func(args ...string) {
		t.Helper()
		_, stderr, status := appRun(t, repo, append([]string{"obligations", "--check"}, args...)...)
		if status != 2 || !strings.Contains(stderr, obligations.SourceFile) || !strings.Contains(stderr, `package = ["tool-research"]`) {
			t.Errorf("%q: %d, %s", args, status, stderr)
		}
	}
	refused("--package", "tool-research")
	scopeSource(t, repo, "package = [\"tool-research\"]\nexclude = [\"cli/\"]\n")
	refused("--package", "tool-research")
}

func TestAFaultyScopeInTheSourceFileIsAnError(t *testing.T) {
	repo := scopeRepo(t, nil)
	scopeSource(t, repo, "package = \"tool\"\ninclude = [1]\nexclude = [\"\"]\n")
	_, err := obligations.Build(repo, obligations.Options{})
	for _, want := range []string{"`package` must be an array of strings", "`include` holds a value that is not a string", "`exclude` holds an empty string"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("no %q in %v", want, err)
		}
	}
}
