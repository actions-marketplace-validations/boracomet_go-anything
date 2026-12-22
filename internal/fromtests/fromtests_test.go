package fromtests

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

// Ports of the tests of rust-anything's from_tests.rs.

const lib = "export function add(a: number, b: number): number {\n  return a + b\n}\n"

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func export(name, file string) core.Export { return core.Export{Name: name, File: file, Line: 1} }

// unit is a TS file lib.ts in a folder of its own, exporting add.
func unit(t *testing.T, source string) (root, path string, exports []core.Export) {
	root = t.TempDir()
	path = filepath.Join(root, "lib.ts")
	write(t, path, source)
	return root, path, []core.Export{export("add", "lib.ts")}
}

// killedRun instruments the unit and never restores it, as a run killed in its tests leaves it:
// the capture block and the backup stay.
func killedRun(t *testing.T, root string, exports []core.Export) {
	t.Helper()
	r, err := instrumentJS(root, exports, new([]string))
	if err != nil {
		t.Fatal(err)
	}
	r.files = nil
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

// from_tests.rs `two_names_for_one_source_share_one_lock_and_both_are_wrapped`.
func TestTwoNamesForOneSourceShareOneLockAndBothAreWrapped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links")
	}
	root, path, exports := unit(t, lib+"export function sub(a: number, b: number): number {\n  return a - b\n}\n")
	if err := os.Symlink(path, filepath.Join(root, "alias.ts")); err != nil {
		t.Skip(err)
	}
	exports = append(exports, core.Export{Name: "sub", File: "alias.ts", Line: 4})
	done := make(chan string, 1)
	go func() {
		r, err := instrumentJS(root, exports, new([]string))
		if err != nil {
			done <- "error: " + err.Error()
			return
		}
		text := read(t, path)
		r.Close()
		done <- text
	}()
	select {
	case text := <-done:
		if !strings.Contains(text, "add = __gaWrap('add', add)") || !strings.Contains(text, "sub = __gaWrap('sub', sub)") {
			t.Errorf("%s", text)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the capture waited on its own lock")
	}
}

// from_tests.rs `a_killed_capture_never_puts_its_copy_over_newer_edits`.
func TestAKilledCaptureNeverPutsItsCopyOverNewerEdits(t *testing.T) {
	root, path, exports := unit(t, lib)
	killedRun(t, root, exports)
	if !strings.Contains(read(t, path), captureHead) {
		t.Fatal("no capture block")
	}
	edited := lib + "\nexport function mul(a: number, b: number): number {\n  return a * b\n}\n"
	write(t, path, edited)
	r, err := instrumentJS(root, exports, new([]string))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, path), "function mul") {
		t.Errorf("the edit was lost: %s", read(t, path))
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if read(t, path) != edited {
		t.Errorf("not the edited file: %s", read(t, path))
	}
	if _, err := os.Stat(backupOf(path)); err == nil {
		t.Error("the backup stayed")
	}
}

// from_tests.rs `the_next_capture_puts_back_what_a_killed_one_changed`.
func TestTheNextCapturePutsBackWhatAKilledOneChanged(t *testing.T) {
	root, path, exports := unit(t, lib)
	killedRun(t, root, exports)
	r, err := instrumentJS(root, exports, new([]string))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(read(t, path), captureHead); n != 1 {
		t.Errorf("%d capture blocks", n)
	}
	r.Close()
	if read(t, path) != lib {
		t.Errorf("not given back: %s", read(t, path))
	}
	if _, err := os.Stat(backupOf(path)); err == nil {
		t.Error("the backup stayed")
	}
}

// from_tests.rs `a_file_edited_with_a_stale_capture_block_is_left_for_the_user`.
func TestAFileEditedWithAStaleCaptureBlockIsLeftForTheUser(t *testing.T) {
	root, path, exports := unit(t, lib)
	killedRun(t, root, exports)
	edited := read(t, path) + "// mine\n"
	write(t, path, edited)
	_, err := instrumentJS(root, exports, new([]string))
	if err == nil || !strings.Contains(err.Error(), "capture block") {
		t.Fatalf("not refused: %v", err)
	}
	if read(t, path) != edited || read(t, backupOf(path)) != lib {
		t.Error("the file or its backup changed")
	}
}

// from_tests.rs `the_shebang_stays_the_first_line`.
func TestTheShebangStaysTheFirstLine(t *testing.T) {
	source := "#!/usr/bin/env node\n" + lib
	root, path, exports := unit(t, source)
	r, err := instrumentJS(root, exports, new([]string))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(read(t, path), "#!/usr/bin/env node\n// @ts-nocheck\n") {
		t.Errorf("%s", read(t, path))
	}
	r.Close()
	if read(t, path) != source {
		t.Errorf("not given back: %s", read(t, path))
	}
}

// from_tests.rs `two_captures_of_one_file_take_turns`.
func TestTwoCapturesOfOneFileTakeTurns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the capture lock is taken on unix only")
	}
	root, path, exports := unit(t, lib)
	first, err := instrumentJS(root, exports, new([]string))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		r, err := instrumentJS(root, exports, new([]string))
		if err == nil {
			err = r.Close()
		}
		done <- err
	}()
	select {
	case <-done:
		t.Fatal("the second capture instrumented the file while the first ran")
	case <-time.After(100 * time.Millisecond):
	}
	first.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if read(t, path) != lib {
		t.Errorf("not given back: %s", read(t, path))
	}
	if _, err := os.Stat(backupOf(path)); err == nil {
		t.Error("the backup stayed")
	}
}

// from_tests.rs `the_reservoir_keeps_a_sample_of_the_whole_run`.
func TestTheReservoirKeepsASampleOfTheWholeRun(t *testing.T) {
	r := newReservoir("translate")
	for i := range perFunction * 4 {
		r.offer(fmt.Sprintf(`{"fn":"translate","args":[%d]}`, i))
		if i == perFunction-1 && len(r.slots) != perFunction {
			t.Fatal("the reservoir fills first")
		}
	}
	if len(r.slots) != perFunction {
		t.Fatalf("it grew to %d", len(r.slots))
	}
	late := 0
	num := regexp.MustCompile(`\[(\d+)\]`)
	for _, l := range r.slots {
		n, _ := strconv.Atoi(num.FindStringSubmatch(l)[1])
		if n >= perFunction {
			late++
		}
	}
	// Three quarters of the run is after the fill: keeping the first N would give 0.
	if late <= perFunction/2 {
		t.Errorf("%d of %d came from the tail", late, perFunction)
	}
}

// from_tests.rs `the_reservoir_is_reproducible_for_the_same_function`.
func TestTheReservoirIsReproducibleForTheSameFunction(t *testing.T) {
	draw := func() []string {
		r := newReservoir("slug")
		for i := range perFunction * 2 {
			r.offer(strconv.Itoa(i))
		}
		return r.slots
	}
	a, b := draw(), draw()
	if strings.Join(a, ",") != strings.Join(b, ",") {
		t.Error("the same name keeps a different sample")
	}
}

// from_tests.rs `the_capture_codec_is_the_record_codec_with_its_changes`: the Node driver's
// enc and the capture's copy of it must not drift apart in silence.
func TestTheCaptureCodecIsTheRecordCodecWithItsChanges(t *testing.T) {
	codec, err := jsCodec()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(jsCapture, captureHead) || !strings.HasSuffix(jsCapture, captureTail) {
		t.Error("the capture block lost its first or last line")
	}
	for _, marker := range []string{"$function", "$symbol", "$cycle", "$regexp", "$error"} {
		if strings.Contains(codec, marker) {
			t.Errorf("%s is written:\n%s", marker, codec)
		}
	}
	var declared []string
	for _, line := range strings.Split(codec, "\n") {
		if rest, ok := strings.CutPrefix(line, "const "); ok {
			declared = append(declared, strings.FieldsFunc(rest, func(r rune) bool { return r == ' ' || r == '=' })[0])
		}
	}
	if strings.Join(declared, ",") != "__gaMarkers,__gaLooksLikeMarker,__gaEnc" {
		t.Errorf("top-level names %v:\n%s", declared, codec)
	}
	globals := regexp.MustCompile(`'[^']*'|//[^\n]*|(globalThis\.)?\b(enc|` + jsGlobals + `)\b`)
	for _, m := range globals.FindAllStringSubmatch(codec, -1) {
		if m[2] != "" && m[1] == "" {
			t.Errorf("bare %s:\n%s", m[0], codec)
		}
	}
	if !strings.Contains(codec, "'[object Object]'") {
		t.Error("a string was rewritten")
	}
	hook, err := pythonHook()
	if err != nil || !strings.Contains(hook, "def enc(") || !strings.Contains(hook, "BIG = 2 ** 53") || strings.Contains(hook, "__MAX_SEEN__") {
		t.Errorf("python hook: %v\n%s", err, hook)
	}
}

// from_tests.rs `parses_and_formats_byte_caps`.
func TestParsesAndFormatsByteCaps(t *testing.T) {
	for raw, want := range map[string]uint64{"": defaultMaxBytes, "0": defaultMaxBytes, "nope": defaultMaxBytes, " 4096 ": 4096} {
		if got := ParseMaxBytes(raw); got != want {
			t.Errorf("ParseMaxBytes(%q) = %d", raw, got)
		}
	}
	for n, want := range map[uint64]string{1 << 30: "1 GiB", 2 << 20: "2 MiB", 4096: "4 KiB", 1500: "1500 B"} {
		if got := FormatBytes(n); got != want {
			t.Errorf("FormatBytes(%d) = %q", n, got)
		}
	}
}

func need(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

// module writes a port module for the unit in root (the manifest only: a capture needs no more).
func module(t *testing.T, root string, lang core.Lang, exports ...core.Export) string {
	t.Helper()
	dir := filepath.Join(root, "port")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Root: "..", Unit: exports[0].File, Language: lang, ModuleName: "lib-go", Exports: exports}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func noRawFiles(t *testing.T, dir string) {
	t.Helper()
	entries, _ := os.ReadDir(runsDir(dir))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".raw.jsonl") || strings.HasPrefix(e.Name(), "hook-") {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}

// from_tests.rs `js_hook_deduplicates_repeated_calls`.
func TestJSHookDeduplicatesRepeatedCalls(t *testing.T) {
	need(t, "node")
	root, _, exports := unit(t, lib)
	write(t, filepath.Join(root, "package.json"), `{"type":"module"}`)
	write(t, filepath.Join(root, "test.ts"), "import { add } from './lib.ts'\nfor (let i = 0; i < 100000; i++) add(1, 2)\nfor (let i = 0; i < 10; i++) add(1, 100 + i)\n")
	dir := module(t, root, core.LangTS, exports...)
	c, stats, err := run(dir, []string{"node", "test.ts"}, defaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !c.TestsPassed || stats.lines != 11 || c.PerFunction["add"] != 11 || c.StoppedAtBytes != 0 || c.CappedNotice() != "" {
		t.Errorf("%+v %+v", c, stats)
	}
	if read(t, filepath.Join(root, "lib.ts")) != lib {
		t.Error("lib.ts was not given back")
	}
	noRawFiles(t, dir)
}

const pyLib = "def add(a: int, b: int) -> int:\n    return a + b\n"

func pyUnit(t *testing.T, test string) (root, dir string) {
	t.Helper()
	root = t.TempDir()
	write(t, filepath.Join(root, "lib.py"), pyLib)
	write(t, filepath.Join(root, "test_lib.py"), test)
	return root, module(t, root, core.LangPython, export("add", "lib.py"))
}

// from_tests.rs `python_hook_deduplicates_repeated_calls`.
func TestPythonHookDeduplicatesRepeatedCalls(t *testing.T) {
	need(t, "python3")
	_, dir := pyUnit(t, "from lib import add\nfor _ in range(100000):\n    add(1, 2)\nfor i in range(10):\n    add(1, 100 + i)\n")
	c, stats, err := run(dir, []string{"python3", "test_lib.py"}, defaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !c.TestsPassed || stats.lines != 11 || c.PerFunction["add"] != 11 || c.StoppedAtBytes != 0 {
		t.Errorf("%+v %+v", c, stats)
	}
	noRawFiles(t, dir)
}

// from_tests.rs `the_python_hook_captures_an_enum_member_argument_as_its_value`: the original is
// called again with what the hook captured, which takes the member's value.
func TestPythonHookCapturesAnEnumMemberArgumentAsItsValue(t *testing.T) {
	need(t, "python3")
	_, dir := pyUnit(t, "import enum\nfrom lib import add\n\nclass Level(enum.IntEnum):\n    HIGH = 2\n\nclass Color(str, enum.Enum):\n    RED = 'red'\n\nadd(Level.HIGH, b=Level.HIGH)\nadd(Color.RED, Color.RED)\n")
	c, _, err := run(dir, []string{"python3", "test_lib.py"}, defaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Remove()
	got := read(t, c.Inputs)
	for _, want := range []string{`"args":[2,2]`, `"args":["red","red"]`} {
		if !strings.Contains(strings.ReplaceAll(got, ", ", ","), want) && !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(got, ", ", ","), ": ", ":"), want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
}

// from_tests.rs `python_hook_keeps_forked_worker_calls_once`.
func TestPythonHookKeepsForkedWorkerCallsOnce(t *testing.T) {
	need(t, "python3")
	if runtime.GOOS == "windows" {
		t.Skip("fork")
	}
	_, dir := pyUnit(t, "import multiprocessing\nfrom lib import add\nadd(1, 2)\np = multiprocessing.get_context('fork').Process(target=add, args=(3, 4))\np.start()\np.join()\nassert p.exitcode == 0\nadd(5, 6)\n")
	c, stats, err := run(dir, []string{"python3", "test_lib.py"}, defaultMaxBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !c.TestsPassed || stats.lines != 3 || c.PerFunction["add"] != 3 {
		t.Errorf("%+v %+v", c, stats)
	}
}

// from_tests.rs `capture_stops_at_byte_cap_and_reports_it`.
func TestCaptureStopsAtTheByteCapAndReportsIt(t *testing.T) {
	const capBytes = 4096
	check := func(c *Capture, stats rawStats) {
		t.Helper()
		if !c.TestsPassed || stats.bytes > capBytes+64 || stats.lines == 0 || stats.lines >= 500 || c.StoppedAtBytes != capBytes ||
			c.CappedNotice() != "capture stopped at 4 KiB: later calls were not sampled" {
			t.Errorf("%+v %+v", c, stats)
		}
	}
	if _, err := exec.LookPath("node"); err == nil {
		root := t.TempDir()
		write(t, filepath.Join(root, "lib.ts"), "export function echo(s: string): string {\n  return s\n}\n")
		write(t, filepath.Join(root, "package.json"), `{"type":"module"}`)
		write(t, filepath.Join(root, "test.ts"), "import { echo } from './lib.ts'\nfor (let i = 0; i < 500; i++) echo('item-' + String(i).padStart(4, '0') + '-xxxxxxxxxxxxxxxxxxxx')\n")
		dir := module(t, root, core.LangTS, export("echo", "lib.ts"))
		c, stats, err := run(dir, []string{"node", "test.ts"}, capBytes)
		if err != nil {
			t.Fatal(err)
		}
		check(c, stats)
	}
	if _, err := exec.LookPath("python3"); err == nil {
		root := t.TempDir()
		write(t, filepath.Join(root, "lib.py"), "def echo(s: str) -> str:\n    return s\n")
		write(t, filepath.Join(root, "test_cap.py"), "from lib import echo\nfor i in range(500):\n    echo(f'item-{i:04d}-xxxxxxxxxxxxxxxxxxxx')\n")
		dir := module(t, root, core.LangPython, export("echo", "lib.py"))
		c, stats, err := run(dir, []string{"python3", "test_cap.py"}, capBytes)
		if err != nil {
			t.Fatal(err)
		}
		check(c, stats)
	}
}

// recording.rs `concurrent_python_from_tests_captures_isolate_each_runs_calls_and_leave_no_raw_file`.
func TestConcurrentPythonCapturesKeepEachRunsCallsApart(t *testing.T) {
	need(t, "python3")
	wait := "deadline = time.monotonic() + 5.0\nwhile not pathlib.Path('%s.ready').exists() and time.monotonic() < deadline:\n    time.sleep(0.01)\n"
	root, dir := pyUnit(t, "")
	write(t, filepath.Join(root, "test_a.py"), "import pathlib, time\nfrom lib import add\npathlib.Path('a.ready').write_text('1')\n"+fmt.Sprintf(wait, "b")+"add(101, 0)\ntime.sleep(0.05)\nadd(102, 0)\n")
	write(t, filepath.Join(root, "test_b.py"), "import pathlib, time\nfrom lib import add\npathlib.Path('b.ready').write_text('1')\n"+fmt.Sprintf(wait, "a")+"add(201, 0)\ntime.sleep(0.05)\nadd(202, 0)\n")
	type result struct {
		c   *Capture
		err error
	}
	results := make(chan result, 2)
	for _, test := range []string{"test_a.py", "test_b.py"} {
		go func() {
			c, err := Run(dir, []string{"python3", test})
			results <- result{c, err}
		}()
	}
	var texts []string
	for range 2 {
		r := <-results
		if r.err != nil || !r.c.TestsPassed {
			t.Fatalf("%v %+v", r.err, r.c)
		}
		texts = append(texts, read(t, r.c.Inputs))
	}
	for _, text := range texts {
		a := strings.Contains(text, "[101, 0]") && strings.Contains(text, "[102, 0]")
		b := strings.Contains(text, "[201, 0]") && strings.Contains(text, "[202, 0]")
		if a == b || strings.Count(text, "\n") != 2 {
			t.Errorf("one run's calls only, both of them:\n%s", text)
		}
	}
	noRawFiles(t, dir)
}

// recording.rs `failed_from_tests_spawn_leaves_no_raw_capture_file`.
func TestATestCommandThatIsNotThereLeavesNoRawFile(t *testing.T) {
	need(t, "python3")
	_, dir := pyUnit(t, "")
	_, err := Run(dir, []string{"go-anything-no-such-test-runner-xyz"})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("%v", err)
	}
	noRawFiles(t, dir)
}
