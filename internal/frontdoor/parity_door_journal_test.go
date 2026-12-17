//go:build unix

package frontdoor

// The front-door half of rust-anything's tests/obligations_fallbacks_door.rs: the fallback
// journal a real built front door writes (GO_ANYTHING_FALLBACK_JOURNAL), what it does not change,
// and what it never hands to the original. The reader half (`obligations fallbacks` reading the
// journal back) is the obligations area's. The CLI is the Python fixture py-cli, the server the
// Node fixture node-server, each recorded and built once per test.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/app"
)

type pdoorRan struct {
	stdout, stderr string
	code           int
}

func pdoorEnv(journal *string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); name != app.JournalEnv && name != app.FallbackEnv && !strings.HasPrefix(name, KillSwitchPrefix) {
			env = append(env, kv)
		}
	}
	if journal != nil {
		env = append(env, app.JournalEnv+"="+*journal)
	}
	return env
}

// pdoorRun runs the front door from the repository, with the journal variable when journal is
// not nil (an empty string sets it empty).
func pdoorRun(t *testing.T, exe, repo string, journal *string, stdin []byte, args ...string) pdoorRan {
	t.Helper()
	cmd := exec.Command(exe, args...)
	cmd.Dir, cmd.Env = repo, pdoorEnv(journal)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if cmd.ProcessState == nil {
		t.Fatalf("running %s: %v", exe, err)
	}
	return pdoorRan{out.String(), errOut.String(), cmd.ProcessState.ExitCode()}
}

func pdoorSame(t *testing.T, a, b pdoorRan, what string) {
	t.Helper()
	if a != b {
		t.Errorf("%s: %+v, without the journal %+v", what, b, a)
	}
}

func pdoorLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []map[string]any
	for _, l := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		var line map[string]any
		if err := json.Unmarshal([]byte(l), &line); err != nil {
			t.Fatalf("%q: %v", l, err)
		}
		lines = append(lines, line)
	}
	return lines
}

// pdoorFNV is FNV-1a 64, written here again so the test does not lean on the function it judges.
func pdoorFNV(b []byte) string {
	h := uint64(0xcbf29ce484222325)
	for _, c := range b {
		h ^= uint64(c)
		h *= 0x100000001b3
	}
	return fmt.Sprintf("%016x", h)
}

// pdoorCLIDoor records py-cli, scaffolds and builds its front door; the original is made to
// write leak.txt when it is started with the journal variable, which never changes an answer.
func pdoorCLIDoor(t *testing.T) (repo, exe, leak string) {
	t.Helper()
	need(t, "python3")
	repo = fixture(t, "py-cli")
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Name: "textops"}); err != nil {
		t.Fatal(err)
	}
	leak = filepath.Join(repo, "leak.txt")
	cli := filepath.Join(repo, "cli.py")
	src, err := os.ReadFile(cli)
	if err != nil {
		t.Fatal(err)
	}
	probe := fmt.Sprintf("import textops\nimport os\nif os.environ.get(%q):\n    open(%q, \"w\").write(\"seen\")\n", app.JournalEnv, leak)
	if err := os.WriteFile(cli, []byte(strings.Replace(string(src), "import textops\n", probe, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := FrontDoor(Options{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	s, err := LoadState(repo)
	if err != nil {
		t.Fatal(err)
	}
	if exe, err = Build(repo, s); err != nil {
		t.Fatal(err)
	}
	return repo, exe, leak
}

func pdoorPtr(s string) *string { return &s }

func TestParityDoorACLIFrontDoorJournalsItsFallbacksWithoutChangingAnythingItPrints(t *testing.T) {
	repo, exe, leak := pdoorCLIDoor(t)
	out := filepath.Join(repo, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	// Arguments that need escaping: quotes, backslash, non-ASCII, empty, a tab.
	cases := [][]string{
		{"exclaim", `say "hi"`, `back\slash`, "é 日本", "", "tab\there"},
		{"stats", "héllo"},
		{"reverse", "a", "b"},
		{"frob"}, // the original exits with 2
		{},       // the original exits with 2
	}
	journal := filepath.Join(out, "journal.jsonl")
	bad := map[string]string{"a folder": out, "a folder that is not there": filepath.Join(out, "no-such-folder", "j.jsonl"), "an empty name": ""}
	for _, args := range cases {
		plain := pdoorRun(t, exe, repo, nil, nil, args...)
		pdoorSame(t, plain, pdoorRun(t, exe, repo, &journal, nil, args...), fmt.Sprintf("%q with a journal", args))
		for what, path := range bad {
			pdoorSame(t, plain, pdoorRun(t, exe, repo, pdoorPtr(path), nil, args...), fmt.Sprintf("%q with %s as the journal", args, what))
		}
	}
	if _, err := os.Stat(filepath.Join(out, "no-such-folder")); err == nil {
		t.Error("a folder was created for the journal")
	}
	if _, err := os.Stat(leak); err == nil {
		t.Error("the original was started with the journal variable set")
	}

	// One line per fallback, in order, with the arguments as they are.
	lines := pdoorLines(t, journal)
	if len(lines) != len(cases) {
		t.Fatalf("%d lines for %d fallbacks: %v", len(lines), len(cases), lines)
	}
	var statuses []float64
	for i, line := range lines {
		args, _ := json.Marshal(line["args"])
		want, _ := json.Marshal(cases[i])
		if len(cases[i]) == 0 {
			want = []byte("[]")
		}
		if line["v"] != float64(1) || line["kind"] != "cli" || string(args) != string(want) || line["lossy"] != nil || line["stdin_bytes"] != nil {
			t.Errorf("line %d: %v", i, line)
		}
		statuses = append(statuses, line["status"].(float64))
	}
	if !slices.Equal(statuses, []float64{0, 0, 0, 2, 2}) {
		t.Errorf("statuses %v", statuses)
	}
	data, _ := os.ReadFile(journal)
	first, _, _ := strings.Cut(string(data), "\n")
	if want := `{"v":1,"kind":"cli","args":["exclaim","say \"hi\"","back\\slash","é 日本","","tab\u0009here"],"status":0}`; first != want {
		t.Errorf("first line\n%s\nwant\n%s", first, want)
	}

	// The same fallback twice: two lines.
	again := filepath.Join(out, "again.jsonl")
	for range 2 {
		pdoorRun(t, exe, repo, &again, nil, "stats", "abc")
	}
	if n := len(pdoorLines(t, again)); n != 2 {
		t.Errorf("%d lines", n)
	}
}

func TestParityDoorAJournalThatReachedAMebibyteGetsNothingMoreAndTheFrontDoorStillAnswers(t *testing.T) {
	repo, exe, _ := pdoorCLIDoor(t)
	line := `{"v":1,"kind":"cli","args":["stats","padding"],"status":0}` + "\n"
	text := strings.Repeat(line, JournalMaxFile/len(line)+1)
	full := filepath.Join(repo, "full.jsonl")
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	plain := pdoorRun(t, exe, repo, nil, nil, "stats", "abc")
	pdoorSame(t, plain, pdoorRun(t, exe, repo, &full, nil, "stats", "abc"), "a full journal")
	if got, _ := os.ReadFile(full); string(got) != text {
		t.Error("a journal at its bound was added to")
	}
	// Just below the bound, the line is appended.
	almost := filepath.Join(repo, "almost.jsonl")
	if err := os.WriteFile(almost, []byte(text[:len(text)-4*len(line)]), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(almost)
	if before.Size() >= JournalMaxFile {
		t.Fatalf("%d bytes", before.Size())
	}
	pdoorRun(t, exe, repo, &almost, nil, "stats", "abc")
	if after, _ := os.Stat(almost); after.Size() <= before.Size() {
		t.Error("nothing appended below the bound")
	}
}

// pdoorHTTPDoor records node-server, builds its front door, and gives a function that starts it
// on a free port with or without the journal variable; the original writes leak.txt when it is
// started with the variable.
func pdoorHTTPDoor(t *testing.T) (repo, exe, leak string, start func(journal *string) int) {
	t.Helper()
	need(t, "node")
	repo = fixture(t, "node-server")
	http := true
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"node", "server.ts"}, HTTP: &http}); err != nil {
		t.Fatal(err)
	}
	leak = filepath.Join(repo, "leak.txt")
	server := filepath.Join(repo, "server.ts")
	src, _ := os.ReadFile(server)
	probe := fmt.Sprintf("\nimport { writeFileSync } from \"node:fs\";\nif (process.env.%s) writeFileSync(%q, \"seen\");\n", app.JournalEnv, leak)
	if err := os.WriteFile(server, append(src, probe...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := FrontDoor(Options{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	s, err := LoadState(repo)
	if err != nil {
		t.Fatal(err)
	}
	if exe, err = Build(repo, s); err != nil {
		t.Fatal(err)
	}
	start = func(journal *string) int {
		t.Helper()
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		l.Close()
		cmd := exec.Command(exe)
		cmd.Dir, cmd.Env = repo, append(pdoorEnv(journal), "PORT="+strconv.Itoa(port))
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			done := make(chan struct{})
			go func() { _ = cmd.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(15 * time.Second):
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				<-done
			}
		})
		deadline := time.Now().Add(60 * time.Second)
		for {
			if c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
				c.Close()
				return port
			}
			if time.Now().After(deadline) {
				t.Fatalf("the front door never listened on %d", port)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	return repo, exe, leak, start
}

// pdoorRequest sends a raw HTTP/1.1 request with Connection: close; it gives the status and
// what follows the headers.
func pdoorRequest(t *testing.T, port int, method, path, body string) string {
	t.Helper()
	c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	fmt.Fprintf(c, "%s %s HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s", method, path, len(body), body)
	raw, _ := io.ReadAll(c)
	text := string(raw)
	fields := strings.Fields(text)
	if len(fields) < 2 {
		t.Fatalf("no status line in %q", text)
	}
	_, rest, _ := strings.Cut(text, "\r\n\r\n")
	return fields[1] + " " + rest
}

func TestParityDoorAnHTTPFrontDoorJournalsTheRequestAndItsStatusAndNeverAHeaderOrABody(t *testing.T) {
	repo, _, leak, start := pdoorHTTPDoor(t)
	journal := filepath.Join(repo, "http-journal.jsonl")
	script := [][3]string{{"GET", "/health", ""}, {"POST", "/greet/x", "hello world"}, {"GET", "/add/x/y", ""}, {"GET", "/nope", ""}}
	drive := func(journal *string) []string {
		port := start(journal)
		var answers []string
		for _, r := range script {
			answers = append(answers, pdoorRequest(t, port, r[0], r[1], r[2]))
		}
		return answers
	}
	plain := drive(nil)
	if journaled := drive(&journal); !slices.Equal(journaled, plain) {
		t.Errorf("a journal changes what the client gets: %q, %q", journaled, plain)
	}
	if inFolder := drive(&repo); !slices.Equal(inFolder, plain) {
		t.Errorf("a folder as the journal changes the answer: %q, %q", inFolder, plain)
	}
	if _, err := os.Stat(leak); err == nil {
		t.Error("the original was started with the journal variable set")
	}
	// The lines are written before the answer: they are there once the client has its own.
	lines := pdoorLines(t, journal)
	if len(lines) != len(script) {
		t.Fatalf("%v", lines)
	}
	refused := 0
	for i, line := range lines {
		status, _ := strconv.Atoi(strings.Fields(plain[i])[0])
		if status >= 400 {
			refused++
		}
		if line["v"] != float64(1) || line["kind"] != "http" || line["method"] != script[i][0] || line["path"] != script[i][1] || line["status"] != float64(status) {
			t.Errorf("line %d: %v, answered %d", i, line, status)
		}
		for key := range line {
			if !slices.Contains([]string{"v", "kind", "method", "path", "status", "body_bytes", "body_fnv"}, key) {
				t.Errorf("no header, no body text: %s in %v", key, line)
			}
		}
	}
	if refused == 0 {
		t.Errorf("the script has refusals: %q", plain)
	}
	if post := lines[1]; post["body_bytes"] != float64(len("hello world")) || post["body_fnv"] != pdoorFNV([]byte("hello world")) {
		t.Errorf("%v", post)
	}
	data, _ := os.ReadFile(journal)
	if strings.Contains(strings.ToLower(string(data)), "content-type") || strings.Contains(string(data), "hello world") {
		t.Errorf("%s", data)
	}
}

// pdoorReplayWithTheJournalVariable: `app replay --build` with the journal variable exported;
// nothing the front door falls back on during the replay may enter the journal of the one who
// replays.
func pdoorReplayWithTheJournalVariable(t *testing.T, repo, exe string) {
	journal := filepath.Join(repo, "replay-journal.jsonl")
	t.Setenv(app.JournalEnv, journal)
	out, err := app.Replay(app.ReplayOptions{Repo: repo, Build: app.ShellQuote(exe)})
	if err != nil {
		t.Fatal(err)
	}
	if out.Total == 0 || out.Passed != out.Total {
		t.Fatalf("%+v", out)
	}
	if data, err := os.ReadFile(journal); err == nil {
		t.Fatalf("the front door launched by replay wrote its fallbacks to the journal:\n%s", data)
	}
}

func TestParityDoorAppReplayDoesNotHandTheJournalVariableToTheHTTPFrontDoorItLaunches(t *testing.T) {
	repo, exe, _, _ := pdoorHTTPDoor(t)
	pdoorReplayWithTheJournalVariable(t, repo, exe)
}

func TestParityDoorAppReplayDoesNotHandTheJournalVariableToTheCLIFrontDoorItLaunches(t *testing.T) {
	repo, exe, _ := pdoorCLIDoor(t)
	pdoorReplayWithTheJournalVariable(t, repo, exe)
}

func TestParityDoorAJournalThatIsAPipeIsNeverOpenedSoTheFrontDoorNeverWaitsForIt(t *testing.T) {
	repo, exe, _ := pdoorCLIDoor(t)
	// A named pipe nobody reads: opening it for writing would block forever.
	fifo := filepath.Join(repo, "journal.fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("no named pipe here: %v", err)
	}
	for _, args := range [][]string{{"exclaim", "abc"}, {"frob"}} {
		plain := pdoorRun(t, exe, repo, nil, nil, args...)
		done := make(chan pdoorRan, 1)
		go func() { done <- pdoorRun(t, exe, repo, &fifo, nil, args...) }()
		select {
		case through := <-done:
			pdoorSame(t, plain, through, fmt.Sprintf("%q with a pipe as the journal", args))
		case <-time.After(60 * time.Second):
			// Unblock the front door so the test ends.
			if f, err := os.OpenFile(fifo, os.O_RDONLY|syscall.O_NONBLOCK, 0); err == nil {
				defer f.Close()
			}
			t.Fatalf("the front door waited more than a minute on the journal %s", fifo)
		}
	}
}

func TestParityDoorAJournalThatIsTheStreamTheFrontDoorPrintsOnGetsNothingAdded(t *testing.T) {
	repo, exe, _ := pdoorCLIDoor(t)
	// /dev/stdout and /dev/stderr: pipes here, so not regular files.
	for path, args := range map[string][]string{"/dev/stdout": {"stats", "abc"}, "/dev/stderr": {"frob"}} {
		plain := pdoorRun(t, exe, repo, nil, nil, args...)
		pdoorSame(t, plain, pdoorRun(t, exe, repo, pdoorPtr(path), nil, args...), path+" as the journal")
	}
	// The output redirected to a regular file that is also the journal: nothing is added to it.
	captured := filepath.Join(repo, "captured.txt")
	for _, toStderr := range []bool{false, true} {
		args := []string{"stats", "abc"}
		if toStderr {
			args = []string{"frob"}
		}
		plain := pdoorRun(t, exe, repo, nil, nil, args...)
		expected := plain.stdout
		if toStderr {
			expected = plain.stderr
		}
		if expected == "" {
			t.Fatalf("%q prints nothing on that stream", args)
		}
		f, err := os.Create(captured)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, args...)
		cmd.Dir, cmd.Env = repo, pdoorEnv(&captured)
		if toStderr {
			cmd.Stderr = f
		} else {
			cmd.Stdout = f
		}
		_ = cmd.Run()
		f.Close()
		if cmd.ProcessState.ExitCode() != plain.code {
			t.Errorf("%q: exit %d, want %d", args, cmd.ProcessState.ExitCode(), plain.code)
		}
		if got, _ := os.ReadFile(captured); string(got) != expected {
			t.Errorf("a journal line went into the stream the front door prints on (%q, stderr %v): %q", args, toStderr, got)
		}
	}
}

func TestParityDoorTheJournalIsCreatedReadableByItsOwnerOnly(t *testing.T) {
	repo, exe, _ := pdoorCLIDoor(t)
	journal := filepath.Join(repo, "fresh.jsonl")
	pdoorRun(t, exe, repo, &journal, nil, "stats", "abc")
	info, err := os.Stat(journal)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode %o", mode)
	}
}

// pdoorDecliningGlue answers stats in Go from the arguments as cli.py does, after reading stdin,
// and hands the case back when the input says so.
const pdoorDecliningGlue = `package textops

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"textops/cli"
	"textops/original"
)

// Run answers command.
func Run(command string, matches *cli.Matches) int {
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		return 1
	}
	if bytes.HasPrefix(input, []byte("#original")) {
		return original.RunWithStdin(os.Args[1:], input)
	}
	text := strings.Join(matches.Args, " ")
	fmt.Printf("%d characters, %d words\n", utf8.RuneCountInString(text), len(matches.Args))
	return 0
}
`

func TestParityDoorGlueThatHandsACaseBackAfterReadingStdinJournalsItsLengthAndDigest(t *testing.T) {
	need(t, "python3")
	repo := fixture(t, "py-cli")
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Name: "textops"}); err != nil {
		t.Fatal(err)
	}
	if _, err := FrontDoor(Options{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	stub, err := Wire(WireOptions{Repo: repo, Unit: "textops", Commands: []string{"stats"}, SkipGate: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stub.Glue, []byte(pdoorDecliningGlue), 0o644); err != nil {
		t.Fatal(err)
	}
	wired, err := Wire(WireOptions{Repo: repo, Unit: "textops", SkipGate: true, Check: true})
	if err != nil {
		t.Fatal(err)
	}
	if wired.Replay.Passed != wired.Replay.Total {
		t.Fatalf("%+v", wired.Replay)
	}
	exe := filepath.Join(AppDirOf(repo), binDir, "textops")
	journal := filepath.Join(repo, "stdin-journal.jsonl")

	// Go answered: nothing is journaled.
	if answered := pdoorRun(t, exe, repo, &journal, []byte("one two  three\n"), "stats", "a", "b"); answered.stdout != "3 characters, 2 words\n" {
		t.Errorf("%+v", answered)
	}
	if _, err := os.Stat(journal); err == nil {
		t.Fatal("an answer from Go is not a fallback")
	}
	// The unit hands the case back: the original serves it, and the line carries the length and
	// the digest of the stdin, never its content.
	input := []byte("#original two three\n")
	plain := pdoorRun(t, exe, repo, nil, input, "stats")
	handed := pdoorRun(t, exe, repo, &journal, input, "stats")
	pdoorSame(t, plain, handed, "the handed-back case")
	if handed.stdout != "0 characters, 0 words\n" {
		t.Errorf("%+v", handed)
	}
	lines := pdoorLines(t, journal)
	if len(lines) != 1 {
		t.Fatalf("%v", lines)
	}
	args, _ := json.Marshal(lines[0]["args"])
	if string(args) != `["stats"]` || lines[0]["stdin_bytes"] != float64(len(input)) || lines[0]["stdin_fnv"] != pdoorFNV(input) || lines[0]["status"] != float64(0) {
		t.Errorf("%v", lines[0])
	}
	if data, _ := os.ReadFile(journal); strings.Contains(string(data), "original two three") {
		t.Errorf("the content is never written: %s", data)
	}
}

// The fallback log (GO_ANYTHING_FALLBACK_LOG) holds each command line as typed, so the front
// door creates it readable by its owner only, as it does the journal. Upstream opens its log with
// the default mode (0644); this port tightens it.
func TestGapTheFallbackLogIsCreatedReadableByItsOwnerOnly(t *testing.T) {
	repo, exe, _ := pdoorCLIDoor(t)
	log := filepath.Join(repo, "fresh.log")
	cmd := exec.Command(exe, "stats", "abc")
	cmd.Dir, cmd.Env = repo, append(pdoorEnv(nil), app.FallbackEnv+"="+log)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(log)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("mode %o", mode)
	}
}
