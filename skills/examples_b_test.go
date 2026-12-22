package skills_test

// Runnable examples for the guides of snippets_b_test.go, standard library only. Each test holds the
// original's behavior, shows that the port a hurried reader would write breaks it, and that the
// guide's own code keeps it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"
)

// verify-session-restore: one bad window costs one window, a file cut in half falls back to the copy
// before it, and a user who closed everything stays with nothing.
func TestExampleVerifySessionRestore(t *testing.T) {
	previous := `{"windows":[{"id":"old","path":"/old"}]}`
	cases := []struct {
		name    string
		newest  string
		want    []string
		dropped int
	}{
		{"one entry of another shape", `{"windows":[{"id":"a","path":"/a","draft":"x"},{"id":7},{"id":"c"}]}`, []string{"a", "c"}, 1},
		{"cut by a crash", `{"windows":[{"id":"a","path":"/a"},{"id":"b"`, []string{"old"}, 0},
		{"everything was closed", `{"windows":[]}`, nil, 0},
	}
	// The hurried port: one Unmarshal for the whole file, and the older copy when nothing came out.
	broken := func(copies ...string) (ids []string) {
		for _, raw := range copies {
			var file struct{ Windows []SessionWindow }
			if json.Unmarshal([]byte(raw), &file) == nil && len(file.Windows) > 0 {
				for _, w := range file.Windows {
					ids = append(ids, w.ID)
				}
				return ids
			}
		}
		return nil
	}
	wrong := 0
	for _, tc := range cases {
		if !slices.Equal(broken(tc.newest, previous), tc.want) {
			wrong++
		}
		windows, dropped, err := restoreSession([]byte(tc.newest), []byte(previous))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		var ids []string
		for _, w := range windows {
			ids = append(ids, w.ID)
		}
		if !slices.Equal(ids, tc.want) || len(dropped) != tc.dropped {
			t.Errorf("%s: windows %v, dropped %v; want %v and %d dropped", tc.name, ids, dropped, tc.want, tc.dropped)
		}
	}
	if wrong != 2 {
		t.Fatalf("the hurried port was wrong in %d cases, want 2 (the bad entry and the empty session)", wrong)
	}
	if _, _, err := restoreSession([]byte("{"), nil); err == nil {
		t.Error("no readable copy must be an error")
	}

	// An autosave before the restore must not reach the file.
	disk := "good session"
	saver := &SessionSaver{Write: func(b []byte) error { disk = string(b); return nil }}
	if err := saver.Save([]byte("empty")); !errors.Is(err, errNotRestored) || disk != "good session" {
		t.Fatalf("an early save gave %v and left %q", err, disk)
	}
	saver.Restored()
	if err := saver.Save([]byte("new")); err != nil || disk != "new" {
		t.Fatalf("a save after the restore gave %v and left %q", err, disk)
	}
}

// verify-profile-isolation: different profiles have different folders, on a disk that ignores case
// too, and a child's environment is its own.
func TestExampleVerifyProfileIsolation(t *testing.T) {
	profiles := []string{"work", "Work", "a/b", "a_b", "a b", "../work", "müller", "m_ller"}
	collisions := func(folder func(string) string) int {
		seen, n := map[string]bool{}, 0
		for _, p := range profiles {
			key := strings.ToLower(folder(p))
			if seen[key] {
				n++
			}
			seen[key] = true
		}
		return n
	}
	broken := func(p string) string {
		return strings.NewReplacer("/", "_", " ", "_", "ü", "_", "..", "").Replace(p)
	}
	if collisions(broken) == 0 {
		t.Fatal("expected a plain replace to give two profiles one folder")
	}
	fixed := func(p string) string {
		folder, err := profileFolder(p)
		if err != nil {
			t.Fatal(err)
		}
		if folder != filepath.Base(folder) || strings.HasPrefix(folder, ".") {
			t.Fatalf("%q leaves its place as %q", p, folder)
		}
		return folder
	}
	if n := collisions(fixed); n != 0 {
		t.Errorf("%d profiles share a folder", n)
	}
	for _, bad := range []string{"", ".", ".."} {
		if _, err := profileFolder(bad); err == nil {
			t.Errorf("profile %q was accepted", bad)
		}
	}

	base := append(make([]string, 0, 8), "PATH=/bin") // spare capacity, as after a few appends
	first, second := append(base, "APP_PROFILE=one"), append(base, "APP_PROFILE=two")
	if first[1] == "APP_PROFILE=one" || second[1] != "APP_PROFILE=two" {
		t.Fatal("expected two appends to one slice to share the last entry")
	}
	first, second = childEnv(base, "one"), childEnv(base, "two")
	if first[1] != "APP_PROFILE=one" || second[1] != "APP_PROFILE=two" {
		t.Errorf("child environments %v and %v", first, second)
	}
}

// verify-idle-work: a closed channel does not spin, and a batch is due a fixed time after its first
// item. An hour with nothing to do passes in fake time.
func TestExampleVerifyIdleWork(t *testing.T) {
	closed := make(chan string)
	close(closed)
	spins := 0
	for spins < 1000 { // the hurried port has no such limit
		select {
		case v := <-closed:
			if v == "" {
				spins++
			}
			continue
		default:
		}
		break
	}
	if spins != 1000 {
		t.Fatalf("expected a closed channel to be ready every time, was ready %d times", spins)
	}
	open := make(chan string, 2)
	open <- "x"
	open <- "y"
	close(open)
	var got []string
	mergeStreams(closed, open, func(s string) { got = append(got, s) })
	if !slices.Equal(got, []string{"x", "y"}) {
		t.Errorf("merged %q", got)
	}

	// What each batcher does with two items, the first after an idle hour and a half second.
	type flushed struct {
		at    time.Duration
		items int
	}
	run := func(batch func(<-chan string, time.Duration, func([]string))) (calls []flushed) {
		synctest.Test(t, func(t *testing.T) {
			start, in := time.Now(), make(chan string)
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				batch(in, time.Second, func(items []string) {
					calls = append(calls, flushed{time.Since(start), len(items)})
				})
			}()
			time.Sleep(time.Hour + 500*time.Millisecond)
			in <- "first"
			time.Sleep(600 * time.Millisecond)
			in <- "second"
			time.Sleep(10 * time.Second)
			close(in)
			wg.Wait()
		})
		return calls
	}
	broken := func(in <-chan string, delay time.Duration, flush func([]string)) {
		ticker := time.NewTicker(delay)
		defer ticker.Stop()
		var pending []string
		for {
			select {
			case item, ok := <-in:
				if !ok {
					return
				}
				pending = append(pending, item)
			case <-ticker.C:
				flush(pending)
				pending = nil
			}
		}
	}
	want := []flushed{{time.Hour + 1500*time.Millisecond, 2}} // the second item does not start the wait again
	if calls := run(broken); len(calls) < 3600 {
		t.Fatalf("expected the ticker to work through the idle hour, it flushed %d times", len(calls))
	}
	if calls := run(batchByDelay); !slices.Equal(calls, want) {
		t.Errorf("flushes %v, want %v", calls, want)
	}
}

// verify-native-install: platform names of other ecosystems, and a file that is there but does not start.
func TestExampleVerifyNativeInstall(t *testing.T) {
	for _, tc := range []struct{ os, arch, want string }{
		{"win32", "x64", "windows-amd64"},
		{"Windows", "AMD64", "windows-amd64"},
		{"linux", "aarch64", "linux-arm64"},
		{"darwin", "arm64", "darwin-arm64"},
	} {
		if broken := tc.os + "-" + tc.arch; tc.os != "darwin" && broken == tc.want {
			t.Fatalf("expected the names as given to be wrong for %s", broken)
		}
		if got, err := libraryTarget(tc.os, tc.arch, false); err != nil || got != tc.want {
			t.Errorf("%s %s: %q %v, want %q", tc.os, tc.arch, got, err, tc.want)
		}
	}
	for _, bad := range []struct {
		os, arch string
		musl     bool
	}{{"linux", "riscv64", false}, {"freebsd", "x64", false}, {"linux", "x64", true}} {
		if got, err := libraryTarget(bad.os, bad.arch, bad.musl); err == nil {
			t.Errorf("%+v: guessed %q", bad, got)
		}
	}

	if runtime.GOOS == "windows" {
		t.Skip("the start failures below are those of Unix systems")
	}
	dir := t.TempDir()
	file := func(name, text string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	broken := func(_ string, err error) string {
		if errors.Is(err, fs.ErrNotExist) {
			return "not installed"
		}
		return "failed"
	}
	loader := file("loader", "#!/no/such/loader\n", 0o755)
	if err := exec.Command(loader).Run(); broken(loader, err) != "not installed" {
		t.Fatalf("expected the system to say that a present file does not exist, got %v", err)
	}
	for path, want := range map[string]string{
		loader:                               "present, but its loader is missing",
		filepath.Join(dir, "gone"):           "not installed",
		file("other", "\x00\x01\x02", 0o755): "built for another system",
		file("mode", "#!/bin/sh\n", 0o644):   "not executable",
	} {
		if got := explainStartFailure(path, exec.Command(path).Run()); !strings.HasPrefix(got, want) {
			t.Errorf("%s: %q, want %q", filepath.Base(path), got, want)
		}
	}
}

// port-agent-tools: pieces of two calls arrive mixed, a prefix of the arguments can be valid JSON, and
// a retry after a timeout must not repeat the effect.
func TestExamplePortAgentTools(t *testing.T) {
	deltas := []ToolDelta{
		{Index: 0, ID: "c1", Name: "pay", Args: "12"},
		{Index: 1, ID: "c2", Name: "list"},
		{Index: 0, Args: "3"},
	}
	broken := func() (ran []string) { // runs a call as soon as its arguments parse
		args := map[int]string{}
		for _, d := range deltas {
			if args[d.Index] += d.Args; json.Valid([]byte(args[d.Index])) {
				ran = append(ran, args[d.Index])
			}
		}
		return ran
	}
	if ran := broken(); len(ran) == 0 || ran[0] != "12" {
		t.Fatalf("expected the hurried port to pay 12 on its way to 123, it ran %v", ran)
	}
	calls, err := assembleToolCalls(deltas, true)
	if err != nil || len(calls) != 2 || string(calls[0].Args) != "123" || calls[1].ID != "c2" || string(calls[1].Args) != "{}" {
		t.Fatalf("calls %+v, %v", calls, err)
	}
	if calls, err := assembleToolCalls(deltas, false); err == nil {
		t.Errorf("a stream that broke off gave %+v", calls)
	}
	for _, bad := range [][]ToolDelta{{{Index: 3}}, {{Index: -1}}, {{Index: 0, Args: `{"path":`}}} {
		if calls, err := assembleToolCalls(bad, true); err == nil {
			t.Errorf("%+v gave %+v", bad, calls)
		}
	}

	sent := 0
	send := func() (string, error) { // the effect happens and the answer is lost
		sent++
		return "", context.DeadlineExceeded
	}
	for range 3 {
		_, _ = send()
	}
	if sent != 3 {
		t.Fatal("expected a plain retry to repeat the effect")
	}
	sent = 0
	ledger := &EffectLedger{runs: map[string]*string{}}
	if _, err := ledger.Once("c1", send); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first try: %v", err)
	}
	if _, err := ledger.Once("c1", send); !errors.Is(err, errOutcomeUnknown) || sent != 1 {
		t.Errorf("the retry gave %v and the effect ran %d times", err, sent)
	}
	ok := func() (string, error) { sent++; return fmt.Sprint("receipt ", sent), nil }
	first, _ := ledger.Once("c2", ok)
	again, err := ledger.Once("c2", ok)
	other, _ := ledger.Once("c3", ok) // the same arguments, meant twice
	if err != nil || first != again || other == first || sent != 3 {
		t.Errorf("%q, %q, %q after %d effects, %v", first, again, other, sent, err)
	}
}

// fullDisk accepts some bytes and then fails, as a disk without space.
type fullDisk struct {
	bytes.Buffer
	space int
}

var errDiskFull = errors.New("no space left on device")

func (d *fullDisk) Write(p []byte) (int, error) {
	if d.Len()+len(p) > d.space {
		return 0, errDiskFull
	}
	return d.Buffer.Write(p)
}

// verify-async-writes: the caller reuses its buffer, and the failure comes after the call that caused it.
func TestExampleVerifyAsyncWrites(t *testing.T) {
	produce := func(w io.Writer) {
		line := make([]byte, 0, 16)
		for i := range 100 {
			line = fmt.Appendf(line[:0], "line %03d\n", i)
			if _, err := w.Write(line); err != nil {
				return
			}
		}
	}
	var want bytes.Buffer
	produce(&want)

	// The hurried port keeps the caller's slice until it writes.
	var kept [][]byte
	produce(writerFunc(func(p []byte) (int, error) { kept = append(kept, p); return len(p), nil }))
	if bytes.Equal(bytes.Join(kept, nil), want.Bytes()) {
		t.Fatal("expected kept slices to change while they wait")
	}
	disk := &fullDisk{space: 1 << 20}
	w := newAsyncWriter(disk, 4)
	produce(w)
	if err := w.Close(); err != nil || !bytes.Equal(disk.Bytes(), want.Bytes()) {
		t.Errorf("err %v, wrote %d of %d bytes", err, disk.Len(), want.Len())
	}

	// The buffer hides a full disk until the flush: only Close can tell.
	w = newAsyncWriter(&fullDisk{space: 10}, 4)
	produce(w)
	if err := w.Close(); !errors.Is(err, errDiskFull) {
		t.Errorf("Close on a full disk gave %v", err)
	}
	// With more than the buffer holds, a producer that never stops must hear of it, not wait for ever.
	w = newAsyncWriter(&fullDisk{space: 10}, 1)
	var err error
	for i := 0; err == nil && i < 100_000; i++ {
		_, err = w.Write(make([]byte, 1024))
	}
	if !errors.Is(err, errDiskFull) || !errors.Is(w.Close(), errDiskFull) {
		t.Errorf("a later Write gave %v", err)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// port-kafka-consumer: the commit moves only past messages that are all finished, over gaps in the
// offsets too, and never for an assignment that is over.
func TestExamplePortKafkaConsumer(t *testing.T) {
	delivered := []int64{10, 11, 14, 15} // 12 and 13 were compacted away
	finishOrder := []int64{11, 10, 15, 14}
	want := []int64{0, 12, 0, 16} // the commit after each one, 0 for none

	// A crash after any step must not lose a delivered message that was not finished.
	lost := func(commits []int64) int {
		n, committed, done := 0, int64(0), map[int64]bool{}
		for i, offset := range finishOrder {
			done[offset] = true
			committed = max(committed, commits[i])
			for _, d := range delivered {
				if d < committed && !done[d] {
					n++
				}
			}
		}
		return n
	}
	var highest []int64
	for _, offset := range finishOrder {
		highest = append(highest, offset+1)
	}
	if lost(highest) == 0 {
		t.Fatal("expected committing the highest finished offset to lose a message")
	}

	var tracker PartitionTracker
	generation := tracker.Assign()
	for _, offset := range delivered {
		tracker.Delivered(offset)
	}
	var commits []int64
	for _, offset := range finishOrder {
		commit, move := tracker.Finished(generation, offset)
		if move != (commit != 0) {
			t.Fatalf("offset %d: commit %d, move %v", offset, commit, move)
		}
		commits = append(commits, commit)
	}
	if !slices.Equal(commits, want) || lost(commits) != 0 {
		t.Errorf("commits %v, want %v; lost %d", commits, want, lost(commits))
	}

	old := tracker.Assign()
	tracker.Delivered(16)
	tracker.Assign() // the partition went away and came back
	tracker.Delivered(16)
	if commit, move := tracker.Finished(old, 16); move {
		t.Errorf("a message of an earlier assignment committed %d", commit)
	}
}

// verify-file-identity: a save by rename gives the same path another file, and one file has many paths.
func TestExampleVerifyFileIdentity(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("app.log", "one\n")
	open, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	readUpTo := int64(4)
	broken := func() FileChange { // looks at the size only
		if info, err := os.Stat(path); err != nil || info.Size() < readUpTo {
			return FileTruncated
		}
		return FileSame
	}
	check := func(step string, want FileChange) {
		t.Helper()
		if got, err := compareWithOpen(path, open, readUpTo); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", step, got, err, want)
		}
	}
	check("nothing happened", FileSame)
	write("app.log", "one\ntwo\n")
	check("appended", FileSame)
	write("app.log", "1\n")
	check("cut in place", FileTruncated)
	write("next", "another file\n")
	if err := os.Rename(filepath.Join(dir, "next"), path); err != nil {
		t.Skipf("this system does not replace an open file: %v", err)
	}
	if broken() != FileSame {
		t.Fatal("expected the size alone to miss a replacement that is larger")
	}
	check("saved by rename", FileReplaced)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check("deleted", FileGone)

	write("real", "x")
	write("other", "x")
	real, link, hard := filepath.Join(dir, "real"), filepath.Join(dir, "link"), filepath.Join(dir, "hard")
	if err := errors.Join(os.Symlink(real, link), os.Link(real, hard)); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if filepath.Clean(real) == filepath.Clean(link) {
		t.Fatal("expected the paths to differ")
	}
	names := map[string]bool{real: true, link: true, hard: true, filepath.Join(dir, "other"): false}
	if upper := filepath.Join(dir, "REAL"); fileExists(upper) { // a disk that ignores case
		names[upper] = true
	}
	for name, want := range names {
		if got, err := sameTarget(real, name); err != nil || got != want {
			t.Errorf("%s: same %v %v, want %v", filepath.Base(name), got, err, want)
		}
	}
}

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }

type trimPlugin struct{ calls int }

func (p *trimPlugin) Name() string { return "trim" }
func (p *trimPlugin) BeforeSave(doc string) (string, error) {
	p.calls++
	switch doc {
	case "panic":
		panic("bad rule")
	case "fail":
		return "half", errors.New("no parser")
	}
	return strings.TrimSpace(doc), nil
}

type plainPlugin struct{}

func (plainPlugin) Name() string { return "plain" }

// timedPlugin is a host's wrapper: it embeds the plugin, so it has only the methods of HostPlugin.
type timedPlugin struct{ HostPlugin }

type unwrappingPlugin struct{ HostPlugin }

func (p unwrappingPlugin) Unwrap() HostPlugin { return p.HostPlugin }

// port-plugin-contracts: an optional hook survives a wrapper, and a plugin that fails or panics leaves
// the document as it was.
func TestExamplePortPluginContracts(t *testing.T) {
	trim := &trimPlugin{}
	if _, ok := any(timedPlugin{trim}).(BeforeSaveHook); ok {
		t.Fatal("expected a wrapper by embedding to hide the optional hook")
	}
	for _, p := range []HostPlugin{trim, unwrappingPlugin{trim}, unwrappingPlugin{unwrappingPlugin{trim}}} {
		if out, err := runBeforeSave(p, " x "); err != nil || out != "x" {
			t.Errorf("%T: %q %v", p, out, err)
		}
	}
	if trim.calls != 3 {
		t.Errorf("the hook ran %d times, want 3", trim.calls)
	}
	if out, err := runBeforeSave(plainPlugin{}, " x "); err != nil || out != " x " {
		t.Errorf("without the hook: %q %v", out, err)
	}
	for doc, want := range map[string]string{"panic": "plugin trim panicked: bad rule", "fail": "plugin trim: no parser"} {
		if out, err := runBeforeSave(trim, doc); err == nil || err.Error() != want || out != doc {
			t.Errorf("%s: %q %v", doc, out, err)
		}
	}

	brokenVersion := func(host, wanted string) bool { return host >= wanted }
	wrong := 0
	for _, tc := range []struct {
		host, wanted string
		want         bool
	}{{"1.10", "1.9", true}, {"1.9", "1.10", false}, {"2.5", "1.4", false}, {"1.4", "1.4", true}} {
		if brokenVersion(tc.host, tc.wanted) != tc.want {
			wrong++
		}
		if got, err := hostSupports(tc.host, tc.wanted); err != nil || got != tc.want {
			t.Errorf("host %s for %s: %v %v", tc.host, tc.wanted, got, err)
		}
	}
	if wrong == 0 {
		t.Fatal("expected versions compared as text to be wrong")
	}
	if _, err := hostSupports("1.10", "latest"); err == nil {
		t.Error("a version without numbers was accepted")
	}
}

// port-command-routing: a built-in command wins over an alias, the longest command wins, and an alias
// that leads to itself ends.
func TestExamplePortCommandRouting(t *testing.T) {
	r := CommandRouter{
		Commands: map[string]bool{"remote": true, "remote add": true, "status": true},
		Aliases:  map[string][]string{"ra": {"remote", "add", "--fetch"}, "r": {"ra"}, "status": {"remote"}, "x": {"y"}, "y": {"x"}},
	}
	cases := []struct {
		args    string
		command string
		rest    []string
		err     string
	}{
		{"remote add origin", "remote add", []string{"origin"}, ""},
		{"remote show", "remote", []string{"show"}, ""},
		{"r origin", "remote add", []string{"--fetch", "origin"}, ""},
		{"status -s", "status", []string{"-s"}, ""},
		{"x", "", nil, `alias "x" leads back to itself`},
		{"stat", "", nil, `unknown command "stat"`},
		{"", "", nil, "no command given"},
	}
	broken := func(args []string) (string, []string) { // aliases first, one word, one expansion
		if len(args) == 0 {
			return "", nil
		}
		if expansion, ok := r.Aliases[args[0]]; ok {
			args = append(slices.Clone(expansion), args[1:]...)
		}
		return args[0], args[1:]
	}
	wrong := 0
	for _, tc := range cases {
		args := strings.Fields(tc.args)
		if command, rest := broken(args); command != tc.command || !slices.Equal(rest, tc.rest) {
			wrong++
		}
		command, rest, err := r.Resolve(args)
		if command != tc.command || !slices.Equal(rest, tc.rest) || errText(err) != tc.err {
			t.Errorf("%q: %q %q %v", tc.args, command, rest, err)
		}
	}
	if wrong < 4 {
		t.Fatalf("expected the hurried router to be wrong at least 4 times, was %d", wrong)
	}
	if got := r.Aliases["ra"]; !slices.Equal(got, []string{"remote", "add", "--fetch"}) {
		t.Errorf("an alias was changed by its use: %q", got)
	}

	names := []string{"status", "stash", "stage", "st-all", "commit"}
	for typed, want := range map[string]string{"com": "commit", "status": "status", "stas": "stash"} {
		if got, err := expandAbbreviation(names, typed); err != nil || got != want {
			t.Errorf("%s: %q %v", typed, got, err)
		}
	}
	if _, err := expandAbbreviation(names, "sta"); errText(err) != `"sta" is ambiguous: stage, stash, status` {
		t.Errorf("sta: %v", err)
	}
	if _, err := expandAbbreviation(names, ""); err == nil {
		t.Error("an empty word was taken for an abbreviation")
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// verify-text-positions: UTF-16 columns, as JavaScript and LSP count them.
func TestExampleVerifyTextPositions(t *testing.T) {
	line := "aé😀z" // 1, 2, 4 and 1 bytes; 1, 1, 2 and 1 units
	want := map[int]int{0: 0, 1: 1, 2: 3, 3: 3, 4: 7, 5: 8, 99: 8}
	runes := func(units int) int { return len(string([]rune(line)[:min(units, utf8.RuneCountInString(line))])) }
	wrong := 0
	for units, offset := range want {
		if runes(units) != offset {
			wrong++
		}
		if got := byteOffset(line, units); got != offset {
			t.Errorf("unit %d: byte %d, want %d", units, got, offset)
		}
	}
	if wrong == 0 {
		t.Fatal("expected counting runes to be wrong after an emoji")
	}
	for offset := range line {
		if back := byteOffset(line, utf16Column(line, offset)); back != offset {
			t.Errorf("byte %d came back as %d", offset, back)
		}
	}
	if got := utf16Column(line, len(line)); got != 5 {
		t.Errorf("the line has %d units, want 5", got)
	}

	text := "a\r\nb\rc\n"
	if n := len(strings.Split(text, "\n")); n == 4 {
		t.Fatal("expected a split on \\n to miss the lone \\r")
	}
	if got := lineStarts(text); !slices.Equal(got, []int{0, 3, 5, 7}) {
		t.Errorf("line starts %v", got)
	}
}

// port-editor-behavior: positions of several edits are all in the old text, the caret stays with its
// surroundings, and undo groups follow place and kind, not only time.
func TestExamplePortEditorBehavior(t *testing.T) {
	old := "one two three"
	edits := []TextEdit{{8, 13, "3"}, {0, 3, "first"}, {4, 4, "and "}}
	broken := old
	for _, e := range []TextEdit{edits[1], edits[2], edits[0]} {
		broken = broken[:e.From] + e.Text + broken[min(e.To, len(broken)):]
	}
	want := "first and two 3"
	if broken == want {
		t.Fatal("expected edits applied one after the other to land in the wrong place")
	}
	for _, tc := range []struct {
		caret int
		after bool
		want  int
	}{
		{0, false, 0},   // before everything
		{3, false, 5},   // at the end of a word that was replaced
		{2, false, 0},   // inside it: its start
		{4, false, 6},   // where "and " goes in: before it
		{4, true, 10},   // or after it
		{7, false, 13},  // later text moves by all that came before
		{13, false, 15}, // the end stays the end
	} {
		got, caret, err := applyEdits(old, edits, tc.caret, tc.after)
		if err != nil || got != want || caret != tc.want {
			t.Errorf("caret %d: %q, %d, %v; want %q, %d", tc.caret, got, caret, err, want, tc.want)
		}
	}
	if _, _, err := applyEdits(old, []TextEdit{{0, 5, ""}, {4, 6, ""}}, 0, false); err == nil {
		t.Error("overlapping edits were applied")
	}
	if _, _, err := applyEdits(old, []TextEdit{{0, 99, ""}}, 0, false); err == nil {
		t.Error("an edit past the end was applied")
	}

	at := func(ms int) time.Time { return time.UnixMilli(int64(ms)) }
	typing := []EditRecord{
		{Kind: "type", Start: 0, End: 1, At: at(0)},
		{Kind: "type", Start: 1, End: 2, At: at(100)},
		{Kind: "type", Start: 9, End: 10, At: at(200)}, // another place
		{Kind: "delete", Start: 10, End: 9, At: at(300)},
		{Kind: "type", Start: 9, End: 10, At: at(400), Composition: 1},
		{Kind: "type", Start: 9, End: 11, At: at(9000), Composition: 1}, // still composing
		{Kind: "type", Start: 11, End: 12, At: at(9100)},
	}
	steps := func(same func(prev, next EditRecord) bool) int {
		n := 1
		for i := 1; i < len(typing); i++ {
			if !same(typing[i-1], typing[i]) {
				n++
			}
		}
		return n
	}
	byTime := func(prev, next EditRecord) bool { return next.At.Sub(prev.At) <= 500*time.Millisecond }
	if n := steps(byTime); n == 5 {
		t.Fatal("expected grouping by time alone to be wrong")
	}
	if n := steps(func(p, n EditRecord) bool { return sameUndoStep(p, n, 500*time.Millisecond) }); n != 5 {
		t.Errorf("%d undo steps, want 5", n)
	}
}

// verify-audio-cuts: lengths come from rounded positions, so they add up, and a fade has one gain per
// frame.
func TestExampleVerifyAudioCuts(t *testing.T) {
	if seconds := 0.29; int(seconds*100) == 29 {
		t.Fatal("expected a cut-off product to lose a frame")
	}
	if got := frameAt(29, 100, 100); got != 29 {
		t.Errorf("0.29 s at 100 Hz is frame %d", got)
	}
	if got := frameAt(1, 24, 44100); got != 1838 { // 1837.5
		t.Errorf("1/24 s at 44100 Hz is frame %d, want the half rounded up to 1838", got)
	}
	// One second in 24 parts at 44100 Hz: 1837.5 frames each.
	var cuts []int64
	for i := range int64(24*60 + 1) {
		cuts = append(cuts, i)
	}
	total := int64(60 * 44100)
	var broken int64
	for range 24 * 60 {
		broken += int64(math.Round(44100.0 / 24))
	}
	if broken == total {
		t.Fatal("expected rounded lengths to drift")
	}
	var sum int64
	for i, n := range segmentFrames(cuts, 24, 44100) {
		if sum += n; n != 1837 && n != 1838 {
			t.Fatalf("segment %d has %d frames", i, n)
		}
	}
	if sum != total {
		t.Errorf("the segments have %d frames, the timeline %d", sum, total)
	}

	// Left is 1 throughout, right is -1: a fade must keep both, and the clips one apart in time.
	clip := func(frames int) (out []float32) {
		for range frames {
			out = append(out, 1, -1)
		}
		return out
	}
	brokenFade := func(a, b []float32, n int) (out []float32) {
		for i := range n { // a gain for each number, and each curve from its own index
			out = append(out, a[len(a)-n+i]*(1-float32(i)/float32(n))+b[i]*float32(i+1)/float32(n))
		}
		return out
	}
	flat := func(samples []float32) bool {
		for i, v := range samples {
			if want := []float32{1, -1}[i%2]; math.Abs(float64(v-want)) > 1e-6 {
				return false
			}
		}
		return true
	}
	if flat(brokenFade(clip(8), clip(8), 8)) {
		t.Fatal("expected the hurried fade to change a constant sound")
	}
	out, err := crossfade(clip(8), clip(10), 4, 2)
	if err != nil || len(out) != 2*(8+10-4) || !flat(out) {
		t.Errorf("%d numbers, %v: %v", len(out), err, out)
	}
	// The gain is that of the frame: a fade to silence gives left and right the same size.
	out, err = crossfade(clip(4), make([]float32, 8), 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(out); i += 2 {
		if out[i] != -out[i+1] {
			t.Errorf("frame %d: left %v, right %v", i/2, out[i], out[i+1])
		}
	}
	for _, bad := range [][]float32{clip(2), {1, 2, 3}} {
		if _, err := crossfade(bad, clip(8), 4, 2); err == nil {
			t.Errorf("a clip of %d numbers was accepted", len(bad))
		}
	}
	if out, err := crossfade(clip(1), clip(1), 0, 2); err != nil || len(out) != 4 {
		t.Errorf("without a fade: %v %v", out, err)
	}
}

// verify-buffer-reuse: a used frame comes back clean, a kept frame is a copy, and rows with different
// padding line up.
func TestExampleVerifyBufferReuse(t *testing.T) {
	paint := func(f *Frame) {
		for i := range f.Pix {
			f.Pix[i] = 0xff
		}
	}
	// The hurried pool, with one place so that the test does not depend on sync.Pool's choice.
	var place *Frame
	brokenGet := func(w, h int) *Frame {
		if place == nil {
			return &Frame{Width: w, Height: h, Pix: make([]byte, w*h*4)}
		}
		f := place
		f.Width, f.Height, f.Pix = w, h, f.Pix[:w*h*4]
		return f
	}
	place = brokenGet(4, 4)
	paint(place)
	cached := place.Pix // stored without a copy
	next := brokenGet(2, 2)
	if bytes.Count(next.Pix, []byte{0xff}) == 0 {
		t.Fatal("expected a used frame to hold old pixels")
	}
	if clear(next.Pix); bytes.Count(cached, []byte{0xff}) == len(cached) {
		t.Fatal("expected the next user of the memory to change the stored picture")
	}

	var pool FramePool
	for range 50 {
		big := pool.Get(4, 4)
		paint(big)
		kept := big.Keep()
		pool.Put(big)
		small := pool.Get(2, 2)
		if len(small.Pix) != 16 || bytes.Count(small.Pix, []byte{0}) != 16 {
			t.Fatalf("a new frame holds %v", small.Pix)
		}
		if bytes.Count(kept.Pix, []byte{0xff}) != 64 {
			t.Fatal("a kept frame changed after it was put back")
		}
		grown := pool.Get(8, 8)
		if len(grown.Pix) != 256 {
			t.Fatalf("a larger frame has %d bytes", len(grown.Pix))
		}
		pool.Put(small)
	}

	src := []byte{1, 2, 0, 3, 4, 0, 5, 6, 0} // 2 bytes a row, 1 of padding
	broken := make([]byte, 6)
	copy(broken, src)
	want := []byte{1, 2, 3, 4, 5, 6}
	if bytes.Equal(broken, want) {
		t.Fatal("expected one copy of the block to lean")
	}
	dst := make([]byte, 6)
	copyRows(dst, 2, src, 3, 2, 3)
	if !bytes.Equal(dst, want) {
		t.Errorf("rows %v, want %v", dst, want)
	}
	parts := []byte("aaaabbbb")
	if _ = append(parts[0:2:2], 'X'); string(parts) != "aaaabbbb" {
		t.Errorf("a part with its capacity cut wrote into the next: %s", parts)
	}
	if _ = append(parts[0:4], 'X'); string(parts) != "aaaaXbbb" {
		t.Error("expected append to a part to write into the next one")
	}
}

// verify-video-seeking: packets are in decode order, a keyframe can come before pictures that are shown
// earlier, and frame numbers survive the way to ticks and back.
func TestExampleVerifyVideoSeeking(t *testing.T) {
	// Shown as I0 B1 B2 P3 | B4 B5 I6 B7 B8 P9: B4 and B5 follow I6 in the file and need P3.
	packets := []Packet{{0, true}, {3, false}, {1, false}, {2, false}, {6, true}, {4, false}, {5, false}, {9, false}, {7, false}, {8, false}}
	broken := func(target int64) (start, show int) { // as if sorted by PTS, and the last keyframe
		show = sort.Search(len(packets), func(i int) bool { return packets[i].PTS > target }) - 1
		for i := 0; i <= show; i++ {
			if packets[i].Key {
				start = i
			}
		}
		return start, show
	}
	wrong := 0
	for target := range int64(10) {
		wantStart := 0
		if target >= 6 {
			wantStart = 4
		}
		if start, show := broken(target); show < 0 || packets[show].PTS != target || start != wantStart {
			wrong++
		}
		start, show, err := seekPlan(packets, target)
		if err != nil || packets[show].PTS != target || start != wantStart {
			t.Errorf("at %d: from packet %d to %d, %v", target, start, show, err)
		}
	}
	if wrong == 0 {
		t.Fatal("expected a search over the PTS of packets to be wrong")
	}
	if _, _, err := seekPlan(packets, -1); err == nil {
		t.Error("a time before the first picture gave a picture")
	}
	if _, _, err := seekPlan([]Packet{{5, false}}, 5); err == nil {
		t.Error("a stream without a keyframe gave a plan")
	}

	// 30000/1001 frames per second in milliseconds and in 1/90000.
	rate, lost := float64(30000), 0
	rate /= 1001
	for n := range int64(10_000) {
		if seconds := float64(n*3003) / 90000; int64(seconds*rate) != n {
			lost++
			if n < 15 {
				t.Errorf("the guide says that frame 15 is the first one lost, this is frame %d", n)
			}
		}
		if got := frameTicks(n, 30000, 1001, 90000); got != n*3003 {
			t.Fatalf("frame %d is at %d, want %d", n, got, n*3003)
		}
	}
	if lost == 0 {
		t.Fatal("expected float seconds to lose frames")
	}
	if a, b := frameTicks(1, 24, 1, 1000), frameTicks(2, 24, 1, 1000); a != 42 || b != 83 {
		t.Errorf("frames 1 and 2 at 24 per second are at %d and %d ms, want 42 and 83", a, b)
	}
}

// port-parallel-exports: results in the order of the input, the real error, the limit, and no half file.
func TestExamplePortParallelExports(t *testing.T) {
	jobs := []string{"a", "b", "c", "d"}
	// Each job ends only after the next one in the list, so they finish in reverse.
	ends := func() (done []chan struct{}) {
		for range len(jobs) + 1 {
			done = append(done, make(chan struct{}))
		}
		close(done[len(jobs)])
		return done
	}
	done := ends()
	var broken []string // appended as each one finishes; the channels order the writes
	for i, job := range jobs {
		go func() {
			<-done[i+1]
			broken = append(broken, strings.ToUpper(job))
			close(done[i])
		}()
	}
	<-done[0]
	if !slices.Equal(broken, []string{"D", "C", "B", "A"}) {
		t.Fatalf("expected appended results in the order the jobs finished, got %v", broken)
	}
	done = ends()
	got, err := exportAll(t.Context(), len(jobs), jobs, func(_ context.Context, job string) (string, error) {
		i := slices.Index(jobs, job)
		<-done[i+1]
		defer close(done[i])
		return strings.ToUpper(job), nil
	})
	if err != nil || !slices.Equal(got, []string{"A", "B", "C", "D"}) {
		t.Errorf("%v %v", got, err)
	}

	// The limit holds.
	var active, most, started atomic.Int64
	many := make([]string, 200)
	for i := range many {
		many[i] = fmt.Sprint(i)
	}
	_, err = exportAll(t.Context(), 3, many, func(_ context.Context, job string) (int, error) {
		started.Add(1)
		now := active.Add(1)
		defer active.Add(-1)
		for old := most.Load(); now > old && !most.CompareAndSwap(old, now); old = most.Load() {
		}
		runtime.Gosched()
		return 0, nil
	})
	if err != nil || most.Load() > 3 || started.Load() != 200 {
		t.Errorf("%v, %d at once, %d started", err, most.Load(), started.Load())
	}

	// b fails; a sees the cancel and fails too, before b in the list. The message is about b.
	aRuns := make(chan struct{})
	_, err = exportAll(t.Context(), 2, []string{"a", "b", "c"}, func(ctx context.Context, job string) (int, error) {
		switch job {
		case "a":
			close(aRuns)
			<-ctx.Done()
			return 0, ctx.Err()
		case "b":
			<-aRuns
			return 0, errDiskFull
		}
		t.Error("c was started after the failure")
		return 0, nil
	})
	if !errors.Is(err, errDiskFull) || !strings.HasPrefix(err.Error(), "b: ") {
		t.Errorf("the error is %v", err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := exportAll(cancelled, 2, jobs, func(context.Context, string) (int, error) { return 0, nil }); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled run gave %v", err)
	}

	// A run that fails half way.
	half := func(w io.Writer) error {
		_, _ = io.WriteString(w, "half a fi")
		return context.Canceled
	}
	dir := t.TempDir()
	straight := filepath.Join(dir, "straight.txt")
	f, err := os.Create(straight)
	if err != nil {
		t.Fatal(err)
	}
	_ = half(f)
	_ = f.Close()
	if !fileExists(straight) {
		t.Fatal("expected a file written in place to stay after a failure")
	}
	_ = os.Remove(straight)
	target := filepath.Join(dir, "out.txt")
	if err := writeExport(target, half); !errors.Is(err, context.Canceled) {
		t.Errorf("writeExport gave %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
	if err := writeExport(target, func(w io.Writer) error { _, err := io.WriteString(w, "whole"); return err }); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "whole" {
		t.Errorf("wrote %q", data)
	}
}

// verify-thumbnail-cache: an edit that keeps size and time still gives a new picture, and every option
// is in the key.
func TestExampleVerifyThumbnailCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo")
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	save := func(text string) {
		if err := errors.Join(os.WriteFile(path, []byte(text), 0o600), os.Chtimes(path, stamp, stamp)); err != nil {
			t.Fatal(err)
		}
	}
	renders := 0
	render := func(source []byte, spec ThumbSpec) ([]byte, error) {
		renders++
		return fmt.Appendf(nil, "%s at %dx%d", source, spec.Width, spec.Height), nil
	}
	byTime := map[string][]byte{}
	broken := func(spec ThumbSpec) string {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		key := fmt.Sprintf("%s-%d-%d-%d%d", path, info.Size(), info.ModTime().Unix(), spec.Width, spec.Height)
		if _, ok := byTime[key]; !ok {
			source, _ := os.ReadFile(path)
			byTime[key], _ = render(source, spec)
		}
		return string(byTime[key])
	}
	var cache ThumbCache
	fixed := func(spec ThumbSpec) string {
		thumb, err := cache.Load(func() ([]byte, error) { return os.ReadFile(path) }, spec, render)
		if err != nil {
			t.Fatal(err)
		}
		return string(thumb)
	}
	wide, tall := ThumbSpec{Width: 11, Height: 1}, ThumbSpec{Width: 1, Height: 11}
	steps := []struct {
		source string
		spec   ThumbSpec
		want   string
	}{{"red", wide, "red at 11x1"}, {"red", tall, "red at 1x11"}, {"sky", wide, "sky at 11x1"}, {"red", wide, "red at 11x1"}}
	wrong := 0
	for _, step := range steps {
		save(step.source)
		if broken(step.spec) != step.want {
			wrong++
		}
	}
	if wrong != 2 {
		t.Fatalf("expected the hurried key to give 2 wrong pictures, gave %d", wrong)
	}
	renders = 0
	for i, step := range steps {
		save(step.source)
		if got := fixed(step.spec); got != step.want {
			t.Errorf("step %d: %q, want %q", i, got, step.want)
		}
	}
	if renders != 3 {
		t.Errorf("%d renders, want 3: the last picture was made before", renders)
	}

	// Each field of the options changes the key when it changes alone.
	keys := map[string]string{}
	base := ThumbSpec{Width: 1, Height: 2, Fit: "cover", Format: "webp", Quality: 80, Renderer: 1}
	for i := range reflect.TypeFor[ThumbSpec]().NumField() + 1 {
		spec, name := base, "none"
		if i > 0 {
			field := reflect.ValueOf(&spec).Elem().Field(i - 1)
			name = reflect.TypeFor[ThumbSpec]().Field(i - 1).Name
			if field.Kind() == reflect.String {
				field.SetString(field.String() + "x")
			} else {
				field.SetInt(field.Int() + 1)
			}
		}
		key, err := thumbKey([]byte("source"), spec)
		if err != nil {
			t.Fatal(err)
		}
		if other, ok := keys[key]; ok {
			t.Errorf("changing %s gives the key of %s", name, other)
		}
		keys[key] = name
	}
	if _, err := cache.Load(func() ([]byte, error) { return nil, fs.ErrNotExist }, wide, render); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing source gave %v", err)
	}
}

// port-track-selection: the codes files really hold, commentary, flags and ties.
func TestExamplePortTrackSelection(t *testing.T) {
	film := []MediaTrack{
		{Stream: 1, Language: "ger", Commentary: true, Default: true},
		{Stream: 2, Language: "eng", Default: true},
		{Stream: 3, Language: "deu"},
		{Stream: 4, Language: "ger"},
		{Stream: 5, Language: "por"},
		{Stream: 6, Language: "pt-BR"},
		{Stream: 7, Language: "und"},
	}
	broken := func(tracks []MediaTrack, wanted []string) int {
		for _, w := range wanted {
			for _, track := range tracks {
				if track.Language == w {
					return track.Stream
				}
			}
		}
		return tracks[0].Stream
	}
	wrong := 0
	for _, tc := range []struct {
		name   string
		tracks []MediaTrack
		wanted []string
		want   int
	}{
		{"two letters for three", film, []string{"de"}, 3},
		{"a region the file does not name", film, []string{"de_AT"}, 3},
		{"the exact region first", film, []string{"pt-BR"}, 6},
		{"the second wish", film, []string{"fr", "de"}, 3},
		{"nothing matches: the default", film, []string{"ja"}, 2},
		{"no wish: the default", film, nil, 2},
		{"an unknown language is no match for und", film, []string{"und"}, 2},
		{"only a commentary", film[:1], []string{"en"}, 1},
	} {
		if broken(tc.tracks, tc.wanted) != tc.want {
			wrong++
		}
		if got, ok := pickTrack(tc.tracks, tc.wanted); !ok || got.Stream != tc.want {
			t.Errorf("%s: stream %d %v, want %d", tc.name, got.Stream, ok, tc.want)
		}
	}
	if wrong < 4 {
		t.Fatalf("expected comparing tags as text to be wrong at least 4 times, was %d", wrong)
	}
	if got, ok := pickTrack(nil, []string{"de"}); ok {
		t.Errorf("no tracks gave %+v", got)
	}
}

// verify-cache-locale: validators compare weakly and in lists, a variant has its own entry, and Turkish
// has its own upper case.
func TestExampleVerifyCacheLocale(t *testing.T) {
	wrong := 0
	for _, tc := range []struct {
		header, etag string
		want         bool
	}{
		{`"a"`, `"a"`, true},
		{`W/"a"`, `"a"`, true},
		{`"x", W/"a"`, `W/"a"`, true},
		{`"x,y" , "z"`, `"x,y"`, true},
		{`*`, `"a"`, true},
		{`"ab"`, `"a"`, false},
		{`"a`, `"a"`, false},
		{``, `"a"`, false},
	} {
		if (tc.header == tc.etag) != tc.want {
			wrong++
		}
		if got := etagMatches(tc.header, tc.etag); got != tc.want {
			t.Errorf("%s against %s: %v, want %v", tc.header, tc.etag, got, tc.want)
		}
	}
	if wrong < 3 {
		t.Fatalf("expected equality to be wrong at least 3 times, was %d", wrong)
	}

	request := func(language string) http.Header {
		return http.Header{"Accept-Language": {language}, "Cookie": {"id=1"}}
	}
	turkish, store := variantKey("/menu", "Accept-Language, Accept-Encoding", request("tr"))
	german, _ := variantKey("/menu", "Accept-Encoding,accept-language", request("de"))
	again, _ := variantKey("/menu", "accept-encoding ,ACCEPT-LANGUAGE", request("tr"))
	if !store || turkish == german || turkish != again {
		t.Errorf("keys %q, %q, %q, store %v", turkish, german, again, store)
	}
	if strings.Contains(turkish, "id=1") {
		t.Error("a header that Vary does not name is in the key")
	}
	if _, store := variantKey("/menu", "Accept, *", request("tr")); store {
		t.Error("Vary: * was stored")
	}

	if strings.ToUpper("diyarbakır") == "DİYARBAKIR" {
		t.Fatal("expected ToUpper to know no Turkish")
	}
	for _, tc := range []struct{ language, in, want string }{
		{"tr-TR", "diyarbakır", "DİYARBAKIR"},
		{"en", "title", "TITLE"},
		{"de", "straße", "STRASSE"},
	} {
		if got := upperFor(tc.language, tc.in); got != tc.want {
			t.Errorf("%s in %s: %q, want %q", tc.in, tc.language, got, tc.want)
		}
	}
}
