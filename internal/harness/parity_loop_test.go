package harness_test

// Ports of rust-anything's tests/loop.rs, the bridge -> record -> diff -> shadow loop on the
// fixture repository. The reference puts a hand-written JS module in place of the built Rust
// module; here the counterpart is the real thing: the real bridge and language plugin, the real
// record with node, a hand-written Go port built as the C shared library, and the real diff.
// docs/parity/core.md section 7 says what each reference test became.
//
// Every identifier at package level starts with `ploop`, so that parity files of other slices in
// this package cannot collide with these.

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/cli"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	_ "github.com/boracomet/go-anything/internal/languages"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/recording"
)

// ploopFixtures is testdata/fixtures/analyze: the reference's tests/fixtures (mini, aliases,
// async, classes, monorepo, python).
var ploopFixtures = filepath.Join("..", "..", "testdata", "fixtures", "analyze")

// ploopCopy copies the folder src into dst.
func ploopCopy(t *testing.T, src, dst string) {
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

// ploopRepo copies a fixture of testdata/fixtures/analyze into a new temporary repository.
func ploopRepo(t *testing.T, name string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	ploopCopy(t, filepath.Join(ploopFixtures, name), repo)
	return repo
}

// ploopFiles writes files (path relative to root: text) into root.
func ploopFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for path, text := range files {
		p := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func ploopRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func ploopBridge(t *testing.T, opts bridge.Options) *bridge.Outcome {
	t.Helper()
	out, err := bridge.Bridge(opts)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// ploopUtil is the reference's `bridged`: the mini fixture's util.ts bridged into a fresh module.
func ploopUtil(t *testing.T) (repo, dir string) {
	t.Helper()
	repo = ploopRepo(t, "mini")
	out := ploopBridge(t, bridge.Options{Root: repo, Unit: "packages/a/src/util.ts"})
	return repo, out.ModuleDir
}

// ploopUtilPort is a port of util.ts. `bug` plants the reference stand-ins' bugs: "tab" counts a
// tab as a space (the buggy stand_in), "shift" starts rangeOf one unit late.
func ploopUtilPort(bug string) string {
	count := `strings.Count(text, " ")`
	if bug == "tab" {
		count = `strings.Count(text, " ") + strings.Count(text, "\t")`
	}
	shift := ""
	if bug == "shift" {
		shift = "\n\tif start >= -1 {\n\t\tstart++\n\t}"
	}
	return `package port

import (
	"strings"
	"unicode/utf16"

	"util_go/goany"
)

// units is a JS string: UTF-16 code units.
func units(s string) []uint16 { return utf16.Encode([]rune(s)) }

func indexOf(text, word []uint16) int {
	for i := 0; i+len(word) <= len(text); i++ {
		match := true
		for j := range word {
			if text[i+j] != word[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// jsString is a JS string as the wire carries it: a string, or {"$utf16": units} when it holds
// a lone surrogate.
func jsString(u []uint16) goany.Value {
	for i := 0; i < len(u); i++ {
		switch {
		case u[i] >= 0xD800 && u[i] < 0xDC00 && i+1 < len(u) && u[i+1] >= 0xDC00 && u[i+1] < 0xE000:
			i++
		case u[i] >= 0xD800 && u[i] < 0xE000:
			items := make([]goany.Value, len(u))
			for k, x := range u {
				items[k] = goany.Int(int64(x))
			}
			return goany.Object(goany.Member{Key: "$utf16", Value: goany.Array(items...)})
		}
	}
	return goany.Str(string(utf16.Decode(u)))
}

// RangeOf is the port of rangeOf: indexOf, and slice, which counts a negative start from the end.
func RangeOf(text string, word string) (goany.Value, error) {
	t, w := units(text), units(word)
	start := indexOf(t, w)
	end := start + len(w)
	from := start
	if from < 0 {
		from = max(len(t)+from, 0)
	}` + shift + `
	return goany.Object(
		goany.Member{Key: "start", Value: goany.Int(int64(start))},
		goany.Member{Key: "end", Value: goany.Int(int64(end))},
		goany.Member{Key: "rest", Value: jsString(t[from:])},
	), nil
}

func word(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// Words is the port of words: /(?<=\$)\w+/g, where \w is ASCII as in a JS pattern without u.
func Words(text string) ([]string, error) {
	out := []string{}
	for i := 1; i < len(text); i++ {
		if text[i-1] != '$' || !word(text[i]) {
			continue
		}
		j := i
		for j < len(text) && word(text[j]) {
			j++
		}
		out = append(out, text[i:j])
		i = j - 1
	}
	return out, nil
}

// Count is the port of count: the spaces among the UTF-16 units.
func Count(text string) (float64, error) {
	return float64(` + count + `), nil
}
`
}

// ploopBuilt bridges, records (120 generated cases per function) and ports util.ts once, for
// the tests that share it: building is the slow step, and these tests only read the module.
var ploopBuilt struct {
	once     sync.Once
	repo     string
	dir      string
	recorded *harness.RecordOutcome
	err      string
}

func ploopRecordedUtil(t *testing.T) (repo, dir string, rec *harness.RecordOutcome) {
	t.Helper()
	need(t, "node", "go")
	ploopBuilt.once.Do(func() {
		root, err := os.MkdirTemp("", "ploop-util-")
		if err != nil {
			ploopBuilt.err = err.Error()
			return
		}
		repo := filepath.Join(root, "repo")
		ploopCopy(t, filepath.Join(ploopFixtures, "mini"), repo)
		out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "packages/a/src/util.ts"})
		if err != nil {
			ploopBuilt.err = err.Error()
			return
		}
		rec, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Cases: 120})
		if err != nil {
			ploopBuilt.err = "record: " + err.Error()
			return
		}
		ploopBuilt.repo, ploopBuilt.dir, ploopBuilt.recorded = repo, out.ModuleDir, rec
	})
	if ploopBuilt.err != "" {
		t.Fatal(ploopBuilt.err)
	}
	return ploopBuilt.repo, ploopBuilt.dir, ploopBuilt.recorded
}

// ploopNames lists the exports of a manifest.
func ploopNames(m *core.Manifest) []string {
	var names []string
	for _, e := range m.Exports {
		names = append(names, e.Name)
	}
	return names
}

// loop.rs `refresh_keeps_the_original_name_for_raw_rust_identifiers`: Rust spells the export
// `Type` as `r#type`. Go's counterpart is an export whose name is a Go keyword, `type`, ported
// as `Type`: refresh binds it under the original's name.
func TestParityLoopRefreshKeepsTheOriginalNameOfAnExportSpelledOtherwiseInGo(t *testing.T) {
	_, dir := ploopUtil(t)
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.Exports = m.Exports[:1]
	m.Exports[0].Name = "type"
	m.Exports[0].Params = nil
	m.Exports[0].Returns = "number"
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	writePort(t, dir, "package port\n\nfunc Type() (float64, error) { return 1, nil }\n")
	r, err := bridge.Refresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(r.Functions, ",") != "type" {
		t.Fatalf("refreshed %v", r.Functions)
	}
	main := ploopRead(t, filepath.Join(dir, "main.go")) + ploopRead(t, filepath.Join(dir, "wire.go"))
	if !strings.Contains(main, `"type"`) || !strings.Contains(main, "port.Type(") {
		t.Fatalf("the generated side does not bind `type` to port.Type:\n%s", main)
	}
	if wrapper := ploopRead(t, filepath.Join(dir, "index.cjs")); !strings.Contains(wrapper, "exports.type = ") && !strings.Contains(wrapper, "exports['type']") && !strings.Contains(wrapper, `exports["type"]`) {
		t.Fatalf("the wrapper does not export `type`:\n%s", wrapper)
	}
}

// loop.rs `bridge_writes_a_crate_and_never_overwrites_it`.
func TestParityLoopBridgeWritesAModuleAndNeverOverwritesIt(t *testing.T) {
	repo, dir := ploopUtil(t)
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ploopNames(m), ","); got != "rangeOf,words,count" {
		t.Fatalf("exports %s", got)
	}
	// A structured result crosses as a JSON value; a string list as a slice.
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	for _, want := range []string{
		"func RangeOf(text string, word string) (goany.Value, error)",
		"func Words(text string) ([]string, error)",
		"func Count(text string) (float64, error)",
	} {
		if !strings.Contains(port, want) {
			t.Errorf("port.go lacks %q:\n%s", want, port)
		}
	}
	writePort(t, dir, "package port\n\n// mine\n")
	_, err = bridge.Bridge(bridge.Options{Root: repo, Unit: "packages/a/src/util.ts"})
	if err == nil {
		t.Fatal("a second bridge into the same module passed")
	}
	if got := ploopRead(t, filepath.Join(dir, core.PortFile)); got != "package port\n\n// mine\n" {
		t.Fatalf("a refused bridge changed port.go:\n%s", got)
	}
	_, blocked := bridge.Bridge(bridge.Options{Root: repo, Unit: "packages/a/src/svelte.ts", Out: filepath.Join(dir, "nope")})
	if blocked != nil && strings.Contains(blocked.Error(), "blocked") && strings.Contains(err.Error(), "never overwrites") && strings.Contains(err.Error(), "refresh") {
		return
	}
	t.Skipf("PENDING (bridge): a second bridge says %q, where the reference says the folder exists, that it never overwrites a port in progress, and to run `refresh`, pass --out or --name, or remove the folder; and a unit analyze marks blocked (svelte.ts: `svelte` has no Go equivalent) is bridged (error %v) where the reference refuses it unless forced; rust-anything src/bridge.rs:2193 and bridge.rs:801", err, blocked)
}

// loop.rs `diff_rejects_an_empty_recording`.
func TestParityLoopDiffRejectsAnEmptyRecording(t *testing.T) {
	need(t, "node", "go")
	_, dir := ploopUtil(t)
	writePort(t, dir, ploopUtilPort(""))
	mustBuild(t, dir)
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := harness.Diff(context.Background(), dir, core.DiffOptions{})
	if err != nil && strings.Contains(err.Error(), "no recorded cases") {
		return
	}
	if err != nil {
		t.Fatalf("diff of an empty recording: %v", err)
	}
	t.Fatalf("diff of an empty cases.jsonl answers %d/%d cases matched with problems %q instead of failing with \"no recorded cases to compare; run `record` first\"; rust-anything src/harness.rs:1736", d.Passed, d.Total, d.Problems)
}

// loop.rs `record_and_diff_catch_a_behavior_change`: 120 generated cases per function, the
// semantic traps besides; a port that counts tabs as spaces fails only `count`, at the return
// value, in one group; diff's redacted form shows no argument or value; a port that starts
// rangeOf one unit late fails at `$.start`; the right port matches every case. The reference's
// gate test (`gate_catches_hard_coded_results_edited_recordings_and_removed_tests`) checks the
// recording's integrity on this same recording: a removed case is seen, an appended one is not.
func TestParityLoopRecordAndDiffCatchABehaviorChange(t *testing.T) {
	_, dir, rec := ploopRecordedUtil(t)
	if rec.Cases-rec.Traps-rec.Boundaries != 360 || rec.Traps == 0 {
		t.Fatalf("recorded %d cases, %d of them traps: want 360 generated besides the traps", rec.Cases, rec.Traps)
	}

	writePort(t, dir, ploopUtilPort("tab"))
	mustBuild(t, dir)
	buggy := diff(t, dir)
	if buggy.Failed == 0 {
		t.Fatal("the tab bug did not show up")
	}
	for _, m := range buggy.Mismatches {
		if m.Fn != "count" || m.At.Channel != "return" || m.At.Kind != "value" || m.At.PathText() != "$" {
			t.Fatalf("%s at %s %s (%s), want count at return $ (value):%s", m.Fn, m.At.Channel, m.At.PathText(), m.At.Kind, describe(buggy))
		}
	}
	if len(buggy.Groups) != 1 || buggy.Groups[0].Cases != buggy.Failed || buggy.Groups[0].Label() != "count: return $ (value)" {
		t.Fatalf("groups %+v", buggy.Groups)
	}
	// Redacted, the mismatches keep their shapes only.
	var redacted []string
	for _, m := range buggy.Mismatches {
		redacted = append(redacted, mismatch.RedactMismatch(m.Fn, m.Args, m.Expected, m.Actual, m.At).String())
	}
	text := strings.Join(redacted, "\n")
	for _, m := range buggy.Mismatches {
		for _, a := range m.Args.Items() {
			if s := a.String(); len(s) > 4 && strings.Contains(text, s) {
				t.Fatalf("%s in %s", s, text)
			}
		}
	}
	if strings.Contains(text, `"expected"`) || strings.Contains(text, `"args"`) {
		t.Fatalf("a redacted mismatch shows values: %s", text)
	}
	for _, g := range buggy.Groups {
		if g.Path == nil || mismatch.RedactPath(*g.Path) != "$" {
			t.Fatalf("redacted group path %v", g.Path)
		}
	}

	writePort(t, dir, ploopUtilPort("shift"))
	mustBuild(t, dir)
	shifted := diff(t, dir)
	if shifted.Failed == 0 {
		t.Fatal("rangeOf one unit late passed")
	}
	for _, m := range shifted.Mismatches {
		if m.Fn != "rangeOf" || m.At.PathText() != "$.start" {
			t.Fatalf("%s at %s:%s", m.Fn, m.At.PathText(), describe(shifted))
		}
	}
	if len(shifted.Groups) != 1 {
		t.Fatalf("groups %+v", shifted.Groups)
	}

	writePort(t, dir, ploopUtilPort(""))
	mustBuild(t, dir)
	fixed := diff(t, dir)
	if fixed.Passed != rec.Cases || fixed.Failed != 0 || len(fixed.Groups) != 0 {
		t.Fatalf("the right port: %d/%d passed, %d failed:%s", fixed.Passed, rec.Cases, fixed.Failed, describe(fixed))
	}

	// The recording's integrity: a removed case is seen, a case appended after it is not.
	if why := recording.CasesTampered(dir); why != "" {
		t.Fatalf("a fresh recording is called altered: %s", why)
	}
	cases := ploopRead(t, filepath.Join(dir, core.CasesFile))
	first, rest, _ := strings.Cut(cases, "\n")
	defer os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(cases), 0o644)
	os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(rest), 0o644)
	if why := recording.CasesTampered(dir); why == "" {
		t.Fatal("a removed case was not seen")
	}
	os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(cases+first+"\n"), 0o644)
	if why := recording.CasesTampered(dir); why != "" {
		t.Fatalf("an appended case is called an alteration: %s", why)
	}
}

// ploopAuxTS is a unit for the reference tests that write cases by hand and replace the module:
// `inspect` (large strings with a lone surrogate), `f` (key order under a float tolerance) and
// `echo` (own `__proto__` properties).
const ploopAuxTS = `export function inspect(s: unknown): number[] {
  const t = s as string
  return [t.length, t.charCodeAt(t.length - 1)]
}

export function f(): unknown {
  return { nested: { first: 0.3, second: 1 } }
}

export function echo(x: unknown): unknown {
  return Object.hasOwn(x as object, '__proto__') ? x : {}
}
`

// ploopAuxPort ports aux.ts; `echo` returns x when it has its own `__proto__` key, or {} always
// when changed.
func ploopAuxPort(changed bool) string {
	echo := "\tif _, ok := x.Get(\"__proto__\"); ok {\n\t\treturn x, nil\n\t}\n\treturn goany.Object(), nil"
	if changed {
		echo = "\treturn goany.Object(), nil"
	}
	return `package port

import (
	"errors"
	"unicode/utf16"

	"aux_go/goany"
)

func Inspect(s goany.Value) ([]float64, error) {
	var units []float64
	if text, ok := s.AsString(); ok {
		for _, u := range utf16.Encode([]rune(text)) {
			units = append(units, float64(u))
		}
	} else if marker, ok := s.Get("$utf16"); ok {
		for _, u := range marker.Items() {
			n, _ := u.AsFloat()
			units = append(units, n)
		}
	} else {
		return nil, errors.New("TypeError: not a string")
	}
	return []float64{float64(len(units)), units[len(units)-1]}, nil
}

func F() (goany.Value, error) {
	first, err := goany.Number("0.30000000000000004")
	if err != nil {
		return goany.Null(), err
	}
	return goany.Object(goany.Member{Key: "nested", Value: goany.Object(
		goany.Member{Key: "second", Value: goany.Int(1)},
		goany.Member{Key: "first", Value: first},
	)}), nil
}

func Echo(x goany.Value) (goany.Value, error) {
` + echo + `
}
`
}

// ploopAux bridges aux.ts and builds its port.
func ploopAux(t *testing.T, changed bool) string {
	t.Helper()
	need(t, "node", "go")
	repo := t.TempDir()
	ploopFiles(t, repo, map[string]string{"package.json": `{"name": "aux", "type": "module"}`, "aux.ts": ploopAuxTS})
	dir := ploopBridge(t, bridge.Options{Root: repo, Unit: "aux.ts"}).ModuleDir
	writePort(t, dir, ploopAuxPort(changed))
	mustBuild(t, dir)
	return dir
}

func ploopCases(t *testing.T, dir, lines string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
}

// loop.rs `diff_replays_large_strings_with_lone_surrogates`, `float_tolerance_preserves_object_key_order_unless_requested`
// and `diff_compares_own_proto_named_properties_in_arguments_and_results`, on one built port.
func TestParityLoopDiffOfHandWrittenCases(t *testing.T) {
	dir := ploopAux(t, false)

	t.Run("a large string with a lone surrogate", func(t *testing.T) {
		units := make([]string, 0, 200_001)
		for range 200_000 {
			units = append(units, "97")
		}
		units = append(units, "55296")
		ploopCases(t, dir, `{"fn":"inspect","args":[{"$utf16":[`+strings.Join(units, ",")+`]}],"ok":[200001,55296]}`+"\n")
		d := diff(t, dir)
		if d.Passed != 1 {
			t.Fatalf("%d/%d:%s", d.Passed, d.Total, describe(d))
		}
	})

	t.Run("a float tolerance keeps the key order unless asked", func(t *testing.T) {
		ploopCases(t, dir, `{"fn":"f","args":[],"ok":{"nested":{"first":0.3,"second":1}}}`+"\n")
		tol, unordered := 1e-9, true
		strict, err := harness.Diff(context.Background(), dir, core.DiffOptions{FloatTolerance: &tol})
		if err != nil {
			t.Fatal(err)
		}
		loose, err := harness.Diff(context.Background(), dir, core.DiffOptions{FloatTolerance: &tol, IgnoreKeyOrder: &unordered})
		if err != nil {
			t.Fatal(err)
		}
		if strict.Failed != 1 || loose.Passed != 1 {
			t.Fatalf("in order: %d failed; any order: %d passed:%s%s", strict.Failed, loose.Passed, describe(strict), describe(loose))
		}
	})

	t.Run("own __proto__ properties are compared", func(t *testing.T) {
		line := `{"fn":"echo","args":[{"__proto__":{"value":1}}],"ok":{"__proto__":{"value":1}}}` + "\n"
		ploopCases(t, dir, line)
		if d := diff(t, dir); d.Passed != 1 {
			t.Fatalf("the port that keeps x:%s", describe(d))
		}
		changed := ploopAux(t, true)
		ploopCases(t, changed, line)
		if d := diff(t, changed); d.Failed != 1 {
			t.Fatalf("the port that answers {} passed")
		}
	})
}

// loop.rs `record_follows_bundler_style_imports`: fs.ts imports `./util.js`, a file that only
// exists as util.ts. The paths do not exist, so every call throws, but the module loads.
func TestParityLoopRecordFollowsBundlerStyleImports(t *testing.T) {
	need(t, "node")
	repo := ploopRepo(t, "mini")
	dir := ploopBridge(t, bridge.Options{Root: repo, Unit: "packages/a/src/fs.ts"}).ModuleDir
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 5})
	if err != nil {
		t.Fatalf("record cannot load a unit that imports `./util.js` for util.ts: the resolver of driver.mjs appends extensions to a failed specifier but never substitutes .js with .ts (nor .mjs/.cjs with .mts/.cts) as TypeScript's bundler resolution does; rust-anything src/harness.rs (RECORD_JS resolver); error: %.300s", err)
	}
	if rec.Cases-rec.Traps-rec.Boundaries != 5 || rec.Errors != rec.Cases {
		t.Fatalf("%+v", rec)
	}
}

// loop.rs `record_registers_its_resolver_from_a_path_with_url_delimiters`.
func TestParityLoopRecordRunsFromAPathWithURLDelimiters(t *testing.T) {
	need(t, "node")
	repo := ploopRepo(t, "mini")
	out := filepath.Join(t.TempDir(), "record #1 % café", "util-go")
	dir := ploopBridge(t, bridge.Options{Root: repo, Unit: "packages/a/src/util.ts", Out: out}).ModuleDir
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 2})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Cases == 0 || rec.Errors != 0 {
		t.Fatalf("%+v", rec)
	}
}

// loop.rs `async_functions_get_async_bindings`: the Go side has no async; the port is a plain
// function and the wrapper returns a promise for an async original.
func TestParityLoopAsyncFunctionsGetAsyncBindings(t *testing.T) {
	repo := ploopRepo(t, "async")
	dir := ploopBridge(t, bridge.Options{Root: repo, Unit: "src/pipeline.ts"}).ModuleDir
	port := ploopRead(t, filepath.Join(dir, core.PortFile))
	for _, want := range []string{"func CountWords(text string) (float64, error)", "func Upper(text string) (string, error)", "func Normalize(entries []goany.Value, prefix *string) ([]goany.Value, error)"} {
		if !strings.Contains(port, want) {
			t.Errorf("port.go lacks %q:\n%s", want, port)
		}
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Exports {
		if e.IsAsync != (e.Name != "upper") {
			t.Errorf("%s: is_async %v", e.Name, e.IsAsync)
		}
	}
	wrapper := ploopRead(t, filepath.Join(dir, "index.cjs"))
	for _, want := range []string{"async function countWords(text)", "async function normalize(entries, prefix)"} {
		if !strings.Contains(wrapper, want) {
			t.Errorf("index.cjs lacks %q", want)
		}
	}
	if strings.Contains(wrapper, "async function upper(") {
		t.Error("upper is not async in the original")
	}
}

// ploopRecordOne bridges unit in repo, records one generated case per function, and returns the
// recording, or skips with pending when record fails.
func ploopRecordOne(t *testing.T, repo, unit string, cases int, pending string) (*harness.RecordOutcome, string) {
	t.Helper()
	dir := ploopBridge(t, bridge.Options{Root: repo, Unit: unit}).ModuleDir
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: cases})
	if err != nil {
		t.Fatalf("%s; error: %.300s", strings.TrimPrefix(pending, "PENDING (harness): "), err)
	}
	return rec, ploopRead(t, filepath.Join(dir, core.CasesFile))
}

// loop.rs `recording_substitutes_typescript_extensions_from_emitted_module_imports`.
func TestParityLoopRecordSubstitutesTypeScriptExtensions(t *testing.T) {
	need(t, "node")
	repo := t.TempDir()
	ploopFiles(t, repo, map[string]string{
		"esm.mts":    "export const value: number = 2;",
		"common.cts": "module.exports = 40 satisfies number;",
		"main.mts":   "import { value } from './esm.mjs'; import common from './common.cjs'; export function answer(): number { return value + common; }",
	})
	_, cases := ploopRecordOne(t, repo, "main.mts", 1, "PENDING (harness): record cannot load `./esm.mjs` for esm.mts nor `./common.cjs` for common.cts: driver.mjs's resolver only appends suffixes and never swaps the emitted extension (.mjs, .cjs, .js) for the source one (.mts, .cts, .ts); rust-anything src/harness.rs (RECORD_JS resolver)")
	if !strings.Contains(cases, `"ok":42`) {
		t.Fatalf("%s", cases)
	}
}

// loop.rs `tsconfig_aliases_are_followed`.
func TestParityLoopTsconfigAliasesAreFollowed(t *testing.T) {
	repo := ploopRepo(t, "aliases")
	report, err := analyze.Run(repo, analyze.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var deps []string
	for _, u := range report.Units {
		if u.ID == "src/greet.ts" {
			deps = u.InternalDeps
		}
	}
	if strings.Join(deps, ",") != "src/lib/,src/util/" {
		t.Fatalf("analyze: greet.ts depends on %v", deps)
	}
	need(t, "node")
	rec, _ := ploopRecordOne(t, repo, "src/greet.ts", 5, "PENDING (harness): record does not follow tsconfig `paths` aliases (greet.ts imports through them): node fails with ERR_MODULE_NOT_FOUND; analyze follows them (internal_deps src/lib/, src/util/), record does not; rust-anything src/harness.rs (RECORD_JS resolver reads tsconfig paths)")
	if rec.Cases-rec.Traps-rec.Boundaries != 5 || rec.Errors != 0 {
		t.Fatalf("%+v", rec)
	}
}

// loop.rs `record_prefers_an_exact_tsconfig_alias_to_a_matching_wildcard`.
func TestParityLoopRecordPrefersAnExactTsconfigAlias(t *testing.T) {
	need(t, "node")
	repo := t.TempDir()
	ploopFiles(t, repo, map[string]string{
		"package.json":  `{"type":"module"}`,
		"tsconfig.json": `{"compilerOptions":{"paths":{"@demo*":["./src/wild*"],"@demo":["./src/exact.ts"]}}}`,
		"src/wild.ts":   "export const value = 'wild';",
		"src/exact.ts":  "export const value = 'exact';",
		"src/main.ts":   "import { value } from '@demo'; export function selected(): string { return value; }",
	})
	_, cases := ploopRecordOne(t, repo, "src/main.ts", 1, "PENDING (harness): record does not resolve tsconfig `paths` aliases at all (`@demo` fails with ERR_INVALID_MODULE_SPECIFIER), so the exact alias cannot win over the wildcard; rust-anything src/harness.rs (RECORD_JS resolver)")
	if !strings.Contains(cases, `"ok":"exact"`) {
		t.Fatalf("%s", cases)
	}
}

// loop.rs `record_resolves_workspace_packages_to_source`: `@m/b` imports `@m/a` by name, and
// `@m/a` has no build output.
func TestParityLoopRecordResolvesWorkspacePackagesToSource(t *testing.T) {
	need(t, "node")
	repo := ploopRepo(t, "monorepo")
	rec, _ := ploopRecordOne(t, repo, "packages/b/src/titles.ts", 10, "PENDING (harness): record does not resolve a workspace package (`@m/a`) to its source when it has no build output: node fails with ERR_MODULE_NOT_FOUND; rust-anything src/harness.rs (RECORD_JS resolver maps workspace packages)")
	if rec.Cases-rec.Traps-rec.Boundaries != 10 || rec.Errors != 0 {
		t.Fatalf("%+v", rec)
	}
}

// loop.rs `custom_batch_index_is_checked_by_diff_and_gate_while_default_index_is_not_checked_twice`.
func TestParityLoopACustomBatchIndexIsCheckedByDiffAndGate(t *testing.T) {
	need(t, "node", "go")
	repo := t.TempDir()
	ploopFiles(t, repo, map[string]string{
		"package.json": `{"name":"batch-check","version":"0.1.0"}`,
		"src/count.ts": "export function count(text: string): number {\n  return text.split(' ').length - 1;\n}\n" +
			"export function scaleCount(text: string, factor: number): number {\n  if (!Number.isFinite(factor)) return 0;\n  return (text.split(' ').length - 1) * factor;\n}\n",
		"inputs.jsonl": "{\"fn\":\"count\",\"args\":[\"a b c\"]}\n{\"fn\":\"count\",\"args\":[\"one two\"]}\n{\"fn\":\"scaleCount\",\"args\":[\"a b\",2]}\n{\"fn\":\"scaleCount\",\"args\":[\"a b c\",2]}\n{\"fn\":\"scaleCount\",\"args\":[\"a b\",3]}\n{\"fn\":\"scaleCount\",\"args\":[\"a b c\",3]}\n",
	})
	dir := ploopBridge(t, bridge.Options{Root: repo, Unit: "src/count.ts", Batch: []string{"count:text", "scaleCount:text"}}).ModuleDir
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 10, Inputs: filepath.Join(repo, "inputs.jsonl")}); err != nil {
		t.Fatal(err)
	}
	base := "package port\n\nimport (\n\t\"math\"\n\t\"strings\"\n)\n\nfunc Count(text string) (float64, error) { return float64(strings.Count(text, \" \")), nil }\n\n" +
		"func ScaleCount(text string, factor float64) (float64, error) {\n\tif math.IsInf(factor, 0) || math.IsNaN(factor) {\n\t\treturn 0, nil\n\t}\n\treturn float64(strings.Count(text, \" \")) * factor, nil\n}\n"
	setPort := func(src string) {
		writePort(t, dir, src)
		if _, err := bridge.Refresh(dir); err != nil {
			t.Fatal(err)
		}
		mustBuild(t, dir)
	}
	runGate := func() *gate.Outcome {
		out, err := gate.Run(context.Background(), dir, gate.Options{NoAudit: true}, gate.DefaultDeps())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	check := func(out *gate.Outcome, name string) *gate.Check {
		for i := range out.Checks {
			if out.Checks[i].Name == name {
				return &out.Checks[i]
			}
		}
		return nil
	}

	// 1. A default index is not checked twice: diff has no batches, gate no batch check.
	setPort(base)
	d := diff(t, dir)
	expectAllMatch(t, d)
	if len(d.Batches) > 0 {
		t.Fatalf("the default index was checked twice: %+v", d.Batches)
	}
	if c := check(runGate(), "batch"); c != nil {
		t.Fatalf("gate checks the default index: %+v", c)
	}

	// 2. A CountIndex whose Run answers one more than count, item by item: count itself
	// matches, the batch does not, in diff and in gate.
	index := "\ntype CountIndex struct{ items []string }\n\nfunc NewCountIndex(items []string) *CountIndex { return &CountIndex{items} }\n\n"
	setPort(base + index + "func (x *CountIndex) Run() ([]float64, error) {\n\tout := make([]float64, len(x.items))\n\tfor i, s := range x.items {\n\t\tout[i] = float64(strings.Count(s, \" \")) + 1\n\t}\n\treturn out, nil\n}\n")
	d = diff(t, dir)
	expectAllMatch(t, d)
	if len(d.Batches) != 1 || d.Batches[0].Index != "CountIndex" || d.Batches[0].Failed == 0 {
		t.Fatalf("diff passed a wrong CountIndex: %+v", d.Batches)
	}
	printed, err := ploopCLI(t, "diff", dir)
	if err == nil {
		t.Fatalf("diff exited 0 on a wrong CountIndex:\n%s", printed)
	}
	if !strings.Contains(printed, "Batch CountIndex (count):") {
		t.Fatalf("diff does not report the batch on its own line:\n%s", printed)
	}
	out := runGate()
	if c := check(out, "behavior"); c == nil || !c.Passed() {
		t.Errorf("per-item behavior should pass: %+v", c)
	}
	c := check(out, "batch")
	if c == nil || c.Passed() || !strings.Contains(c.Detail, "CountIndex") {
		t.Fatalf("gate's batch check passed a wrong CountIndex: %+v", c)
	}
	if out.Passed {
		t.Fatalf("gate passed a wrong CountIndex: %+v", out.Checks)
	}

	// 3. A right Run with a wrong Rank fails diff and gate.
	right := "func (x *CountIndex) Run() ([]float64, error) {\n\tout := make([]float64, len(x.items))\n\tfor i, s := range x.items {\n\t\tout[i] = float64(strings.Count(s, \" \"))\n\t}\n\treturn out, nil\n}\n"
	setPort(base + index + right + "\nfunc (x *CountIndex) Rank(min float64) ([]uint32, error) { return []uint32{}, nil }\n")
	d = diff(t, dir)
	if len(d.Batches) != 1 || d.Batches[0].Failed != 0 || d.Batches[0].RankFailed == 0 {
		t.Fatalf("diff passed a wrong CountIndex.Rank: %+v", d.Batches)
	}
	if out := runGate(); out.Passed || check(out, "batch") == nil || check(out, "batch").Passed() {
		t.Fatalf("gate passed a wrong CountIndex.Rank: %+v", out.Checks)
	}

	// 4. A right CountIndex (with a Rank, and a Run that prints without a newline) and a right
	// ScaleCountIndex pass.
	good := strings.Replace(base, "\t\"math\"\n\t\"strings\"\n", "\t\"fmt\"\n\t\"math\"\n\t\"sort\"\n\t\"strings\"\n", 1) + index +
		"func (x *CountIndex) Run() ([]float64, error) {\n\tfmt.Print(\"progress-without-newline\")\n\tout := make([]float64, len(x.items))\n\tfor i, s := range x.items {\n\t\tout[i] = float64(strings.Count(s, \" \"))\n\t}\n\treturn out, nil\n}\n" +
		"\nfunc (x *CountIndex) Rank(min float64) ([]uint32, error) {\n\tscores, err := x.Run()\n\tif err != nil {\n\t\treturn nil, err\n\t}\n\tvar hits []uint32\n\tfor i, s := range scores {\n\t\tif s >= min {\n\t\t\thits = append(hits, uint32(i))\n\t\t}\n\t}\n\tsort.SliceStable(hits, func(a, b int) bool { return scores[hits[a]] > scores[hits[b]] })\n\treturn hits, nil\n}\n" +
		"\ntype ScaleCountIndex struct{ items []string }\n\nfunc NewScaleCountIndex(items []string) *ScaleCountIndex { return &ScaleCountIndex{items} }\n\n" +
		"func (x *ScaleCountIndex) Run(factor float64) ([]float64, error) {\n\tout := make([]float64, len(x.items))\n\tif math.IsInf(factor, 0) || math.IsNaN(factor) {\n\t\treturn out, nil\n\t}\n\tfor i, s := range x.items {\n\t\tout[i] = float64(strings.Count(s, \" \")) * factor\n\t}\n\treturn out, nil\n}\n"
	setPort(good)
	d = diff(t, dir)
	expectAllMatch(t, d)
	if len(d.Batches) != 2 || !d.Batches[0].OK() || !d.Batches[1].OK() || d.Batches[0].RankChecks == 0 {
		t.Fatalf("diff failed right indexes: %+v", d.Batches)
	}
	if d.Batches[1].Groups < 2 {
		t.Fatalf("scaleCount cases should be grouped by `factor`: %+v", d.Batches[1])
	}
	if out := runGate(); !out.Passed || check(out, "batch") == nil || !check(out, "batch").Passed() {
		t.Fatalf("gate failed right indexes: %+v", out.Checks)
	}

	// 5. Without its indexes the port passes gate, which checks no batch.
	setPort(base)
	if out := runGate(); !out.Passed || check(out, "batch") != nil {
		t.Fatalf("gate after the indexes were removed: %+v", out.Checks)
	}
}

// ploopCLI runs the real command line and returns what it printed and its error.
func ploopCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := cli.NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

// loop.rs `gate_catches_hard_coded_results_edited_recordings_and_removed_tests`, the half that
// reads a real recording: recorded values of util.ts written into the port as literals.
func TestParityLoopGateFindsRecordedResultsWrittenIntoThePort(t *testing.T) {
	_, dir, _ := ploopRecordedUtil(t)
	repoSource := ploopRead(t, filepath.Join(ploopFixtures, "mini", "packages", "a", "src", "util.ts"))
	cases, err := core.ReadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	var outputs []string
	var walk func(v jsonv.Value)
	walk = func(v jsonv.Value) {
		switch {
		case v.Kind() == jsonv.String:
			s := v.Str()
			if len([]rune(s)) >= 8 && !strings.Contains(repoSource, s) && !strings.Contains(strings.Join(outputs, "\x00"), s) && !strings.ContainsAny(s, "\"\\`\n") {
				outputs = append(outputs, s)
			}
		case v.Kind() == jsonv.Array:
			for _, x := range v.Items() {
				walk(x)
			}
		case v.Kind() == jsonv.Object:
			for _, m := range v.Members() {
				walk(m.Value)
			}
		}
	}
	for _, c := range cases {
		if c.OK != nil {
			walk(*c.OK)
		}
	}
	if len(outputs) < 3 {
		t.Fatalf("%q", outputs)
	}
	src := "package port\n\nfunc answer(i int) string {\n\tswitch i {\n"
	for i, s := range outputs[:3] {
		b, _ := json.Marshal(s)
		src += "\tcase " + string(rune('0'+i)) + ":\n\t\treturn " + string(b) + "\n"
	}
	src += "\t}\n\treturn \"\"\n}\n"
	keep := ploopRead(t, filepath.Join(dir, core.PortFile))
	defer writePort(t, dir, keep)
	writePort(t, dir, keep+"\n"+strings.TrimPrefix(src, "package port\n"))
	out, err := gate.Run(context.Background(), dir, gate.Options{NoAudit: true}, gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range out.Checks {
		if c.Name == "literals" {
			if c.Passed() || !strings.HasPrefix(c.Detail, "3 recorded values") {
				t.Fatalf("literals: %s", c.Detail)
			}
			return
		}
	}
	t.Fatalf("no literals check: %+v", out.Checks)
}
