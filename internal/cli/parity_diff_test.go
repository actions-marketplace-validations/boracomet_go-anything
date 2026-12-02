package cli

// Ports of rust-anything's tests/diff_missing_folder.rs, tests/missing_crate.rs and
// tests/diff_before_build.rs: what the commands say when the port module is missing, has no
// recording, was never built, was built before the port changed, or answers wrongly.

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
)

// pcliBridgeHint is what the reference tells a person whose folder holds no port module
// (src/enable.rs:144, src/bridge.rs:757, src/shadow.rs:25), with go-anything's name.
const pcliBridgeHint = "run `go-anything bridge` first"

// pcliRecordHint is what a module with a manifest and no recording is told.
const pcliRecordHint = "run `go-anything record` first"

// pcliReadsManifest are the commands that read the manifest straight away, the counterparts of
// the reference's disable, report and shadow (not built yet) next to its diff.
var pcliReadsManifest = []string{"diff", "build", "record", "gate"}

// pcliManifestJSON is a hand-written manifest of a port module of no exports, as the
// reference's tests write theirs.
func pcliManifestJSON(lang string) string {
	return `{"schema":"go-anything/bridge@1","root":".","unit":"test","language":"` + lang +
		`","kind":"cshared","module_name":"test-go","exports":[]}` + "\n"
}

func TestParityCLIDiffOnAMissingFolderSaysToRunBridgeFirst(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "go-anything-diff-missing")
	var pend pcliPending
	_, _, err := pcliCLI(t, "diff", dir)
	if err == nil {
		t.Fatal("diff on a missing folder succeeded")
	}
	msg := err.Error()
	if !strings.Contains(msg, dir) {
		t.Errorf("the error does not name the folder %s: %s", dir, msg)
	}
	if strings.Contains(msg, pcliRecordHint) {
		t.Errorf("the error tells a person with no port module to record: %s", msg)
	}
	pend.ensure(strings.Contains(msg, pcliBridgeHint),
		"`diff` on a missing folder does not say \""+pcliBridgeHint+"\" (it says \"is not a port module made by `go-anything bridge`\"; area: core ReadManifest; reference tests/diff_missing_folder.rs, src/enable.rs:144)")
	pend.skip(t)
}

func TestParityCLIDiffOnAModuleWithoutCasesStillSaysToRecordFirst(t *testing.T) {
	dir := t.TempDir()
	pcliWrite(t, filepath.Join(dir, core.ManifestFile), pcliManifestJSON("python"))
	_, _, err := pcliCLI(t, "diff", dir)
	if err == nil {
		t.Fatal("diff without cases succeeded")
	}
	if !strings.Contains(err.Error(), pcliRecordHint) {
		t.Errorf("the error does not say to record first: %s", err)
	}
	if strings.Contains(err.Error(), pcliBridgeHint) {
		t.Errorf("the error tells a person with a port module to bridge: %s", err)
	}
}

// missing_crate.rs: `disable`, `report` and `shadow` on a missing folder name it and say to run
// `bridge` first, "like the commands that read the manifest straight away". Those three are not
// built; the same promise is checked for the commands that are.
func TestParityCLIEveryCommandOnAMissingFolderNamesItAndSaysToBridgeFirst(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "go-anything-missing")
	var pend pcliPending
	for _, command := range pcliReadsManifest {
		_, _, err := pcliCLI(t, command, dir)
		if err == nil {
			t.Errorf("%s on a missing folder succeeded", command)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, dir) {
			t.Errorf("%s: the error does not name the folder %s: %s", command, dir, msg)
		}
		if strings.Contains(msg, pcliRecordHint) {
			t.Errorf("%s: the error says to record: %s", command, msg)
		}
		pend.ensure(strings.Contains(msg, pcliBridgeHint),
			command+" on a missing folder does not say \""+pcliBridgeHint+"\"")
	}
	if len(pend.why) > 0 {
		pend.why = []string{strings.Join(pend.why, ", ") + " (the manifest error reads \"is not a port module made by `go-anything bridge`\"; area: core ReadManifest; reference tests/missing_crate.rs assert_hint, src/enable.rs:144, src/card.rs:111, src/shadow.rs:25)"}
	}
	pend.skip(t)
}

func TestParityCLIAFolderWithoutAManifestStillNamesTheManifest(t *testing.T) {
	dir := t.TempDir()
	var pend pcliPending
	for _, command := range pcliReadsManifest {
		_, _, err := pcliCLI(t, command, dir)
		if err == nil {
			t.Errorf("%s on a folder with no manifest succeeded", command)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, core.ManifestFile) {
			t.Errorf("%s: the error does not name %s: %s", command, core.ManifestFile, msg)
		}
		pend.ensure(strings.Contains(msg, pcliBridgeHint), command)
	}
	if len(pend.why) > 0 {
		pend.why = []string{"the error of " + strings.Join(pend.why, ", ") + " on a folder without a manifest does not say \"" + pcliBridgeHint + "\" (it says \"is not a port module made by `go-anything bridge`\"; area: core ReadManifest; reference tests/missing_crate.rs a_folder_without_a_manifest_still_names_the_manifest)"}
	}
	pend.skip(t)
}

// enable_partial_without_cases_says_to_record_first: the commands that count passes read
// cases.jsonl straight away and used to fail with a bare "No such file or directory".
func TestParityCLIDiffWithoutCasesNamesTheFileAndSaysToRecordFirst(t *testing.T) {
	dir := t.TempDir()
	pcliWrite(t, filepath.Join(dir, core.ManifestFile), pcliManifestJSON("python"))
	var pend pcliPending
	_, _, err := pcliCLI(t, "diff", dir)
	if err == nil {
		t.Fatal("diff without cases succeeded")
	}
	msg := err.Error()
	if !strings.Contains(msg, pcliRecordHint) {
		t.Errorf("the error does not say to record first: %s", msg)
	}
	if strings.HasPrefix(msg, "open ") || strings.HasPrefix(msg, "No such file") {
		t.Errorf("a bare file error: %s", msg)
	}
	pend.ensure(strings.Contains(msg, "no cases.jsonl in "+dir),
		"`diff` without a recording says \"no recording in <dir>\", not \"no cases.jsonl in <dir>\" (area: core ReadCases; reference tests/missing_crate.rs enable_partial_without_cases_says_to_record_first)")
	pend.skip(t)
}

// diff_before_build.rs: `diff` on an unbuilt module stops before it starts node or python, with
// `no built library in <dir> (run `go-anything build <dir>` first)`.
func pcliUnbuiltMessage(dir string) string {
	return "no built library in " + filepath.Join(dir, build.Dir) + " (run `go-anything build " + dir + "` first)"
}

func TestParityCLIUnbuiltTSModuleReportsRunBuildFirst(t *testing.T) {
	pcliNeed(t, "node")
	root := t.TempDir()
	pcliCopyTree(t, filepath.Join("..", "..", "testdata", "fixtures", "port", "ts"), root)
	dir := pcliBridge(t, root, "src/text.ts", "text-unbuilt-go")
	if out, stderr, err := pcliCLI(t, "record", dir, "--cases", "2"); err != nil {
		t.Fatalf("record: %v\n%s%s", err, out, stderr)
	}
	_, _, err := pcliCLI(t, "diff", dir)
	if err == nil || err.Error() != pcliUnbuiltMessage(dir) {
		t.Errorf("diff on an unbuilt TS/JS module:\n got %v\nwant %s", err, pcliUnbuiltMessage(dir))
	}
}

func TestParityCLIUnbuiltPythonModuleReportsRunBuildFirst(t *testing.T) {
	dir := t.TempDir()
	pcliWrite(t, filepath.Join(dir, core.ManifestFile), pcliManifestJSON("python"))
	pcliWrite(t, filepath.Join(dir, core.CasesFile), "{\"fn\":\"test\",\"args\":[],\"ok\":1}\n")
	_, _, err := pcliCLI(t, "diff", dir)
	if err == nil || err.Error() != pcliUnbuiltMessage(dir) {
		t.Errorf("diff on an unbuilt Python module:\n got %v\nwant %s", err, pcliUnbuiltMessage(dir))
	}
}

// A port that ends the process with status 0 before the driver writes its verdict must not be
// given the previous run's green result. The reference's driver writes one result file per run
// and says "wrote no result this run"; go-anything's drivers answer case by case, so the cases
// the process never answered are shown as such and fail.
func TestParityCLIAPortThatExitsZeroDoesNotReuseThePreviousGreenVerdict(t *testing.T) {
	pcliNeed(t, "node", "go")
	root := pcliProject(t, map[string]string{
		"package.json": `{"name":"guard","version":"0.1.0"}`,
		"src/guard.ts": "export function check(n: number): number {\n  if (n < 0) throw new RangeError('negative input');\n  return n;\n}\n",
		"inputs.jsonl": "{\"fn\": \"check\", \"args\": [-1]}\n{\"fn\": \"check\", \"args\": [2]}\n",
	})
	dir := pcliBridge(t, root, "src/guard.ts", "guard-exit-go")
	pcliRecord(t, dir, filepath.Join(root, "inputs.jsonl"))

	pcliWritePort(t, dir, "package port\n\nimport \"errors\"\n\nfunc Check(n float64) (float64, error) {\n\tif n < 0 {\n\t\treturn 0, errors.New(\"RangeError: negative input\")\n\t}\n\treturn n, nil\n}\n")
	pcliBuild(t, dir)
	first := pcliDiffJSON(t, dir)
	if first.Passed != 2 || first.Failed != 0 {
		t.Fatalf("the correct port: %d passed, %d failed: %v", first.Passed, first.Failed, first.Report)
	}

	pcliWritePort(t, dir, "package port\n\nimport \"os\"\n\nfunc Check(n float64) (float64, error) {\n\tos.Exit(0)\n\treturn n, nil\n}\n")
	pcliBuild(t, dir)
	text, err := pcliDiffText(t, dir)
	if err == nil {
		t.Fatalf("a port that ends the process passed:\n%s", text)
	}
	if !strings.Contains(text, "0/2 cases match") {
		t.Errorf("a port that ends the process: want 0 of 2 cases matching:\n%s", text)
	}
	if !strings.Contains(text, "the process ended before it answered") {
		t.Errorf("the verdict does not say the process ended:\n%s", text)
	}
}

// The error class is part of the recording: a port that throws another class, or panics, is not
// "also throwing".
func TestParityCLIAPortMustThrowTheRecordedErrorClassAndNeverPanic(t *testing.T) {
	pcliNeed(t, "node", "go")
	root := pcliProject(t, map[string]string{
		"package.json": "{\"name\": \"checks\", \"type\": \"module\"}\n",
		"check.ts":     "export function check(n: number): number {\n  if (n < 0) throw new RangeError('negative')\n  if (n > 100) throw new Error('too big')\n  return n\n}\n",
		"inputs.jsonl": "{\"fn\": \"check\", \"args\": [-1]}\n{\"fn\": \"check\", \"args\": [200]}\n{\"fn\": \"check\", \"args\": [5]}\n",
	})
	dir := pcliBridge(t, root, "check.ts", "checks-go")
	pcliRecord(t, dir, filepath.Join(root, "inputs.jsonl"))
	recorded, err := os.ReadFile(filepath.Join(dir, core.CasesFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, class := range []string{`"error_type":"RangeError"`, `"error_type":"Error"`} {
		if !strings.Contains(string(recorded), class) {
			t.Fatalf("the recording lacks %s:\n%s", class, recorded)
		}
	}
	portThrowing := func(body string) pcliVerdict {
		t.Helper()
		pcliWritePort(t, dir, "package port\n\nimport \"errors\"\n\nvar _ = errors.New\n\nfunc Check(n float64) (float64, error) {\n"+body+"\n}\n")
		pcliBuild(t, dir)
		return pcliDiffJSON(t, dir)
	}
	expect := func(what string, v pcliVerdict, passed, failed int) {
		t.Helper()
		if v.Passed != passed || v.Failed != failed {
			t.Errorf("%s: %d passed, %d failed, want %d and %d: %v", what, v.Passed, v.Failed, passed, failed, v.Report)
		}
	}

	good := portThrowing("\tif n < 0 {\n\t\treturn 0, errors.New(\"RangeError: x\")\n\t}\n\tif n > 100 {\n\t\treturn 0, errors.New(\"Error: y\")\n\t}\n\treturn n, nil")
	expect("the exact port", good, 3, 0)
	if got, ok := good.Report["untyped_errors"]; ok && got != float64(0) {
		t.Errorf("untyped_errors = %v on a typed recording", got)
	}
	// Always a TypeError: right that it throws, the wrong class for both recorded errors.
	expect("always a TypeError", portThrowing("\tif n < 0 || n > 100 {\n\t\treturn 0, errors.New(\"TypeError: x\")\n\t}\n\treturn n, nil"), 1, 2)
	// A plain Error where a RangeError was recorded.
	expect("a plain Error", portThrowing("\tif n < 0 || n > 100 {\n\t\treturn 0, errors.New(\"Error: x\")\n\t}\n\treturn n, nil"), 2, 1)
	// A Go panic is how a bug of the port arrives: never an agreeing error.
	expect("a panic", portThrowing("\tif n < 0 || n > 100 {\n\t\tpanic(\"boom\")\n\t}\n\treturn n, nil"), 1, 2)

	// A recording from before error classes were kept: any non-panic throw agrees, and the
	// verdict says how many cases it did not hold to a class.
	stripped := strings.NewReplacer(`,"error_type":"RangeError"`, "", `,"error_type":"Error"`, "").Replace(string(recorded))
	pcliWrite(t, filepath.Join(dir, core.CasesFile), stripped)
	legacy := portThrowing("\tif n < 0 || n > 100 {\n\t\treturn 0, errors.New(\"TypeError: x\")\n\t}\n\treturn n, nil")
	expect("a legacy recording and a TypeError", legacy, 3, 0)
	var pend pcliPending
	pend.ensure(legacy.Report["untyped_errors"] == float64(2),
		"`diff --json` has no untyped_errors count for recorded errors that carry no class (area: bridge/harness; reference src/harness.rs:125-128)")
	var noted bool
	notes, _ := legacy.Report["notes"].([]any)
	for _, n := range notes {
		if s, _ := n.(string); strings.Contains(s, "carry no error class") {
			noted = true
		}
	}
	pend.ensure(noted, "`diff` has no note \"... carry no error class (recorded by an older version) ...\" for a recording that holds no error classes (area: bridge/harness; reference src/harness.rs:1918-1923)")
	pend.skip(t)
}

// stale_crate of diff_before_build.rs: a module whose built library is older than the port's
// sources, for each source language that has a library. The library was built a minute ago; the
// port changed since.
func pcliStaleModule(t *testing.T, lang string) string {
	t.Helper()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, core.ManifestFile)
	pcliWrite(t, manifestPath, pcliManifestJSON(lang))
	pcliWrite(t, filepath.Join(dir, core.CasesFile), "{\"fn\":\"test\",\"args\":[],\"ok\":1}\n")
	pcliWrite(t, filepath.Join(dir, "go.mod"), "module test_go\n\ngo 1.25\n")
	portFile := filepath.Join(dir, core.PortFile)
	pcliWrite(t, portFile, "package port\n")
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	lib := build.Library(dir, m)
	pcliWrite(t, lib, "")
	now := time.Now()
	set := func(path string, at time.Time) {
		t.Helper()
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	set(lib, now.Add(-time.Minute))
	set(manifestPath, now.Add(-2*time.Minute))
	set(filepath.Join(dir, "go.mod"), now.Add(-2*time.Minute))
	set(portFile, now)
	return dir
}

// A forgotten `build` must be noticed for every kind of module: the previous port would be
// tested and its verdict shown as this one's.
func TestParityCLIDiffRefusesALibraryOlderThanThePort(t *testing.T) {
	var pend pcliPending
	for _, lang := range []string{"python", "ts"} {
		dir := pcliStaleModule(t, lang)
		_, _, err := pcliCLI(t, "diff", dir)
		if err == nil {
			t.Errorf("%s: diff of a stale library succeeded", lang)
			continue
		}
		msg := err.Error()
		ok := strings.Contains(msg, "older than") && strings.Contains(msg, "go-anything build")
		pend.ensure(ok, lang+" -> \""+pcliShort(strings.ReplaceAll(msg, dir, "<dir>"))+"\"")
	}
	if len(pend.why) > 0 {
		pend.why = []string{"`diff` does not refuse a built library older than the port's sources (\"... is older than the crate's sources, so diff would test the previous port; run `go-anything build <dir>` first\"): it answered " + strings.Join(pend.why, "; ") + " (area: bridge/harness, internal/harness checkBuilt only looks for the file; reference tests/diff_before_build.rs diff_refuses_a_library_older_than_the_port_for_every_kind, src/harness.rs:1136-1975 stale_build)"}
	}
	pend.skip(t)
}

// copyTree copies a folder of fixtures into dst.
func pcliCopyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}
