package deps_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/deps"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func behaviorTestNames(t *testing.T) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "behavior_test.go", nil, 0)
	if err != nil {
		t.Fatalf("parsing behavior_test.go: %v", err)
	}
	names := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
			names[fn.Name.Name] = true
		}
	}
	return names
}

var nonAnchorChars = regexp.MustCompile(`[^a-z0-9 -]`)

// githubAnchor computes the GitHub-flavored Markdown heading anchor for a heading line.
func githubAnchor(heading string) string {
	s := strings.ToLower(strings.TrimSpace(heading))
	s = nonAnchorChars.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, " ", "-")
	return s
}

func pitfallsAnchors(t *testing.T) map[string]bool {
	t.Helper()
	path := filepath.Join(repoRoot(t), "docs", "pitfalls.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	anchors := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			title := strings.TrimLeft(trimmed, "#")
			anchors["docs/pitfalls.md#"+githubAnchor(title)] = true
		}
	}
	return anchors
}

func validateCatalogEntries(entries []deps.Entry, tests, anchors map[string]bool) []string {
	var errs []string
	for _, e := range entries {
		if e.Name == "" || e.Category == "" || e.Summary == "" {
			errs = append(errs, e.Name+": missing name, category, or summary")
		}
		if e.NoDirectEquivalent {
			if strings.TrimSpace(e.Advice) == "" {
				errs = append(errs, e.Name+": no_direct_equivalent requires non-empty advice")
			}
		} else if len(e.Go) == 0 {
			errs = append(errs, e.Name+": must list at least one go package or set no_direct_equivalent=true")
		}
		seenThirdParty := false
		for _, g := range e.Go {
			if g.Pkg == "" || g.When == "" {
				errs = append(errs, e.Name+": go option missing pkg or when")
			}
			if g.Stdlib && seenThirdParty {
				errs = append(errs, e.Name+": stdlib package "+g.Pkg+" appears after third-party package")
			}
			if !g.Stdlib {
				seenThirdParty = true
			}
		}
		for _, d := range e.Differences {
			if strings.TrimSpace(d.Note) == "" {
				errs = append(errs, e.Name+": difference has empty note")
			}
			switch d.Evidence {
			case deps.EvidenceRun:
				if d.Test == "" {
					errs = append(errs, e.Name+": evidence=run requires a test name")
				} else if !tests[d.Test] {
					errs = append(errs, e.Name+": evidence=run names missing test "+d.Test)
				}
			case deps.EvidenceUnverified:
				if d.Test != "" {
					errs = append(errs, e.Name+": evidence=unverified must not set test="+d.Test)
				}
			default:
				errs = append(errs, e.Name+": invalid evidence "+d.Evidence)
			}
		}
		for _, p := range e.Pitfalls {
			if !anchors[p] {
				errs = append(errs, e.Name+": pitfall anchor does not exist in docs/pitfalls.md: "+p)
			}
		}
	}
	return errs
}

func TestCatalogIntegrityAndEvidenceLinks(t *testing.T) {
	cat, err := deps.Default()
	if err != nil {
		t.Fatalf("Default() failed: %v", err)
	}
	all, err := cat.List("")
	if err != nil {
		t.Fatal(err)
	}
	npm, err := cat.List("npm")
	if err != nil {
		t.Fatal(err)
	}
	pypi, err := cat.List("pypi")
	if err != nil {
		t.Fatal(err)
	}
	if len(npm) < 55 {
		t.Errorf("npm catalog has %d packages, want at least 55", len(npm))
	}
	if len(pypi) < 45 {
		t.Errorf("pypi catalog has %d packages, want at least 45", len(pypi))
	}

	tests := behaviorTestNames(t)
	anchors := pitfallsAnchors(t)
	if errs := validateCatalogEntries(all, tests, anchors); len(errs) > 0 {
		t.Fatalf("catalog validation failed:\n%s", strings.Join(errs, "\n"))
	}

	// Ensure at least 20 distinct behavior tests are linked by evidence="run" entries.
	usedTests := map[string]bool{}
	for _, e := range all {
		for _, d := range e.Differences {
			if d.Evidence == deps.EvidenceRun {
				usedTests[d.Test] = true
			}
		}
	}
	if len(usedTests) < 20 {
		t.Errorf("only %d distinct behavior tests linked by catalog entries, want at least 20", len(usedTests))
	}
	for name := range tests {
		if !usedTests[name] {
			t.Errorf("behavior test %s is not referenced by any catalog entry", name)
		}
	}
}

// Regression test: planting a nonexistent test name, out-of-order stdlib, or broken pitfall
// anchor MUST be caught by validateCatalogEntries.
func TestCatalogValidatorCatchesPlantedBugs(t *testing.T) {
	tests := behaviorTestNames(t)
	anchors := pitfallsAnchors(t)

	bad := []deps.Entry{
		{
			Name:     "bad-test",
			Category: "http-client",
			Summary:  "test",
			Go: []deps.GoOption{
				{Pkg: "github.com/example/thirdparty", Stdlib: false, When: "third"},
				{Pkg: "net/http", Stdlib: true, When: "stdlib after third-party"},
			},
			Differences: []deps.Difference{
				{Note: "fake", Evidence: deps.EvidenceRun, Test: "TestDoesNotExist"},
			},
			Pitfalls: []string{"docs/pitfalls.md#nonexistent-heading"},
		},
	}
	errs := validateCatalogEntries(bad, tests, anchors)
	if len(errs) != 3 {
		t.Fatalf("expected 3 planted errors (stdlib order, missing test, missing pitfall), got %d: %v", len(errs), errs)
	}
}

func TestLookupAndAliases(t *testing.T) {
	rep, err := deps.LookupReport("axios", "")
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Found || len(rep.Entries) != 1 || rep.Entries[0].Name != "axios" {
		t.Fatalf("unexpected axios lookup: %+v", rep)
	}
	md := rep.Markdown()
	if !strings.Contains(md, "net/http") || !strings.Contains(md, "[evidence: run (TestBehaviorHTTPNon2xxNotError)]") {
		t.Fatalf("markdown missing expected content:\n%s", md)
	}

	// PyPI alias & PEP 503 normalization.
	rep2, err := deps.LookupReport("PyYAML", "pypi")
	if err != nil {
		t.Fatal(err)
	}
	if !rep2.Found || rep2.Entries[0].Name != "pyyaml" {
		t.Fatalf("unexpected PyYAML lookup: %+v", rep2)
	}

	repAlias, err := deps.LookupReport("psycopg2_binary", "pypi")
	if err != nil {
		t.Fatal(err)
	}
	if !repAlias.Found || repAlias.Entries[0].Name != "psycopg2" {
		t.Fatalf("unexpected psycopg2_binary alias lookup: %+v", repAlias)
	}

	// Dual-ecosystem package returns both when --ecosystem is omitted.
	repBoth, err := deps.LookupReport("redis", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(repBoth.Entries) != 2 {
		t.Fatalf("expected redis in both npm and pypi, got %d entries", len(repBoth.Entries))
	}

	// Scoped npm package.
	repScoped, err := deps.LookupReport("@anthropic-ai/sdk", "npm")
	if err != nil {
		t.Fatal(err)
	}
	if !repScoped.Found || repScoped.Entries[0].Name != "@anthropic-ai/sdk" {
		t.Fatalf("unexpected scoped lookup: %+v", repScoped)
	}
	if !strings.Contains(repScoped.Markdown(), "[evidence: unverified]") {
		t.Fatalf("expected unverified label in markdown:\n%s", repScoped.Markdown())
	}

	// Honest "no direct equivalent" entry.
	repNumpy, err := deps.LookupReport("numpy", "pypi")
	if err != nil {
		t.Fatal(err)
	}
	if !repNumpy.Found || !repNumpy.Entries[0].NoDirectEquivalent {
		t.Fatalf("expected numpy no_direct_equivalent=true, got %+v", repNumpy)
	}
	if !strings.Contains(repNumpy.Markdown(), "No direct equivalent") {
		t.Fatalf("expected 'No direct equivalent' in numpy markdown:\n%s", repNumpy.Markdown())
	}

	// Unknown package.
	repUnknown, err := deps.LookupReport("definitely-not-in-catalog-xyz", "")
	if err != nil {
		t.Fatal(err)
	}
	if repUnknown.Found {
		t.Fatalf("expected Found=false for unknown package")
	}

	// Invalid ecosystem rejected.
	if _, err := deps.LookupReport("axios", "cargo"); err == nil {
		t.Fatal("expected invalid ecosystem to fail")
	}
}

func TestScanRepositoryManifests(t *testing.T) {
	dir := t.TempDir()

	// package.json with direct, dev, overlapping direct+dev, and unknown deps.
	pkgJSON := `{
  "name": "demo",
  "dependencies": {
    "axios": "^1.7.0",
    "express": "^4.19.0",
    "some-custom-npm-pkg": "^1.0.0"
  },
  "devDependencies": {
    "vitest": "^2.0.0",
    "axios": "^1.7.0",
    "my-internal-linter": "^0.1.0"
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(pkgJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	// requirements.txt with -r include, comments, extras, and VCS URL.
	reqBase := "requests>=2.31\n# comment\n-r extra.txt\ngit+https://github.com/org/repo.git\n"
	reqExtra := "numpy==2.0.0\nunknown_py_tool>=1.0 ; python_version >= '3.10'\n-r requirements.txt\n"
	if err := os.WriteFile(filepath.Join(dir, "requirements.txt"), []byte(reqBase), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "extra.txt"), []byte(reqExtra), 0o644); err != nil {
		t.Fatal(err)
	}

	// pyproject.toml with PEP 621 dependencies, optional-dependencies, PEP 735 dependency-groups, and Poetry dev group.
	pyproject := `[project]
name = "demo"
dependencies = ["pydantic>=2.0", "fastapi[standard]>=0.115"]

[project.optional-dependencies]
dev = ["pytest>=8.0"]

[dependency-groups]
lint = ["custom-ruff-plugin>=0.5"]

[tool.poetry.dependencies]
python = "^3.11"
psycopg2-binary = "^2.9"

[tool.poetry.group.test.dependencies]
responses = "^0.25"
`
	if err := os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte(pyproject), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := deps.ScanReport(dir, "")
	if err != nil {
		t.Fatalf("ScanReport failed: %v", err)
	}
	if rep.Schema != deps.Schema || rep.Mode != "scan" {
		t.Fatalf("unexpected header: schema=%q mode=%q", rep.Schema, rep.Mode)
	}
	if len(rep.Manifests) != 3 {
		t.Fatalf("manifests = %v, want 3", rep.Manifests)
	}

	// Verify known deps and dev flags.
	byKey := map[string]deps.RepoDep{}
	for _, p := range rep.Packages {
		byKey[string(p.Ecosystem)+":"+p.Entry.Name] = p
	}
	if d, ok := byKey["npm:axios"]; !ok || d.Dev {
		t.Errorf("npm:axios should be known and non-dev (direct overrides dev), got %+v", d)
	}
	if d, ok := byKey["npm:vitest"]; !ok || !d.Dev {
		t.Errorf("npm:vitest should be known and dev=true, got %+v", d)
	}
	if d, ok := byKey["pypi:requests"]; !ok || d.Dev {
		t.Errorf("pypi:requests should be known and non-dev, got %+v", d)
	}
	if d, ok := byKey["pypi:numpy"]; !ok || !d.Entry.NoDirectEquivalent {
		t.Errorf("pypi:numpy (from -r extra.txt) should be known with no_direct_equivalent, got %+v", d)
	}
	if d, ok := byKey["pypi:pytest"]; !ok || !d.Dev {
		t.Errorf("pypi:pytest should be known and dev=true, got %+v", d)
	}
	if d, ok := byKey["pypi:psycopg2"]; !ok || d.Dev {
		t.Errorf("pypi:psycopg2 (via psycopg2-binary alias) should be known and non-dev, got %+v", d)
	}
	if d, ok := byKey["pypi:responses"]; !ok || !d.Dev {
		t.Errorf("pypi:responses should be known and dev=true, got %+v", d)
	}

	// Verify unknown deps are listed as unknown (and python/VCS URLs are excluded).
	unk := map[string]deps.UnknownDep{}
	for _, u := range rep.Unknown {
		unk[string(u.Ecosystem)+":"+u.Name] = u
	}
	if u, ok := unk["npm:some-custom-npm-pkg"]; !ok || u.Dev {
		t.Errorf("expected npm:some-custom-npm-pkg unknown non-dev, got %+v", u)
	}
	if u, ok := unk["npm:my-internal-linter"]; !ok || !u.Dev {
		t.Errorf("expected npm:my-internal-linter unknown dev, got %+v", u)
	}
	if u, ok := unk["pypi:unknown-py-tool"]; !ok || u.Dev {
		t.Errorf("expected pypi:unknown-py-tool unknown non-dev, got %+v", u)
	}
	if u, ok := unk["pypi:custom-ruff-plugin"]; !ok || !u.Dev {
		t.Errorf("expected pypi:custom-ruff-plugin unknown dev, got %+v", u)
	}
	if _, hasGit := unk["pypi:git"]; hasGit {
		t.Errorf("VCS URL git+https://... must not be parsed as package 'git'")
	}
	if _, hasPy := unk["pypi:python"]; hasPy {
		t.Errorf("poetry python constraint must not be listed as a dependency")
	}

	// JSON round-trip succeeds.
	data, err := rep.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	// Ecosystem filter narrows scan to npm only.
	npmOnly, err := deps.ScanReport(dir, "npm")
	if err != nil {
		t.Fatal(err)
	}
	if len(npmOnly.Manifests) != 1 || npmOnly.Manifests[0] != "package.json" {
		t.Fatalf("npm-only scan manifests = %v, want [package.json]", npmOnly.Manifests)
	}
}

func TestScanEmptyDirErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := deps.ScanReport(dir, ""); err == nil {
		t.Fatal("expected error when no manifests exist in directory")
	}
}

func TestIsDirTarget(t *testing.T) {
	if !deps.IsDirTarget(".") || !deps.IsDirTarget("..") || !deps.IsDirTarget("./sub") {
		t.Fatal("expected relative directory markers to be detected as dir targets")
	}
	if deps.IsDirTarget("axios") || deps.IsDirTarget("@anthropic-ai/sdk") {
		t.Fatal("expected package names not to be treated as dir targets")
	}
	dir := t.TempDir()
	if !deps.IsDirTarget(dir) {
		t.Fatalf("expected existing directory %s to be a dir target", dir)
	}
}
