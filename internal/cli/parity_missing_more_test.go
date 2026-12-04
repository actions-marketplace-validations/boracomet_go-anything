package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// Ports of the rows of rust-anything's tests/missing_crate.rs whose commands came after
// parity_diff_test.go was written: `disable`, `report`, `shadow`, `bench` and --resolve-from.

func TestParityCLIDisableReportAndShadowOnAMissingFolderSayToBridgeFirst(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "go-anything-missing")
	for _, command := range []string{"disable", "report", "shadow"} {
		_, _, err := pcliCLI(t, command, dir)
		if err == nil {
			t.Errorf("%s on a missing folder succeeded", command)
			continue
		}
		if msg := err.Error(); !strings.Contains(msg, dir) || !strings.Contains(msg, pcliBridgeHint) {
			t.Errorf("%s: the error does not name %s and say %q: %s", command, dir, pcliBridgeHint, msg)
		}
	}
}

// bench_and_report_reject_zero_min_ms, the bench half: go-anything's `report` reads the rows
// bench saved and times nothing, so it has no --min-ms.
func TestParityCLIBenchRejectsZeroMinMs(t *testing.T) {
	_, _, err := pcliCLI(t, "bench", filepath.Join(t.TempDir(), "missing"), "--min-ms", "0")
	if err == nil || !strings.Contains(err.Error(), "--min-ms") || !strings.Contains(err.Error(), "at least 1") {
		t.Fatalf("bench --min-ms 0: %v", err)
	}
}

func TestParityCLIBenchRecordAndFuzzOnAMissingResolveFromNameTheFolder(t *testing.T) {
	module := filepath.Join(t.TempDir(), "bench-module")
	resolve := filepath.Join(t.TempDir(), "bench-resolve")
	for _, command := range []string{"bench", "record", "fuzz"} {
		_, _, err := pcliCLI(t, command, module, "--resolve-from", resolve)
		if err == nil || !strings.Contains(err.Error(), "resolving "+resolve) {
			t.Errorf("%s --resolve-from %s: %v", command, resolve, err)
		}
	}
}

// report_takes_resolve_from_like_bench_and_fuzz, where the flag does its work: a TS original
// imports an npm package its own tree has not installed; record fails without --resolve-from and
// records the call with it, from the other folder's node_modules.
func TestParityCLIRecordResolvesNpmPackagesFromTheResolveFromFolder(t *testing.T) {
	pcliNeed(t, "node", "go")
	root := pcliProject(t, map[string]string{
		"package.json": "{\"name\": \"pad\", \"version\": \"1.0.0\", \"type\": \"module\"}\n",
		"src/pad.ts":   "import { padTo } from 'pad-helper'\n\nexport function pad(s: string): string {\n  return padTo(s, 4)\n}\n",
		"inputs.jsonl": "{\"fn\": \"pad\", \"args\": [\"ab\"]}\n",
	})
	elsewhere := t.TempDir()
	pcliWrite(t, filepath.Join(elsewhere, "node_modules", "pad-helper", "package.json"),
		"{\"name\": \"pad-helper\", \"version\": \"1.0.0\", \"type\": \"module\", \"main\": \"index.js\"}\n")
	pcliWrite(t, filepath.Join(elsewhere, "node_modules", "pad-helper", "index.js"),
		"export function padTo (s, n) { return s.padStart(n, '.') }\n")
	dir := pcliBridge(t, root, "src/pad.ts", "pad-go")
	inputs := filepath.Join(root, "inputs.jsonl")
	if out, stderr, err := pcliCLI(t, "record", dir, "--cases", "0", "--inputs", inputs); err == nil {
		cases, _ := os.ReadFile(filepath.Join(dir, "cases.jsonl"))
		if strings.Contains(string(cases), `"..ab"`) {
			t.Fatalf("record found pad-helper without --resolve-from:\n%s%s", out, stderr)
		}
	}
	pcliRecord(t, dir, inputs, "--resolve-from", elsewhere)
	cases, err := os.ReadFile(filepath.Join(dir, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cases), `"..ab"`) {
		t.Fatalf("the call did not return \"..ab\" through pad-helper from %s:\n%s", elsewhere, cases)
	}
}

// unbuilt_go_crate_reports_run_build_first, with go-anything's source languages in place of Go
// (Rust is go-anything's counterpart of rust-anything's Go): diff on a recorded module of each
// language that has no built library says to build first, as it does for Python and TS/JS.
func TestParityCLIUnbuiltModuleOfEveryLanguageReportsRunBuildFirst(t *testing.T) {
	for _, lang := range core.Langs {
		dir := t.TempDir()
		pcliWrite(t, filepath.Join(dir, core.ManifestFile), pcliManifestJSON(string(lang)))
		pcliWrite(t, filepath.Join(dir, core.CasesFile), "{\"fn\":\"test\",\"args\":[],\"ok\":1}\n")
		_, _, err := pcliCLI(t, "diff", dir)
		if err == nil || err.Error() != pcliUnbuiltMessage(dir) {
			t.Errorf("diff on an unbuilt %s module:\n got %v\nwant %s", lang, err, pcliUnbuiltMessage(dir))
		}
	}
}
