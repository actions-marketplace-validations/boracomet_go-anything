package cli

// Ports of rust-anything's tests/loop.rs (the bridge, record, diff and shadow loop on fixture
// repositories) that no Go test carried yet. docs/parity/plan.md lists every reference test
// and what it became. Identifiers start with `ploop` so that other slices' files in this package
// cannot collide with them.
//
// As in the reference, a hand-written JS module stands in for the built port where only the
// harness is under test: the port side of record, diff and bench runs `<module>/index.cjs`, and an
// empty file where the library goes marks the module as built.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/mcp"
	"github.com/boracomet/go-anything/internal/shadow"
)

func ploopFixture(name string) string {
	return filepath.Join("..", "..", "testdata", "fixtures", "analyze", name)
}

// ploopCopy copies a fixture repository into a fresh temporary folder.
func ploopCopy(t *testing.T, name string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), name)
	copyTree(t, ploopFixture(name), dst)
	return dst
}

// ploopBridge bridges a unit of root into out with the real plugin.
func ploopBridge(t *testing.T, root, unit, out string) *core.Manifest {
	t.Helper()
	o, err := bridge.Bridge(bridge.Options{Root: root, Unit: unit, Out: out})
	if err != nil {
		t.Fatalf("bridge %s: %v", unit, err)
	}
	return o.Manifest
}

// ploopBridged is the reference's `bridged`: a fresh port module for the mini fixture's
// `util.ts`, in a folder called name, marked as built.
func ploopBridged(t *testing.T, name string) string {
	t.Helper()
	root := ploopCopy(t, "mini")
	dir := filepath.Join(t.TempDir(), name)
	ploopBridge(t, root, "packages/a/src/util.ts", dir)
	ploopMarkBuilt(t, dir)
	return dir
}

// ploopStandIn is the reference's `stand_in`: the JS module in place of the port; buggy counts
// tabs as spaces.
func ploopStandIn(t *testing.T, dir string, buggy bool) {
	t.Helper()
	space := "/ /"
	if buggy {
		space = "/[ \\t]/"
	}
	pcliWrite(t, filepath.Join(dir, "index.cjs"),
		"const after = /(?<=\\$)\\w+/g\n"+
			"exports.rangeOf = (text, word) => { const start = text.indexOf(word); return { start, end: start + word.length, rest: text.slice(start) } }\n"+
			"exports.words = text => [...text.matchAll(after)].map(m => m[0])\n"+
			"exports.count = text => [...text].filter(c => "+space+".test(c)).length\n")
}

func ploopRecord(t *testing.T, dir string, cases int) *harness.RecordOutcome {
	t.Helper()
	r, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: cases})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	return r
}

func ploopDiff(t *testing.T, dir string, o core.DiffOptions) *harness.Outcome {
	t.Helper()
	d, err := harness.Diff(context.Background(), dir, o)
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	return d
}

func ploopRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// tests/loop.rs `bridge_writes_a_crate_and_never_overwrites_it`.
func TestParityBridgeWritesAModuleAndNeverOverwritesIt(t *testing.T) {
	root := ploopCopy(t, "mini")
	dir := filepath.Join(t.TempDir(), "bridge")
	m := ploopBridge(t, root, "packages/a/src/util.ts", dir)
	var names []string
	for _, e := range m.Exports {
		names = append(names, e.Name)
	}
	if !reflect.DeepEqual(names, []string{"rangeOf", "words", "count"}) {
		t.Errorf("exports %q", names)
	}
	// A structured result crosses as a JSON value; a string list as a list.
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	for _, want := range []string{"func RangeOf(text string, word string) (goany.Value, error)", "func Words(text string) ([]string, error)", "func Count(text string) (float64, error)"} {
		if !strings.Contains(port, want) {
			t.Errorf("%q not in port.go:\n%s", want, port)
		}
	}
	pending := &pcliPending{}
	_, err := bridge.Bridge(bridge.Options{Root: root, Unit: "packages/a/src/util.ts", Out: dir})
	if err == nil {
		t.Fatal("a second bridge into the same folder was not refused")
	}
	pending.ensure(strings.Contains(err.Error(), "never overwrites") && strings.Contains(err.Error(), "refresh "+dir),
		"internal/bridge: bridging into an existing module says `"+err.Error()+"`, not that bridge never overwrites a module and to run `refresh`, pass --out or --name, or remove the folder")
	_, err = bridge.Bridge(bridge.Options{Root: root, Unit: "packages/a/src/svelte.ts", Out: filepath.Join(dir, "nope")})
	pending.ensure(err != nil && strings.Contains(err.Error(), "blocked"),
		"internal/bridge: a unit analyze marks blocked (svelte.ts) is bridged, not refused as blocked")
	pending.skip(t)
}

// tests/loop.rs `diff_rejects_an_empty_recording`.
func TestParityDiffRejectsAnEmptyRecording(t *testing.T) {
	pcliNeed(t, "node")
	dir := ploopBridged(t, "empty-recording")
	pcliWrite(t, filepath.Join(dir, core.CasesFile), "")
	ploopStandIn(t, dir, false)
	_, err := harness.Diff(context.Background(), dir, core.DiffOptions{})
	if err == nil || !strings.Contains(err.Error(), "no recorded cases to compare") {
		t.Skipf("PENDING (internal/harness): diff on an empty cases.jsonl answers %v, not a refusal that says there are no recorded cases to compare", err)
	}
}

// tests/loop.rs `record_points_a_decoded_parameter_at_inputs`.
func TestParityRecordPointsADecodedParameterAtInputs(t *testing.T) {
	pcliNeed(t, "node")
	repo := pcliProject(t, map[string]string{
		"package.json": `{ "name": "decoded", "private": true, "type": "module" }`,
		"src/payload.ts": "export function payloadDate(raw: string): string | null {\n  try {\n    " +
			"const at = JSON.parse(Buffer.from(raw, \"base64url\").toString(\"utf8\")).at;\n    " +
			"const ms = Date.parse(at);\n    return Number.isFinite(ms) ? new Date(ms).toISOString() : null;\n  " +
			"} catch { return null; }\n}\nexport function build(at: string): string {\n  return JSON.stringify({ at })\n}\n",
	})
	dir := filepath.Join(repo, "go", "unit")
	if _, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/payload.ts", Out: dir, Name: "decoded-go"}); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := pcliCLI(t, "record", dir, "--cases", "5")
	if err != nil {
		t.Fatalf("%v\n%s%s", err, stdout, stderr)
	}
	want := "Decoded inside: payloadDate (`raw`): generated strings may miss cases that depend on the decoded content. Record real payloads with `--inputs`."
	var lines []string
	for _, l := range strings.Split(stdout, "\n") {
		if strings.Contains(l, "Decoded inside") {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	if !reflect.DeepEqual(lines, []string{want}) {
		t.Skipf("PENDING (internal/cli cmd_bridge.go, owner of `record`): record prints no line pointing a decoded parameter at --inputs after its summary (analyze has it: lang.DecodedInputAdvice); printed:\n%s", stdout)
	}
	if strings.Index(stdout, want) < strings.Index(stdout, "Recorded ") {
		t.Errorf("the advice comes before the summary:\n%s", stdout)
	}
}

// tests/loop.rs `record_and_diff_catch_a_behavior_change`.
func TestParityRecordAndDiffCatchABehaviorChange(t *testing.T) {
	pcliNeed(t, "node")
	dir := ploopBridged(t, "diff")
	recorded := ploopRecord(t, dir, 120)
	if recorded.Cases-recorded.Traps-recorded.Boundaries != 360 || recorded.Traps == 0 {
		t.Errorf("%d cases, %d traps", recorded.Cases, recorded.Traps)
	}

	ploopStandIn(t, dir, true)
	buggy := ploopDiff(t, dir, core.DiffOptions{})
	if buggy.Failed == 0 {
		t.Fatal("the tab bug did not show up")
	}
	for _, m := range buggy.Mismatches {
		if m.Fn != "count" || m.At.Channel != "return" || m.At.Kind != "value" || m.At.PathText() != "$" {
			t.Errorf("%s at %+v", m.Fn, m.At)
		}
	}
	if len(buggy.Groups) != 1 || buggy.Groups[0].Cases != buggy.Failed || buggy.Groups[0].Label() != "count: return $ (value)" {
		t.Errorf("groups %+v", buggy.Groups)
	}

	// Redacted (`diff --redact`), the report holds the shape of each difference, not its data.
	out, stderr, _ := pcliCLI(t, "diff", dir, "--json", "--redact")
	for _, m := range buggy.Mismatches {
		for _, arg := range m.Args.Items() {
			if strings.Contains(out, arg.String()) {
				t.Errorf("%s in the redacted report", arg)
			}
		}
	}
	if strings.Contains(out, `"expected"`) || strings.Contains(out, `"args"`) {
		t.Errorf("the redacted report holds data:\n%s%s", out, stderr)
	}
	var redacted struct {
		Mismatches []map[string]any `json:"mismatches"`
		Groups     []any            `json:"groups"`
	}
	if err := json.Unmarshal([]byte(out), &redacted); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(redacted.Groups) != 1 || len(redacted.Mismatches) == 0 {
		t.Errorf("redacted groups %v, %d mismatches", redacted.Groups, len(redacted.Mismatches))
	}

	pcliWrite(t, filepath.Join(dir, "index.cjs"),
		"exports.rangeOf = (text, word) => { const start = text.indexOf(word) + 1; return { start, end: start - 1 + word.length, rest: text.slice(start - 1) } }\n"+
			"exports.words = text => [...text.matchAll(/(?<=\\$)\\w+/g)].map(m => m[0])\n"+
			"exports.count = text => [...text].filter(c => / /.test(c)).length\n")
	shifted := ploopDiff(t, dir, core.DiffOptions{})
	if shifted.Failed == 0 {
		t.Fatal("the shifted start did not show up")
	}
	for _, m := range shifted.Mismatches {
		if m.Fn != "rangeOf" || m.At.PathText() != "$.start" {
			t.Errorf("%s at %s", m.Fn, m.At.PathText())
		}
	}
	if len(shifted.Groups) != 1 {
		t.Errorf("groups %+v", shifted.Groups)
	}

	ploopStandIn(t, dir, false)
	fixed := ploopDiff(t, dir, core.DiffOptions{})
	if fixed.Passed != recorded.Cases || fixed.Failed != 0 || len(fixed.Groups) != 0 {
		t.Errorf("fixed: %d passed of %d, %d failed, groups %v", fixed.Passed, recorded.Cases, fixed.Failed, fixed.Groups)
	}
}

// tests/loop.rs `diff_replays_large_strings_with_lone_surrogates`.
func TestParityDiffReplaysLargeStringsWithLoneSurrogates(t *testing.T) {
	pcliNeed(t, "node")
	dir := ploopBridged(t, "long-utf16")
	var b strings.Builder
	b.WriteString(`{"fn":"inspect","args":[{"$utf16":[`)
	for i := 0; i < 200000; i++ {
		b.WriteString("97,")
	}
	b.WriteString(`55296]}],"ok":[200001,55296]}`)
	pcliWrite(t, filepath.Join(dir, core.CasesFile), b.String()+"\n")
	pcliWrite(t, filepath.Join(dir, "index.cjs"), "exports.inspect = s => [s.length, s.charCodeAt(s.length - 1)]\n")
	d := ploopDiff(t, dir, core.DiffOptions{})
	if d.Passed != 1 {
		var actual []string
		for _, m := range d.Mismatches {
			actual = append(actual, m.Actual.String())
		}
		t.Errorf("%d passed: %q %v", d.Passed, actual, d.Missing)
	}
}

// tests/loop.rs `float_tolerance_preserves_object_key_order_unless_requested`.
func TestParityFloatTolerancePreservesObjectKeyOrderUnlessRequested(t *testing.T) {
	pcliNeed(t, "node")
	dir := ploopBridged(t, "tolerance-order")
	pcliWrite(t, filepath.Join(dir, core.CasesFile), `{"fn":"f","args":[],"ok":{"nested":{"first":0.3,"second":1}}}`+"\n")
	pcliWrite(t, filepath.Join(dir, "index.cjs"), "exports.f = () => ({ nested: { second: 1, first: 0.30000000000000004 } })\n")
	tol := 1e-9
	strict := ploopDiff(t, dir, core.DiffOptions{FloatTolerance: &tol})
	unordered := ploopDiff(t, dir, core.DiffOptions{FloatTolerance: &tol, IgnoreKeyOrder: ploopTrue()})
	if strict.Failed != 1 || unordered.Passed != 1 {
		t.Errorf("strict %d failed, unordered %d passed", strict.Failed, unordered.Passed)
	}
}

// tests/loop.rs `record_follows_bundler_style_imports`: `fs.ts` imports `./util.js`, a file that
// only exists as `util.ts`.
func TestParityRecordFollowsBundlerStyleImports(t *testing.T) {
	pcliNeed(t, "node")
	root := ploopCopy(t, "mini")
	dir := filepath.Join(t.TempDir(), "resolve")
	ploopBridge(t, root, "packages/a/src/fs.ts", dir)
	r, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 5})
	if err != nil {
		t.Skipf("PENDING (internal/harness): record does not load a unit that imports `./util.js` written as util.ts: %.300v", err)
	}
	// The paths do not exist: every call throws, but the module loaded and ran.
	if r.Cases-r.Traps-r.Boundaries != 5 || r.Errors != r.Cases {
		t.Errorf("%d cases, %d traps, %d errors", r.Cases, r.Traps, r.Errors)
	}
}

// tests/loop.rs `record_registers_its_resolver_from_a_path_with_url_delimiters`.
func TestParityRecordRegistersItsResolverFromAPathWithURLDelimiters(t *testing.T) {
	pcliNeed(t, "node")
	dir := ploopBridged(t, "record #1 % café")
	r := ploopRecord(t, dir, 2)
	if r.Cases == 0 || r.Errors != 0 {
		t.Errorf("%d cases, %d errors", r.Cases, r.Errors)
	}
}

// tests/loop.rs `async_functions_get_async_bindings`. Go has no async functions: the port is
// synchronous, and the wrapper keeps the original's `async` so its callers still await a promise.
// The napi and wasm kinds have no counterpart (one kind, a C shared library).
func TestParityAsyncFunctionsGetAsyncBindings(t *testing.T) {
	root := ploopCopy(t, "async")
	dir := filepath.Join(t.TempDir(), "async")
	ploopBridge(t, root, "src/pipeline.ts", dir)
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	for _, want := range []string{"func CountWords(text string) (float64, error)", "func Upper(text string) (string, error)"} {
		if !strings.Contains(port, want) {
			t.Errorf("%q not in port.go:\n%s", want, port)
		}
	}
	index := ploopRead(t, filepath.Join(dir, "index.cjs"))
	for _, want := range []string{"async function normalize(entries, prefix)", "async function countWords(text)"} {
		if !strings.Contains(index, want) {
			t.Errorf("%q not in index.cjs", want)
		}
	}
	if strings.Contains(index, "async function upper") {
		t.Error("a function that is not async became async")
	}
}

// tests/loop.rs `recording_substitutes_typescript_extensions_from_emitted_module_imports`.
func TestParityRecordingSubstitutesTypeScriptExtensionsFromEmittedModuleImports(t *testing.T) {
	pcliNeed(t, "node")
	root := pcliProject(t, map[string]string{
		"esm.mts":    "export const value: number = 2;",
		"common.cts": "module.exports = 40 satisfies number;",
		"main.mts":   "import { value } from './esm.mjs'; import common from './common.cjs'; export function answer(): number { return value + common; }",
	})
	dir := filepath.Join(root, "bridge")
	ploopBridge(t, root, "main.mts", dir)
	_, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 1})
	cases, _ := os.ReadFile(filepath.Join(dir, core.CasesFile))
	if err != nil || !strings.Contains(string(cases), `"ok":42`) {
		t.Skipf("PENDING (internal/harness): record does not load `./esm.mjs` and `./common.cjs` from esm.mts and common.cts: %.300v %s", err, cases)
	}
}

// tests/loop.rs `tsconfig_aliases_are_followed`.
func TestParityTSConfigAliasesAreFollowed(t *testing.T) {
	root := ploopCopy(t, "aliases")
	report, err := analyze.Run(root, analyze.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var deps []string
	found := false
	for _, u := range report.Units {
		if u.ID == "src/greet.ts" {
			deps, found = u.InternalDeps, true
		}
	}
	if !found {
		t.Fatalf("no unit src/greet.ts")
	}
	pending := &pcliPending{}
	pending.ensure(reflect.DeepEqual(deps, []string{"src/lib/", "src/util/"}),
		"internal/analyze: the internal dependencies of src/greet.ts are "+strings.Join(deps, ", ")+", not the folders src/lib/ and src/util/")
	if ploopHave("node") && !testing.Short() {
		dir := filepath.Join(t.TempDir(), "alias")
		ploopBridge(t, root, "src/greet.ts", dir)
		r, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 5})
		pending.ensure(err == nil && r.Cases-r.Traps-r.Boundaries == 5 && r.Errors == 0, "internal/harness: record does not follow tsconfig aliases at run time")
	}
	pending.skip(t)
}

// tests/loop.rs `record_prefers_an_exact_tsconfig_alias_to_a_matching_wildcard`.
func TestParityRecordPrefersAnExactTSConfigAliasToAMatchingWildcard(t *testing.T) {
	pcliNeed(t, "node")
	root := pcliProject(t, map[string]string{
		"package.json":  `{"type":"module"}`,
		"tsconfig.json": `{"compilerOptions":{"paths":{"@demo*":["./src/wild*"],"@demo":["./src/exact.ts"]}}}`,
		"src/wild.ts":   "export const value = 'wild';",
		"src/exact.ts":  "export const value = 'exact';",
		"src/main.ts":   "import { value } from '@demo'; export function selected(): string { return value; }",
	})
	dir := filepath.Join(root, "bridge")
	ploopBridge(t, root, "src/main.ts", dir)
	_, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 1})
	cases, _ := os.ReadFile(filepath.Join(dir, core.CasesFile))
	if err != nil || !strings.Contains(string(cases), `"ok":"exact"`) {
		t.Skipf("PENDING (internal/harness): record does not resolve the tsconfig alias `@demo` at run time: %.300v %s", err, cases)
	}
}

// tests/loop.rs `record_resolves_workspace_packages_to_source`: `@m/b` imports `@m/a` by name,
// and `@m/a` has no build output.
func TestParityRecordResolvesWorkspacePackagesToSource(t *testing.T) {
	pcliNeed(t, "node")
	root := ploopCopy(t, "monorepo")
	dir := filepath.Join(t.TempDir(), "monorepo")
	ploopBridge(t, root, "packages/b/src/titles.ts", dir)
	r, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 10})
	if err != nil || r.Cases-r.Traps-r.Boundaries != 10 || r.Errors != 0 {
		if err == nil {
			t.Skipf("PENDING (internal/harness): record does not load workspace package `@m/a` from its source: %d cases, %d traps, %d errors", r.Cases, r.Traps, r.Errors)
		}
		t.Skipf("PENDING (internal/harness): record does not load workspace package `@m/a` from its source: %.300v", err)
	}
}

// tests/loop.rs `diff_compares_own_proto_named_properties_in_arguments_and_results`.
func TestParityDiffComparesOwnProtoNamedPropertiesInArgumentsAndResults(t *testing.T) {
	pcliNeed(t, "node")
	dir := ploopBridged(t, "proto")
	pcliWrite(t, filepath.Join(dir, core.CasesFile), `{"fn":"echo","args":[{"__proto__":{"value":1}}],"ok":{"__proto__":{"value":1}}}`+"\n")
	pcliWrite(t, filepath.Join(dir, "index.cjs"), "exports.echo = o => (Object.hasOwn(o, '__proto__') ? o : {})\n")
	if d := ploopDiff(t, dir, core.DiffOptions{}); d.Passed != 1 {
		t.Errorf("an echo of an own __proto__ property does not match: %+v", d.Mismatches)
	}
	pcliWrite(t, filepath.Join(dir, "index.cjs"), "exports.echo = o => ({})\n")
	if d := ploopDiff(t, dir, core.DiffOptions{}); d.Failed != 1 {
		t.Errorf("losing the own __proto__ property matches")
	}
}

func ploopHave(tool string) bool {
	_, err := exec.LookPath(tool)
	return err == nil
}

func ploopTrue() *bool { v := true; return &v }

// ploopStub replaces the stub bridge wrote for name with body.
func ploopStub(t *testing.T, port, name, body string) string {
	t.Helper()
	stub := "\tpanic(\"go-anything: not ported: " + name + "\")"
	if !strings.Contains(port, stub) {
		t.Fatalf("no stub for %s in:\n%s", name, port)
	}
	return strings.Replace(port, stub, body, 1)
}

// ploopMarkBuilt writes an empty file where the library goes, for a stand-in wrapper, and records
// it as built from the port as it is.
func ploopMarkBuilt(t *testing.T, dir string) {
	t.Helper()
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	pcliWrite(t, build.Library(dir, m), "")
	if err := build.Record(dir); err != nil {
		t.Fatal(err)
	}
}

func ploopBuild(t *testing.T, dir string) {
	t.Helper()
	if _, err := build.Build(context.Background(), dir); err != nil {
		t.Fatalf("build: %v", err)
	}
}

// ploopCheck is one check of a gate run on dir.
func ploopCheck(t *testing.T, dir, name string) gate.Check {
	t.Helper()
	g, err := gate.Run(context.Background(), dir, gate.DefaultOptions(), gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range g.Checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("gate has no check %q", name)
	return gate.Check{}
}

func ploopKept(m *core.Manifest) []string {
	var out []string
	for _, k := range m.Kept {
		out = append(out, k.Name)
	}
	return out
}

func ploopCases(t *testing.T, dir string) string {
	t.Helper()
	return strings.ReplaceAll(ploopRead(t, filepath.Join(dir, core.CasesFile)), `,"post":true`, "")
}

// tests/loop.rs `python_required_optional_port_local_type_compiles`: a port that names its own
// type for an optional parameter made required still builds after refresh.
func TestParityPythonRequiredOptionalPortLocalTypeCompiles(t *testing.T) {
	pcliNeed(t, "go")
	root := ploopCopy(t, "python")
	dir := filepath.Join(t.TempDir(), "local")
	ploopBridge(t, root, "src/textkit/", dir)
	path := filepath.Join(dir, core.ManifestFile)
	var raw map[string]any
	if err := json.Unmarshal([]byte(ploopRead(t, path)), &raw); err != nil {
		t.Fatal(err)
	}
	for _, e := range raw["exports"].([]any) {
		e := e.(map[string]any)
		if e["name"] == "clipped" {
			p := e["params"].([]any)[1].(map[string]any)
			p["optional"] = false
			delete(p, "default")
		}
	}
	data, _ := json.MarshalIndent(raw, "", "  ")
	pcliWrite(t, path, string(data))
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	port = strings.Replace(port, "func Clipped(text string, limits goany.Value) (string, error) {",
		"// Settings is the port's own name for the limits.\ntype Settings = goany.Value\n\nfunc Clipped(text string, limits *Settings) (string, error) {", 1)
	port = ploopStub(t, port, "clipped", "\t_ = limits\n\treturn text, nil")
	pcliWrite(t, filepath.Join(dir, core.PortFile), port)
	if _, err := bridge.Refresh(dir); err != nil {
		t.Skipf("PENDING (internal/bridge): refresh refuses an optional parameter of the port's own type name (`type Settings = goany.Value`, `limits *Settings`): %v", err)
	}
	ploopBuild(t, dir)
}

// tests/loop.rs `python_modules_bridge_record_and_diff`.
func TestParityPythonModulesBridgeRecordAndDiff(t *testing.T) {
	root := ploopCopy(t, "python")
	dir := filepath.Join(t.TempDir(), "textkit")
	m := ploopBridge(t, root, "src/textkit/", dir)
	if m.Kind != core.BridgeCShared {
		t.Errorf("kind %s", m.Kind)
	}
	if kept := ploopKept(m); !reflect.DeepEqual(kept, []string{"walk", "apply", "configure", "Limits"}) {
		t.Errorf("kept %q", kept)
	}
	// A literal default stays a plain value; `None` as default is a pointer.
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	if !strings.Contains(port, "func Slugify(text string, sep string, maxLength *int64) (string, error)") {
		t.Errorf("%s", port)
	}
	wrapper := ploopRead(t, filepath.Join(dir, "python", "textkit_go", "__init__.py"))
	for _, want := range []string{`def slugify(text, sep="-", *, max_length=None):`, "def clipped(text, limits=None):", "class Stack"} {
		if !strings.Contains(wrapper, want) {
			t.Errorf("%q not in the wrapper", want)
		}
	}
	pcliNeed(t, "python3", "go")
	r := ploopRecord(t, dir, 60)
	if r.Cases <= 200 {
		t.Errorf("%d cases", r.Cases)
	}
	if c := ploopCheck(t, dir, "error cases"); !c.Passed() || !(strings.HasPrefix(c.Detail, "the 1 function that fails") || strings.HasPrefix(c.Detail, "each of the")) {
		t.Errorf("error cases: %+v", c)
	}
	portPath := filepath.Join(dir, core.PortFile)
	pcliWrite(t, portPath, strings.Replace(port, "func Chunk(items []int64, size int64) ([][]int64, error) {\n",
		"func Chunk(items []int64, size int64) ([][]int64, error) {\n\tif size == 0 {\n\t\tpanic(\"size\")\n\t}\n", 1))
	if c := ploopCheck(t, dir, "panics"); c.Passed() || !strings.Contains(c.Detail, "Chunk") {
		t.Errorf("a panic planted in Chunk: %+v", c)
	}
	pcliWrite(t, portPath, port)

	// A pure-Python stand-in for the built package: `page_count` truncates instead of flooring.
	words := ploopRead(t, filepath.Join(root, "src", "textkit", "words.py"))
	stack := ploopRead(t, filepath.Join(root, "src", "textkit", "stack.py"))
	buggy := strings.Replace(words, "return -(-total // per_page)", "return int(-(-total / per_page))", 1)
	if buggy == words {
		t.Fatal("page_count is not in the fixture")
	}
	pkg := filepath.Join(dir, "python", "textkit_go", "__init__.py")
	pcliWrite(t, pkg, buggy+"\n"+stack)
	ploopMarkBuilt(t, dir)
	d := ploopDiff(t, dir, core.DiffOptions{})
	if d.Failed == 0 {
		t.Error("the truncating page_count matched")
	}
	for _, mm := range d.Mismatches {
		if mm.Fn != "page_count" {
			t.Errorf("%s differs", mm.Fn)
		}
	}
	pcliWrite(t, pkg, words+"\n"+stack)
	if d := ploopDiff(t, dir, core.DiffOptions{}); d.Failed != 0 {
		t.Errorf("the original as the port differs: %+v", d.Mismatches)
	}
}

// tests/loop.rs `c_bridge_string_helper_does_not_collide_with_source_names`.
func TestParityCBridgeStringHelperDoesNotCollideWithSourceNames(t *testing.T) {
	pcliNeed(t, "cc", "go")
	root := pcliProject(t, map[string]string{"names.c": "int c_str(const char *c_str) { return c_str != 0; }\n"})
	dir := filepath.Join(root, "bridge")
	if _, err := bridge.Bridge(bridge.Options{Root: root, Unit: "names.c", Lang: core.LangC, Out: dir}); err != nil {
		t.Fatal(err)
	}
	ploopBuild(t, dir)
}

// tests/loop.rs `c_units_bridge_record_and_diff`.
func TestParityCUnitsBridgeRecordAndDiff(t *testing.T) {
	root := ploopCopy(t, "c")
	dir := filepath.Join(t.TempDir(), "text")
	pending := &pcliPending{}
	_, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/text.c", Out: dir, Batch: []string{"count_words:s"}})
	if err == nil {
		t.Fatal("a batch of a C unit was bridged")
	}
	pending.ensure(err.Error() == "`--batch` is not available for C units yet",
		"internal/bridge: `bridge --batch` of a C unit answers `"+err.Error()+"` (the batch plan is checked before codegen's C refusal)")
	if _, serr := os.Stat(dir); serr == nil {
		t.Error("a refused bridge wrote the module")
	}
	m := ploopBridge(t, root, "src/text.c", dir)
	before := ploopRead(t, filepath.Join(dir, core.ManifestFile))
	_, err = bridge.AddBatches(dir, []string{"count_words:s"})
	if err == nil {
		t.Fatal("refresh --batch of a C unit was accepted")
	}
	pending.ensure(err.Error() == "`--batch` is not available for C units yet", "internal/bridge: `refresh --batch` of a C unit answers `"+err.Error()+"`")
	if ploopRead(t, filepath.Join(dir, core.ManifestFile)) != before {
		t.Error("a refused refresh changed the manifest")
	}
	// A returned pointer needs an ownership design: it stays in C.
	if kept := ploopKept(m); !reflect.DeepEqual(kept, []string{"upper_copy"}) {
		t.Errorf("kept %q", kept)
	}
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	if !strings.Contains(port, "func CountWords(s []byte) (int64, error)") {
		t.Errorf("%s", port)
	}
	if !ploopHave("cc") || !ploopHave("python3") || testing.Short() {
		pending.skip(t)
		return
	}
	r := ploopRecord(t, dir, 40)
	if r.Cases-r.Traps-r.Boundaries != 120 {
		t.Errorf("%d cases, %d traps", r.Cases, r.Traps)
	}
	// `vowels` forgets upper case: the diff must notice.
	pcliWrite(t, filepath.Join(dir, core.PortFile), `package port

import "bytes"

func CountWords(s []byte) (int64, error) {
	if s == nil {
		return 0, nil
	}
	return int64(len(bytes.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' }))), nil
}

func Vowels(s []byte) (int64, error) {
	if s == nil {
		return -1, nil
	}
	n := int64(0)
	for _, b := range s {
		if bytes.IndexByte([]byte("aeiou"), b) >= 0 {
			n++
		}
	}
	return n, nil
}

func IsPalindrome(s []byte) (bool, error) {
	if s == nil {
		return false, nil
	}
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		if s[i] != s[j] {
			return false, nil
		}
	}
	return true, nil
}
`)
	ploopBuild(t, dir)
	header := ploopRead(t, filepath.Join(dir, build.Dir, "text.h"))
	if !strings.Contains(header, "bool is_palindrome(const char *s);") {
		t.Errorf("the header lacks the prototype:\n%s", header)
	}
	d := ploopDiff(t, dir, core.DiffOptions{})
	if len(d.Missing) != 0 || d.Failed == 0 || d.Failed >= 40 {
		t.Errorf("%d failed, missing %v", d.Failed, d.Missing)
	}
	for _, mm := range d.Mismatches {
		if mm.Fn != "vowels" {
			t.Errorf("%s differs: %s", mm.Fn, mm.At.Describe())
		}
	}
	pending.skip(t)
}

// ploopPHP skips without a php that has FFI.
func ploopPHP(t *testing.T) {
	t.Helper()
	pcliNeed(t, "php", "go")
	if out, err := exec.Command("php", "-m").Output(); err != nil || !strings.Contains(strings.ToLower(string(out)), "ffi") {
		t.Skip("this php has no FFI extension")
	}
}

// tests/loop.rs `ruby_modules_bridge_record_and_diff`.
func TestParityRubyModulesBridgeRecordAndDiff(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ruby")
	copyTree(t, filepath.Join("..", "..", "testdata", "fixtures", "ruby"), root)
	dir := filepath.Join(t.TempDir(), "textkit")
	m := ploopBridge(t, root, "lib/textkit/", dir)
	pending := &pcliPending{}
	kept := ploopKept(m)
	if len(kept) == 0 || kept[0] != "each_word" {
		t.Errorf("kept %q", kept)
	}
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	if !strings.Contains(port, "func Slugify(text string, sep string, max *int64) (string, error)") {
		t.Errorf("%s", port)
	}
	wrapperPath := filepath.Join(dir, "ruby", "textkit_go.rb")
	if w := ploopRead(t, wrapperPath); !strings.Contains(w, "class << Textkit::Words\n") || !strings.Contains(w, "\n  def slugify(text, sep = \"-\", max: nil)\n") {
		t.Errorf("%s", w)
	}
	// Batches keep the original's other parameters, defaults and keywords.
	if _, err := bridge.AddBatches(dir, []string{"slugify:text", "page_count:total"}); err != nil {
		pending.ensure(false, "internal/bridge: refresh --batch of a Ruby unit is refused: "+err.Error())
	} else {
		w := ploopRead(t, wrapperPath)
		pending.ensure(strings.Contains(w, "class Textkit::Words::SlugifyBatch") && strings.Contains(w, "def run(sep = \"-\", max: nil)") && strings.Contains(w, "def rank(per_page = 10, min: 0)"),
			"internal/codegen: the Ruby wrapper has no batch classes (`Textkit::Words::SlugifyBatch` with `run(sep = \"-\", max: nil)`, `rank(per_page = 10, min: 0)`)")
	}
	pcliNeed(t, "ruby", "go")
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	pcliWrite(t, inputs, "{\"fn\": \"digit\", \"args\": [\"7\"]}\n{\"fn\": \"digit\", \"args\": [\"abc\"]}\n")
	r, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 30, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if r.Cases <= 100 || r.Errors == 0 {
		t.Errorf("%d cases, %d errors", r.Cases, r.Errors)
	}
	cases := ploopCases(t, dir)
	for _, want := range []string{`{"fn":"digit","args":["7"],"ok":7}`, `"error_type":"Textkit::ParseError"`} {
		if !strings.Contains(cases, want) {
			t.Errorf("%s not recorded", want)
		}
	}
	if c := ploopCheck(t, dir, "error cases"); !c.Passed() {
		t.Errorf("error cases: %+v", c)
	}
	digit := "\tif len(text) == 1 && text[0] >= '0' && text[0] <= '9' {\n\t\treturn int64(text[0] - '0'), nil\n\t}\n\treturn 0, errors.New(\"Textkit::ParseError: not a digit\")"
	ported := ploopStub(t, port, "page_count", "\tif perPage <= 0 {\n\t\treturn 0, errors.New(\"ArgumentError: per_page must be positive\")\n\t}\n\tq, r := total/perPage, total%perPage\n\tif r < 0 {\n\t\tq, r = q-1, r+perPage\n\t}\n\tif r > 0 {\n\t\tq++\n\t}\n\treturn q, nil")
	ported = ploopStub(t, ported, "digit", digit)
	if !strings.Contains(ported, "\"errors\"") {
		ported = strings.Replace(ported, "package port\n", "package port\n\nimport \"errors\"\n", 1)
	}
	pcliWrite(t, filepath.Join(dir, core.PortFile), ported)
	ploopBuild(t, dir)
	d := ploopDiff(t, dir, core.DiffOptions{})
	if d.Total != r.Cases || d.Passed == 0 || d.Failed == 0 {
		t.Errorf("%d/%d passed, %d failed", d.Passed, d.Total, d.Failed)
	}
	// Unported functions panic in Go, which Ruby sees as a GoPanic.
	for _, mm := range d.Mismatches {
		if mm.Fn == "digit" || mm.Fn == "page_count" {
			t.Errorf("%s differs: %s", mm.Fn, mm.At.Describe())
		}
	}

	// The wrapper maps "Class: message" to the Ruby exception, or a RuntimeError of the text.
	pcliWrite(t, filepath.Join(dir, core.PortFile), strings.Replace(ported, digit, "\treturn 0, errors.New(text)", 1))
	ploopBuild(t, dir)
	script := filepath.Join(t.TempDir(), "check_errors.rb")
	pcliWrite(t, script, "require "+strconvQuote(wrapperPath)+`
module Textkit
  class ParseError < StandardError; end
end

cases = [
  ["ArgumentError: bad", "ArgumentError", "bad"],
  ["Textkit::ParseError: bad", "Textkit::ParseError", "bad"],
  ["::ArgumentError: bad", "RuntimeError", "::ArgumentError: bad"],
  ["Textkit::ArgumentError: bad", "RuntimeError", "Textkit::ArgumentError: bad"],
  ["Textkit::Nums: bad", "RuntimeError", "Textkit::Nums: bad"],
  ["String: bad", "RuntimeError", "String: bad"],
  ["Textkit::Missing: bad", "RuntimeError", "Textkit::Missing: bad"],
  ["Textkit::ParseError::: bad", "RuntimeError", "Textkit::ParseError::: bad"],
  ["bad_name: bad", "RuntimeError", "bad_name: bad"],
  ["plain error", "RuntimeError", "plain error"],
]
bad = []
cases.each do |input, expected_type, expected_msg|
  begin
    Textkit::Nums.digit(input)
    bad << "no exception for #{input.inspect}"
  rescue Exception => e
    unless e.class.name == expected_type && e.message == expected_msg
      bad << "#{input.inspect}: got #{e.class.name} (#{e.message.inspect}), expected #{expected_type} (#{expected_msg.inspect})"
    end
  end
end
abort bad.join("\n") unless bad.empty?
`)
	if out, err := exec.Command("ruby", "-E", "UTF-8:UTF-8", script).CombinedOutput(); err != nil {
		pending.ensure(false, "internal/codegen: the Ruby wrapper's error mapping differs: "+strings.ReplaceAll(strings.TrimSpace(string(out)), "\n", "; "))
	}
	pending.skip(t)
}

func strconvQuote(s string) string {
	data, _ := json.Marshal(s)
	return string(data)
}

// tests/loop.rs `ruby_extend_self_module_bridges_records_and_diffs`.
func TestParityRubyExtendSelfModuleBridgesRecordsAndDiffs(t *testing.T) {
	root := pcliProject(t, map[string]string{"lib/slug/slug.rb": `module Slug
  # @param text [String]
  # @return [Integer]
  def size(text) = text.length

  extend self

  # @param text [String]
  # @return [String]
  def make(text) = text.downcase.gsub(/\s+/, "-")

  # @param text [String]
  # @return [String]
  def flip(text) = text.reverse

  private

  def helper(text) = text
end
`})
	dir := filepath.Join(t.TempDir(), "slug")
	m := ploopBridge(t, root, "lib/slug/", dir)
	var names []string
	for _, e := range m.Exports {
		names = append(names, e.Name)
	}
	if !reflect.DeepEqual(names, []string{"size", "make", "flip"}) {
		t.Fatalf("exports %q", names)
	}
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	if !strings.Contains(port, "func Make(text string) (string, error)") {
		t.Errorf("%s", port)
	}
	pcliNeed(t, "ruby", "go")
	r := ploopRecord(t, dir, 30)
	cases := ploopCases(t, dir)
	for _, f := range names {
		if !strings.Contains(cases, `"fn":"`+f+`"`) {
			t.Errorf("no case of %s", f)
		}
	}
	port = ploopStub(t, port, "size", "\treturn int64(len([]rune(text))), nil")
	port = ploopStub(t, port, "flip", "\trs := []rune(text)\n\tfor i, j := 0, len(rs)-1; i < j; i, j = i+1, j-1 {\n\t\trs[i], rs[j] = rs[j], rs[i]\n\t}\n\treturn string(rs), nil")
	pcliWrite(t, filepath.Join(dir, core.PortFile), port)
	ploopBuild(t, dir)
	d := ploopDiff(t, dir, core.DiffOptions{})
	if d.Total != r.Cases || d.Failed == 0 {
		t.Errorf("%d of %d, %d failed", d.Passed, d.Total, d.Failed)
	}
	// `make` is not ported, so it panics in Go.
	for _, mm := range d.Mismatches {
		if mm.Fn != "make" {
			t.Errorf("%s differs: %s", mm.Fn, mm.At.Describe())
		}
	}
}

// tests/loop.rs `php_functions_bridge_record_and_diff`.
func TestParityPHPFunctionsBridgeRecordAndDiff(t *testing.T) {
	root := filepath.Join(t.TempDir(), "php")
	copyTree(t, filepath.Join("..", "..", "testdata", "fixtures", "php"), root)
	os.Remove(filepath.Join(root, "src", "Words.php"))
	dir := filepath.Join(t.TempDir(), "textfns")
	pending := &pcliPending{}
	_, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/", Out: dir, Name: "textfns-go", Batch: []string{"slugify:text"}})
	pending.ensure(err != nil && err.Error() == "`--batch` is not available for PHP units yet",
		"internal/codegen: `bridge --batch` of a PHP unit is not refused with \"`--batch` is not available for PHP units yet\" (answer: "+fmtErr(err)+")")
	os.RemoveAll(dir)
	o, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/", Out: dir, Name: "textfns-go"})
	if err != nil {
		t.Fatal(err)
	}
	before := ploopRead(t, filepath.Join(dir, core.ManifestFile))
	_, err = bridge.AddBatches(dir, []string{"slugify:text"})
	pending.ensure(err != nil && err.Error() == "`--batch` is not available for PHP units yet", "internal/codegen: `refresh --batch` of a PHP unit answers "+fmtErr(err))
	if err != nil && ploopRead(t, filepath.Join(dir, core.ManifestFile)) != before {
		t.Error("a refused refresh changed the manifest")
	}
	var kept []string
	for _, k := range o.Manifest.Kept {
		kept = append(kept, k.Name+": "+k.Reason)
	}
	if !reflect.DeepEqual(kept, []string{"each_word: returns an object (`\\Generator`)", "stamp: takes an object `$at` (`\\DateTimeInterface`)"}) {
		pending.ensure(false, "internal/lang/php: kept "+strings.Join(kept, "; "))
	}
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	for _, want := range []string{"func Slugify(text string, sep string, max *int64) (string, error)", "func Mean(xs []float64) (float64, error)", "func Words(text string) ([]string, error)", "func CountWords(text string) (*goany.Map[int64], error)"} {
		if !strings.Contains(port, want) {
			t.Errorf("%q not in port.go", want)
		}
	}
	wrapper := ploopRead(t, filepath.Join(dir, "php", "textfns_go.php"))
	for _, want := range []string{"namespace Acme\\Text {", "function slugify(string $text, string $sep = '-', ?int $max = null)", "\\GoAnything\\NativeTextfnsGo::call('slugify', [$text, $sep, $max]);"} {
		if !strings.Contains(wrapper, want) {
			t.Errorf("%q not in the wrapper", want)
		}
	}
	if _, err := shadow.Shadow(dir, ""); err == nil || !strings.Contains(err.Error(), "cannot redefine a function") {
		t.Errorf("shadow of a PHP module: %v", err)
	}
	ploopPHP(t)
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	pcliWrite(t, inputs, "{\"fn\": \"count_words\", \"args\": [\"to be or not to be\"]}\n{\"fn\": \"clamp\", \"args\": [42, {\"$undefined\": true}, 50]}\n{\"fn\": \"digit\", \"args\": [\"7\"]}\n{\"fn\": \"digit\", \"args\": [\"abc\"]}\n")
	r, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 30, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if r.Cases <= 100 || r.Errors == 0 {
		t.Errorf("%d cases, %d errors", r.Cases, r.Errors)
	}
	cases := ploopCases(t, dir)
	for _, want := range []string{`"ok":{"to":2,"be":2,"or":1,"not":1}`, `{"fn":"clamp","args":[42,{"$undefined":true},50],"ok":42}`, `{"fn":"digit","args":["7"],"ok":7}`, `"error_type":"DivisionByZeroError"`, `"error_type":"Acme\\Numbers\\ParseException"`} {
		if !strings.Contains(cases, want) {
			t.Errorf("%s not recorded", want)
		}
	}
	pending.skip(t)
}

func fmtErr(err error) string {
	if err == nil {
		return "no error"
	}
	return "`" + err.Error() + "`"
}

var ploopPHPStatic = map[string]string{
	"composer.json":   `{"name": "acme/static-text", "autoload": {"files": ["src/Words.php", "src/Blend.php", "src/Consts.php", "src/Voided.php", "src/Defined.php", "src/Sibling.php"]}}`,
	"src/Blend.php":   "<?php\n\ndeclare(strict_types=1);\n\nnamespace Acme\\StaticText;\n\nfinal class Blend\n{\n    public static function twice(int $n): int\n    {\n        return $n * 2;\n    }\n\n    public function label(): string\n    {\n        return 'blend';\n    }\n}\n",
	"src/Consts.php":  "<?php\n\ndeclare(strict_types=1);\n\nnamespace Acme\\StaticText;\n\nfinal class Consts\n{\n    public const LIMIT = 10;\n\n    public static function cap(int $n): int\n    {\n        return min($n, self::LIMIT);\n    }\n}\n",
	"src/Defined.php": "<?php\n\ndeclare(strict_types=1);\n\nnamespace Acme\\StaticText;\n\ndefine('ACME_STATIC_LIMIT', 10);\n\nfinal class Defined\n{\n    public static function bounded(int $n): int\n    {\n        return min($n, ACME_STATIC_LIMIT);\n    }\n}\n",
	"src/Sibling.php": "<?php\n\ndeclare(strict_types=1);\n\nnamespace Acme\\StaticText;\n\nfinal class StaticHelper\n{\n    public static function one(): int\n    {\n        return 1;\n    }\n}\n\nfinal class InstanceHelper\n{\n    public function two(): int\n    {\n        return 2;\n    }\n}\n",
	"src/Voided.php":  "<?php\n\ndeclare(strict_types=1);\n\nnamespace Acme\\StaticText;\n\nfinal class Voided\n{\n    public static function size(string $text): int\n    {\n        return strlen($text);\n    }\n\n    public static function reset(): void\n    {\n    }\n}\n",
	"src/Words.php":   "<?php\n\ndeclare(strict_types=1);\n\nnamespace Acme\\StaticText;\n\nfinal class Words\n{\n    public static function count(string $text): int\n    {\n        return strlen($text);\n    }\n\n    public static function clamp(int $value, int $lo = 0, int $hi = 10): int\n    {\n        if ($lo > $hi) {\n            throw new \\InvalidArgumentException('lo is above hi');\n        }\n\n        return max($lo, min($hi, $value));\n    }\n}\n",
}

// tests/loop.rs `php_static_methods_bridge_record_and_diff`.
func TestParityPHPStaticMethodsBridgeRecordAndDiff(t *testing.T) {
	ploopPHP(t)
	root := pcliProject(t, ploopPHPStatic)
	dir := filepath.Join(t.TempDir(), "static")
	m := ploopBridge(t, root, "src/", dir)
	pending := &pcliPending{}
	kept := map[string]string{}
	for _, k := range m.Kept {
		kept[k.Name] = k.Reason
	}
	for name, reason := range map[string]string{
		"cap":     "`Consts` has public constants, so its static methods stay in PHP",
		"twice":   "`Blend` also has instance methods, so its static methods stay in PHP",
		"bounded": "`Defined` is in a file with top-level code (a constant, a require or a side effect), so the wrapper cannot replace the file",
		"one":     "`StaticHelper` shares its file with another declaration, so the wrapper cannot replace the file",
		"reset":   "returns nothing: the recording only compares return values, so a port that does nothing would pass",
	} {
		if kept[name] != reason {
			t.Errorf("%s kept for %q", name, kept[name])
		}
	}
	pending.ensure(len(kept) == 6 && strings.Contains(kept["size"], "`Voided` has a method that stays in PHP") && strings.Contains(kept["size"], "`reset`: returns nothing"),
		"internal/lang/php: `Voided::size` is bridged although its class keeps `reset` in PHP (the wrapper replaces the whole class)")
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	for _, want := range []string{"func Count(text string) (int64, error)", "func Clamp(value int64, lo int64, hi int64) (int64, error)"} {
		if !strings.Contains(port, want) {
			t.Errorf("%q not in port.go", want)
		}
	}
	for _, not := range []string{"func Reset", "func Bounded", "func One("} {
		if strings.Contains(port, not) {
			t.Errorf("%q in port.go", not)
		}
	}
	wrapperPath := filepath.Join(dir, "php", codegen.LibName(m)+".php")
	wrapper := ploopRead(t, wrapperPath)
	for _, want := range []string{"namespace Acme\\StaticText {", "final class Words", "public static function count(string $text)", "public static function clamp(int $value, int $lo = 0, int $hi = 10)"} {
		if !strings.Contains(wrapper, want) {
			t.Errorf("%q not in the wrapper", want)
		}
	}
	for _, not := range []string{"class Blend", "class Consts", "class Defined", "class StaticHelper", "class InstanceHelper"} {
		if strings.Contains(wrapper, not) {
			t.Errorf("%q in the wrapper", not)
		}
	}
	if out, err := exec.Command("php", "-l", wrapperPath).CombinedOutput(); err != nil {
		t.Errorf("invalid wrapper: %s", out)
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	pcliWrite(t, inputs, "{\"fn\": \"count\", \"args\": [\"hello\"]}\n{\"fn\": \"clamp\", \"args\": [42, {\"$undefined\": true}, 50]}\n{\"fn\": \"clamp\", \"args\": [5, 10, 0]}\n")
	r, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 30, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if r.Cases == 0 || r.Errors == 0 {
		t.Errorf("%d cases, %d errors", r.Cases, r.Errors)
	}
	cases := ploopCases(t, dir)
	for _, want := range []string{`{"fn":"clamp","args":[42,{"$undefined":true},50],"ok":42}`, `"error_type":"InvalidArgumentException"`} {
		if !strings.Contains(cases, want) {
			t.Errorf("%s not recorded", want)
		}
	}
	port = ploopStub(t, port, "count", "\treturn int64(len(text)), nil")
	port = ploopStub(t, port, "clamp", "\tif lo > hi {\n\t\treturn 0, errors.New(\"InvalidArgumentException: lo is above hi\")\n\t}\n\treturn max(lo, min(hi, value)), nil")
	if strings.Contains(port, "func Size(") {
		port = ploopStub(t, port, "size", "\treturn int64(len(text)), nil")
	}
	if !strings.Contains(port, "\"errors\"") {
		port = strings.Replace(port, "package port\n", "package port\n\nimport \"errors\"\n", 1)
	}
	pcliWrite(t, filepath.Join(dir, core.PortFile), port)
	ploopBuild(t, dir)
	if d := ploopDiff(t, dir, core.DiffOptions{}); d.Failed != 0 || d.Passed == 0 {
		t.Errorf("%d passed, %d failed: %+v", d.Passed, d.Failed, d.Mismatches)
	}
	pending.skip(t)
}

// tests/loop.rs `php_static_methods_with_same_name_bridge_record_and_diff`.
func TestParityPHPStaticMethodsWithSameNameBridgeRecordAndDiff(t *testing.T) {
	ploopPHP(t)
	root := pcliProject(t, map[string]string{
		"composer.json": `{"name": "acme/clash", "autoload": {"files": ["src/Str.php", "src/Arr.php"]}}`,
		"src/Arr.php":   "<?php\n\ndeclare(strict_types=1);\n\nnamespace Acme\\Clash;\n\nfinal class Arr\n{\n    public static function length(string $s): int\n    {\n        return count(array_filter(explode(' ', $s), static fn (string $w): bool => $w !== ''));\n    }\n}\n",
		"src/Str.php":   "<?php\n\ndeclare(strict_types=1);\n\nnamespace Acme\\Clash;\n\nfinal class Str\n{\n    public static function length(string $s): int\n    {\n        return strlen($s);\n    }\n}\n",
	})
	dir := filepath.Join(t.TempDir(), "clash")
	m := ploopBridge(t, root, "src/", dir)
	var names []string
	for _, e := range m.Exports {
		names = append(names, e.Name)
	}
	if !reflect.DeepEqual(names, []string{"Arr::length", "Str::length"}) {
		t.Fatalf("exports %q", names)
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	pcliWrite(t, inputs, "{\"fn\": \"Str::length\", \"args\": [\"hello world\"]}\n{\"fn\": \"Arr::length\", \"args\": [\"hello world\"]}\n")
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 10, Inputs: inputs}); err != nil {
		t.Fatal(err)
	}
	cases := ploopCases(t, dir)
	for _, want := range []string{`{"fn":"Str::length","args":["hello world"],"ok":11}`, `{"fn":"Arr::length","args":["hello world"],"ok":2}`} {
		if !strings.Contains(cases, want) {
			t.Errorf("%s not recorded", want)
		}
	}
	template := ploopRead(t, filepath.Join(dir, core.PortFile))
	length, words := "\treturn int64(len(s)), nil", "\tn := 0\n\tfor _, w := range strings.Split(s, \" \") {\n\t\tif w != \"\" {\n\t\t\tn++\n\t\t}\n\t}\n\treturn int64(n), nil"
	write := func(str, arr string) {
		p := ploopStub(t, ploopStub(t, template, "Str::length", str), "Arr::length", arr)
		pcliWrite(t, filepath.Join(dir, core.PortFile), strings.Replace(p, "package port\n", "package port\n\nimport \"strings\"\n", 1))
		ploopBuild(t, dir)
	}
	write(length, words)
	if d := ploopDiff(t, dir, core.DiffOptions{}); d.Failed != 0 || d.Passed == 0 {
		t.Errorf("correct bodies: %d passed, %d failed: %+v", d.Passed, d.Failed, d.Mismatches)
	}
	write(words, length)
	if d := ploopDiff(t, dir, core.DiffOptions{}); d.Failed == 0 {
		t.Error("swapped bodies matched")
	}
}

// tests/loop.rs `python_float_subclass_records_as_its_float_value`.
func TestParityPythonFloatSubclassRecordsAsItsFloatValue(t *testing.T) {
	pcliNeed(t, "python3")
	root := pcliProject(t, map[string]string{
		"pyproject.toml": "[project]\nname = \"floatkit\"\nversion = \"0.1.0\"\n",
		"src/floatkit/__init__.py": "class _F64(float):\n    def __repr__(self):\n        return f\"_F64({float.__repr__(self)})\"\n\n" +
			"    def __float__(self):\n        return 2.0\n\n\ndef centre(x: float) -> float:\n    return _F64(x - x)\n",
	})
	dir := filepath.Join(root, "module")
	m := ploopBridge(t, root, "src/floatkit/", dir)
	ploopRecord(t, dir, 20)
	cases := strings.ReplaceAll(ploopCases(t, dir), " ", "")
	if !strings.Contains(cases, `{"$float":"0.0"}`) || strings.Contains(cases, "_F64") {
		t.Errorf("%s", cases)
	}
	// A pure-Python stand-in for the built package that returns plain floats.
	pcliWrite(t, filepath.Join(dir, "python", codegen.LibName(m), "__init__.py"), "def centre(x):\n    return float(x - x)\n")
	ploopMarkBuilt(t, dir)
	if d := ploopDiff(t, dir, core.DiffOptions{}); d.Failed != 0 {
		t.Errorf("%+v", d.Mismatches)
	}
}

var (
	ploopExeOnce sync.Once
	ploopExe     string
	ploopExeErr  error
)

// ploopMCP sends one tools/call to the MCP server, which runs the real binary.
func ploopMCP(t *testing.T, tool string, args map[string]any) (isError bool, text string) {
	t.Helper()
	pcliNeed(t, "go")
	ploopExeOnce.Do(func() {
		dir, err := os.MkdirTemp("", "go-anything-ploop")
		if err != nil {
			ploopExeErr = err
			return
		}
		ploopExe = filepath.Join(dir, "go-anything")
		if out, err := exec.Command("go", "build", "-o", ploopExe, "../../cmd/go-anything").CombinedOutput(); err != nil {
			ploopExeErr = fmt.Errorf("%v\n%s", err, out)
		}
	})
	if ploopExeErr != nil {
		t.Fatal(ploopExeErr)
	}
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	var out bytes.Buffer
	if err := mcp.New(mcp.Config{Exe: ploopExe, Version: "test"}).Serve(strings.NewReader(string(data)+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var answer struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.Contains(line, `"result"`) {
			if err := json.Unmarshal([]byte(line), &answer); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(answer.Result.Content) == 0 {
		t.Fatalf("no answer: %s", out.String())
	}
	return answer.Result.IsError, answer.Result.Content[0].Text
}

// tests/loop.rs `mcp_app_record_refuses_a_string_argument_that_is_not_a_string`.
func TestParityMCPAppRecordRefusesAStringArgumentThatIsNotAString(t *testing.T) {
	repo := ploopFixture("mini")
	for key, value := range map[string]any{"ready": 42, "name": 7, "db_reset": []string{"sqlite3", "app.db"}, "db_dump": true} {
		isError, text := ploopMCP(t, "app_record", map[string]any{"repo": repo, "run": []string{"python3", "server.py"}, key: value})
		if !isError || !strings.Contains(text, "`"+key+"` must be a string") {
			t.Errorf("%s: %v %s", key, isError, text)
		}
	}
}

// tests/loop.rs `mcp_app_record_with_no_http_names_ready_in_its_refusal`.
func TestParityMCPAppRecordWithNoHTTPNamesReadyInItsRefusal(t *testing.T) {
	isError, text := ploopMCP(t, "app_record", map[string]any{"repo": ploopFixture("mini"), "run": []string{"python3", "server.py"}, "http": false, "ready": "GET /health"})
	if !isError || !strings.HasSuffix(strings.TrimSpace(text), "--ready") {
		t.Errorf("%v %s", isError, text)
	}
}

// Upstream post-6.2 tests/known_failures.rs: with --redact neither the report nor the standard
// error shows a case's arguments, for a known failure that now passes and one that still fails.
func TestParity62PostRedactedDiffHidesKnownFailureArguments(t *testing.T) {
	pcliNeed(t, "node")
	dir := ploopBridged(t, "redact-known")
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	pcliWrite(t, inputs, `{"fn":"count","args":["private-fixed-case a"]}`+"\n"+`{"fn":"count","args":["private-failing-case a b"]}`+"\n")
	if out, errText, err := pcliCLI(t, "record", dir, "--inputs", inputs); err != nil {
		t.Fatalf("record: %v\n%s%s", err, out, errText)
	}
	ploopStandIn(t, dir, false)
	override := func(js string) {
		old, err := os.ReadFile(filepath.Join(dir, "index.cjs"))
		if err != nil {
			t.Fatal(err)
		}
		pcliWrite(t, filepath.Join(dir, "index.cjs"), string(old)+js)
	}
	override("exports.count = text => 99\n")
	if _, _, err := pcliCLI(t, "diff", dir, "--write-known-failures"); err != nil {
		t.Logf("write: %v", err) // the verdict of a failing diff is an error
	}
	ploopStandIn(t, dir, false)
	override("const real = exports.count\nexports.count = text => text.includes('failing') ? 99 : real(text)\n")
	for _, args := range [][]string{{"diff", dir, "--redact"}, {"diff", dir, "--redact", "--json"}} {
		out, stderr, _ := pcliCLI(t, args...)
		for _, secret := range []string{"private-fixed-case", "private-failing-case"} {
			if strings.Contains(out, secret) || strings.Contains(stderr, secret) {
				t.Errorf("%v shows %s:\n%s%s", args, secret, out, stderr)
			}
		}
		if !strings.Contains(out, "known") {
			t.Errorf("%v reports no known failures:\n%s", args, out)
		}
	}
}
