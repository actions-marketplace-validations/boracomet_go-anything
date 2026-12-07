package apphttp_test

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/effects"
)

// rust-anything's tests/http.rs, the tests e2e_test.go does not port yet, with real servers.

// phttpPort is a port free right now on both loopback addresses: a server is looked for on
// both, so one listening on the other address would make the port read as taken.
func phttpPort(t *testing.T) int {
	t.Helper()
	for range 16 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		l.Close()
		if l6, err := net.Listen("tcp", "[::1]:"+strconv.Itoa(port)); err == nil {
			l6.Close()
			return port
		} else if !strings.Contains(err.Error(), "address already in use") {
			return port
		}
	}
	t.Fatal("no free loopback port")
	return 0
}

func phttpListening(port int) bool {
	c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 200*time.Millisecond)
	if err == nil {
		c.Close()
	}
	return err == nil
}

// phttpHave says whether `tool arg` runs: macOS's java stub is on PATH and says no runtime.
func phttpHave(tool, arg string) bool {
	out, err := exec.Command(tool, arg).CombinedOutput()
	return err == nil && !strings.Contains(string(out), "Unable to locate") && !strings.Contains(string(out), "was not found")
}

func phttpInputs(repo string, run ...string) app.RecordOptions {
	o := options(repo, run...)
	o.Inputs = filepath.Join(repo, "inputs.jsonl")
	return o
}

func phttpPidServer(t *testing.T) string {
	return oneOff(t, map[string]string{"server.py": pidServer, "inputs.jsonl": `{"name":"ok","path":"/"}` + "\n"})
}

func TestParityTheSecondRecordingGetsAFreshServerProcess(t *testing.T) {
	t.Parallel()
	need(t, "python3", "ps")
	repo := phttpPidServer(t)
	recordPid := func() string {
		os.Remove(filepath.Join(repo, "server.pid"))
		record(t, phttpInputs(repo, "python3", "server.py"))
		return pidOf(t, repo)
	}
	first := recordPid()
	second := recordPid()
	if first == "" || second == "" {
		t.Fatalf("both runs write a pid: %q %q", first, second)
	}
	if first == second {
		t.Errorf("the second recording reused pid %s", first)
	}
	if alive(t, first) {
		t.Errorf("the first server (pid %s) outlived its recording", first)
	}
}

func TestParityAServerStartedThroughAShellIsGoneAfterRecord(t *testing.T) {
	t.Parallel()
	need(t, "python3", "ps", "sh")
	repo := phttpPidServer(t)
	// The trailing `:` keeps `sh` a process of its own: the server is its child.
	out := record(t, phttpInputs(repo, "sh", "-c", "python3 server.py; :"))
	pid := pidOf(t, repo)
	if out.Cases != 1 || pid == "" {
		t.Fatalf("%+v %q", out, pid)
	}
	if alive(t, pid) {
		t.Errorf("the server (pid %s) is still running after record", pid)
	}
}

func TestParityAFixedPortRejectsAnExistingListenerAndAnEarlyExit(t *testing.T) {
	t.Parallel()
	need(t, "node", "false")
	repo := fixture(t, "http/ts")
	// Between freeing the port and recording on it, a test running in parallel can be handed the
	// same port by the system; that is not what this test is about, so it starts over on another.
	var port int
	var inUse string
	var o app.RecordOptions
	for attempt := 1; ; attempt++ {
		port = phttpPort(t)
		listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			t.Fatal(err)
		}
		o = options(repo, "node", "server.js")
		o.Port = &port
		inUse = "port " + strconv.Itoa(port) + " is already in use"
		if _, err := app.Record(o); err == nil || !strings.Contains(err.Error(), inUse) {
			t.Fatalf("record on a taken port: %v", err)
		}
		listener.Close()
		out, err := app.Record(o)
		if err != nil && strings.Contains(err.Error(), inUse) && attempt < 3 {
			t.Logf("port %d was taken by another test after it was freed; trying another", port)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if out.Cases == 0 {
			t.Fatal("nothing recorded")
		}
		break
	}
	occupied, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	_, err = app.Replay(app.ReplayOptions{Repo: repo, Build: "false", HTTP: true})
	occupied.Close()
	if err == nil || !strings.Contains(err.Error(), inUse) {
		t.Fatalf("replay on a taken port: %v", err)
	}
	_, err = app.Replay(app.ReplayOptions{Repo: repo, Build: "false", HTTP: true})
	if err == nil || !strings.Contains(err.Error(), "exited") || !strings.Contains(err.Error(), "before listening") {
		t.Fatalf("a build that exits: %v", err)
	}
}

const phttpIPv6Only = `import http.server, os, socket
class S(http.server.HTTPServer):
    address_family = socket.AF_INET6
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = ("hi from " + self.path).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass
S(("::1", int(os.environ["PORT"])), H).serve_forever()
`

func TestParityAServerListeningOnlyOnIPv6LoopbackIsRecordedAndReplayed(t *testing.T) {
	t.Parallel()
	need(t, "python3")
	if l, err := net.Listen("tcp", "[::1]:0"); err != nil {
		t.Skip("no IPv6 loopback")
	} else {
		l.Close()
	}
	repo := oneOff(t, map[string]string{"server.py": phttpIPv6Only, "inputs.jsonl": `{"name":"hello","path":"/hello"}` + "\n"})
	if out := record(t, phttpInputs(repo, "python3", "server.py")); out.Cases != 1 {
		t.Fatalf("%+v", out)
	}
	if body := httpFile(t, repo, "hello.body"); body != "hi from /hello" {
		t.Errorf("%q", body)
	}
	if again := replay(t, repo, ""); again.Passed != 1 {
		t.Errorf("%+v", again.Failures)
	}
}

const phttpPlainServer = `import http.server, os
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = b"hi"
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass
http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

func TestParityAServerStartedThroughAWrapperIsStoppedWithIt(t *testing.T) {
	t.Parallel()
	need(t, "python3", "sh")
	exe, err := exec.Command("python3", "-c", "import sys; print(sys.executable)").Output()
	if err != nil {
		t.Fatal(err)
	}
	// The real server is a grandchild: the wrapper runs on after it, so it does not exec it.
	repo := oneOff(t, map[string]string{
		"server.py":    phttpPlainServer,
		"inputs.jsonl": `{"name":"hi","path":"/"}` + "\n",
		"wrapper.sh":   "'" + strings.TrimSpace(string(exe)) + "' server.py\necho done\n",
	})
	// Between phttpPort freeing the port and the record binding it, a test running in parallel can
	// be handed the same port by the system; that is not what this test is about, so it starts
	// over on another.
	var port int
	var out *app.RecordOutcome
	for attempt := 1; ; attempt++ {
		port = phttpPort(t)
		o := phttpInputs(repo, "sh", "wrapper.sh")
		o.Port = &port
		out, err = app.Record(o)
		if err != nil && strings.Contains(err.Error(), "port "+strconv.Itoa(port)+" is already in use") && attempt < 3 {
			t.Logf("port %d was taken by another test after it was freed; trying another", port)
			continue
		}
		break
	}
	still := phttpListening(port)
	if err != nil || out.Cases != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if still {
		t.Errorf("the wrapped server still listens on port %d after record returned", port)
	}
}

func TestParityBinaryAndMultipartUploadsRecordAndReplay(t *testing.T) {
	t.Parallel()
	need(t, "python3")
	png := string([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0xff, 0x42})
	repo := oneOff(t, map[string]string{
		"photo.png": png,
		"README.md": "```sh\ncurl --data-binary @photo.png -H 'Content-Type: image/png' http://localhost:8080/upload\ncurl -F name=pic -F file=@photo.png http://localhost:8080/form\n```\n",
		"server.py": `import hashlib, http.server, os

class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        n = int(self.headers.get("Content-Length", "0"))
        body = self.rfile.read(n)
        digest = hashlib.sha256(body).hexdigest()[:12]
        ct = self.headers.get("Content-Type", "")
        msg = f"{self.path}|{n}|{digest}|{ct.split(';')[0]}".encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(msg)))
        self.end_headers()
        self.wfile.write(msg)
    def log_message(self, *args):
        pass

http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`,
		"inputs.jsonl": `{"name":"bin-input","method":"POST","path":"/upload","headers":{"Content-Type":"application/octet-stream"},"body_file":"photo.png"}` + "\n",
	})
	o := phttpInputs(repo, "python3", "server.py")
	o.Name = "upload"
	secs := uint64(15)
	o.TimeoutSecs = &secs
	rec := record(t, o)
	if rec.Cases != 3 || len(rec.Unstable) > 0 {
		t.Fatalf("%+v", rec)
	}
	if toml := httpFile(t, repo, "bin-input.toml"); !strings.Contains(toml, "body_base64 =") {
		t.Errorf("%s", toml)
	}
	if body := httpFile(t, repo, "bin-input.body"); !strings.HasPrefix(body, "/upload|11|") {
		t.Errorf("%s", body)
	}
	form := ""
	for _, name := range rec.Recorded {
		if strings.Contains(name, "form") {
			form = name
		}
	}
	if form == "" || !strings.Contains(httpFile(t, repo, form+".body"), "|multipart/form-data") {
		t.Errorf("no multipart case in %v", rec.Recorded)
	}
	rep, err := app.Replay(app.ReplayOptions{Repo: repo, HTTP: true, TimeoutSecs: &secs})
	if err != nil || rep.Passed != 3 || rep.Total != 3 {
		t.Fatalf("%+v %v", rep, err)
	}
}

func phttpReplayCLI(t *testing.T, repo string) *app.ReplayOutcome {
	t.Helper()
	out, err := app.Replay(app.ReplayOptions{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func phttpIsFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func phttpExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// The reference runs steps 2 to 5 through the CLI (`--no-args`, `--no-fresh`, `--port 0`,
// `--no-http`); here they are the options those flags set (internal/cli maps them).
func TestParityAServerRecordingCanClearArgsFreshAndReturnToCLI(t *testing.T) {
	t.Parallel()
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"data/msg.txt": "hello",
		"server.py": `import http.server, os, sys
arg = sys.argv[1] if len(sys.argv) > 1 else "none"
has_data = os.path.isfile("data/msg.txt")
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = f"{arg}:{has_data}".encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass
http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`,
		"cli.py":        "import os, sys\nprint('cli:' + ':'.join(sys.argv[1:]) + f':{os.path.isfile(\"data/msg.txt\")}')\n",
		"http_in.jsonl": `{"name":"root","path":"/"}` + "\n",
		"cli_in.jsonl":  `{"name":"greet","args":["hi"]}` + "\n",
	})
	cases := app.Dir(repo)
	secs := uint64(15)
	type saved struct {
		Port  *int     `json:"port"`
		Args  []string `json:"args"`
		Fresh []string `json:"fresh"`
	}
	load := func() (*app.Config, *saved) {
		t.Helper()
		c, err := app.LoadConfig(repo)
		if err != nil || c == nil {
			t.Fatalf("%+v %v", c, err)
		}
		if len(c.HTTP) == 0 {
			return c, nil
		}
		var s saved
		if err := json.Unmarshal(c.HTTP, &s); err != nil {
			t.Fatal(err)
		}
		return c, &s
	}

	// 1. A server with an argument, a fresh folder and a fixed port.
	port := phttpPort(t)
	rec1 := record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "server.py"}, Inputs: filepath.Join(repo, "http_in.jsonl"),
		TimeoutSecs: &secs, Port: &port, ServerArgs: []string{"mode-a"}, Fresh: []string{"data"}, ServerOnly: true})
	if rec1.Cases != 1 || httpFile(t, repo, "root.body") != "mode-a:True" || !phttpIsFile(filepath.Join(cases, "http/files/data/msg.txt")) {
		t.Fatalf("%+v %q", rec1, httpFile(t, repo, "root.body"))
	}
	cfg1, http1 := load()
	if cfg1.Name != "server" || http1 == nil || http1.Port == nil || *http1.Port != port || !slices.Equal(http1.Args, []string{"mode-a"}) || !slices.Equal(http1.Fresh, []string{"data"}) {
		t.Fatalf("%+v %+v", cfg1, http1)
	}

	// 2. The saved argument, fresh folder and port cleared.
	zero := 0
	record(t, app.RecordOptions{Repo: repo, NoArgs: true, Fresh: []string{}, Port: &zero, ServerOnly: true, Inputs: filepath.Join(repo, "http_in.jsonl")})
	_, http2 := load()
	if http2 == nil || http2.Port != nil || len(http2.Args) != 0 || len(http2.Fresh) != 0 {
		t.Fatalf("%+v", http2)
	}
	if phttpExists(filepath.Join(cases, "http/files")) {
		t.Error("http/files is left")
	}
	if body := httpFile(t, repo, "root.body"); body != "none:True" {
		t.Errorf("%q", body)
	}

	// 3. Back to a CLI with --no-http and a CLI --fresh.
	no := false
	record(t, app.RecordOptions{Repo: repo, HTTP: &no, Fresh: []string{"data"}, Inputs: filepath.Join(repo, "cli_in.jsonl"), Run: []string{"python3", "cli.py"}})
	cfg3, http3 := load()
	if http3 != nil || cfg3.Name != "cli" || !slices.Equal(cfg3.Fresh, []string{"data"}) || !phttpIsFile(filepath.Join(cases, "files/data/msg.txt")) {
		t.Fatalf("%+v", cfg3)
	}
	greet := func() string {
		data, _ := os.ReadFile(filepath.Join(cases, "greet.stdout"))
		return strings.TrimSpace(string(data))
	}
	if greet() != "cli:hi:True" {
		t.Errorf("%q", greet())
	}
	if r := phttpReplayCLI(t, repo); r.Passed != 1 || r.Total != 1 {
		t.Fatalf("%+v", r.Failures)
	}

	// 3b. A failed recording with --no-fresh leaves the last snapshot replayable.
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"nonexistent-go-anything-binary-for-test"}, Inputs: filepath.Join(repo, "cli_in.jsonl"), TimeoutSecs: &secs, Fresh: []string{}}); err == nil {
		t.Error("a missing program was recorded")
	}
	if !phttpIsFile(filepath.Join(cases, "files/data/msg.txt")) {
		t.Error("the failed recording removed the snapshot")
	}
	if r := phttpReplayCLI(t, repo); r.Passed != 1 || r.Total != 1 {
		t.Fatalf("%+v", r.Failures)
	}

	// 4. The CLI --fresh cleared: the snapshot goes.
	record(t, app.RecordOptions{Repo: repo, Fresh: []string{}, Inputs: filepath.Join(repo, "cli_in.jsonl")})
	cfg4, http4 := load()
	if http4 != nil || len(cfg4.Fresh) != 0 || phttpExists(filepath.Join(cases, "files")) || greet() != "cli:hi:False" {
		t.Fatalf("%+v %q", cfg4, greet())
	}
	if r := phttpReplayCLI(t, repo); r.Passed != 1 || r.Total != 1 {
		t.Fatalf("%+v", r.Failures)
	}

	// 5. A case written by hand that reads `files` through fs.base keeps it.
	os.MkdirAll(filepath.Join(cases, "files"), 0o755)
	os.WriteFile(filepath.Join(cases, "files/keep.txt"), []byte("kept\n"), 0o644)
	toml, err := os.ReadFile(filepath.Join(cases, "greet.toml"))
	if err != nil || !strings.Contains(string(toml), "fs.sandbox = true") {
		t.Fatalf("%s %v", toml, err)
	}
	os.WriteFile(filepath.Join(cases, "hand.toml"), []byte(strings.Replace(string(toml), "fs.sandbox = true", "fs.sandbox = true\nfs.base = \"files\"", 1)), 0o644)
	for _, ext := range []string{"stdout", "stderr"} {
		if data, err := os.ReadFile(filepath.Join(cases, "greet."+ext)); err == nil {
			os.WriteFile(filepath.Join(cases, "hand."+ext), data, 0o644)
		}
	}
	record(t, app.RecordOptions{Repo: repo, Fresh: []string{}, Inputs: filepath.Join(repo, "cli_in.jsonl")})
	if !phttpIsFile(filepath.Join(cases, "files/keep.txt")) {
		t.Error("the case written by hand lost the files it reads through fs.base")
	}
	if r := phttpReplayCLI(t, repo); r.Passed != 2 || r.Total != 2 {
		t.Fatalf("%+v", r.Failures)
	}
}

// phttpDataServer answers `<path> <data.txt> <MY_GA_TEST_TOKEN>`; with `break` in data.txt,
// `/b` leaves a `stop` file that makes the --db-dump below fail.
const phttpDataServer = `import os, http.server
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        data = open("data.txt").read().strip()
        if self.path == "/b" and "break" in data:
            open("stop", "w").close()
        body = f"{self.path} {data} {os.environ.get('MY_GA_TEST_TOKEN', '')}\n".encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *a):
        pass
http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

func TestParityARecordThatFailsOnALaterCaseKeepsTheLastRecordingAndSnapshot(t *testing.T) {
	t.Parallel()
	need(t, "python3", "sh")
	repo := oneOff(t, map[string]string{
		"server.py":    phttpDataServer,
		"data.txt":     "v1\n",
		"inputs.jsonl": `{"name":"a","path":"/a"}` + "\n" + `{"name":"b","path":"/b"}` + "\n",
	})
	fx, err := effects.FromArgs(nil, nil, nil, repo, "rm -f stop", "test ! -e stop && echo ok")
	if err != nil {
		t.Fatal(err)
	}
	first := phttpInputs(repo, "python3", "server.py")
	first.Fresh = []string{"data.txt"}
	first.Effects = fx
	record(t, first)
	os.WriteFile(filepath.Join(repo, "data.txt"), []byte("v2 break\n"), 0o644)
	_, err = app.Record(app.RecordOptions{Repo: repo, Inputs: filepath.Join(repo, "inputs.jsonl")})
	if err == nil || !strings.Contains(err.Error(), "--db-dump failed") {
		t.Fatalf("%v", err)
	}
	if body := httpFile(t, repo, "a.body"); body != "/a v1 \n" {
		t.Errorf("case a was rewritten by the failed record: %q", body)
	}
	if snapshot := httpFile(t, repo, "files/data.txt"); snapshot != "v1\n" {
		t.Errorf("the --fresh snapshot was replaced by the failed record: %q", snapshot)
	}
	if phttpExists(filepath.Join(app.Dir(repo), "http", "files.pending")) {
		t.Error("the failed record left its snapshot behind")
	}
}

// phttpLang is how one language's tserve is built and run (rust-anything's `Lang`).
type phttpLang struct {
	name, tool, arg, source string
	// build builds source (a file, or the folder `bug`) to out, inside repo; nil for none.
	build func(t *testing.T, repo, source, out string)
	// run is the command for source, or for out when built.
	run func(s string) string
}

func phttpSh(t *testing.T, dir, program string, args ...string) {
	t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %v: %v\n%s", program, args, err, out)
	}
}

// phttpPrepare is the command that runs the server; buggy builds a copy whose division-by-zero
// message changed.
func phttpPrepare(t *testing.T, lang phttpLang, repo string, buggy bool) string {
	t.Helper()
	source := lang.source
	if buggy {
		data, err := os.ReadFile(filepath.Join(repo, lang.source))
		if err != nil || !strings.Contains(string(data), "division by zero") {
			t.Fatalf("%v", err)
		}
		text := []byte(strings.ReplaceAll(string(data), "division by zero", "divide by zero"))
		bug := filepath.Join(repo, "bug")
		switch lang.name {
		case "go":
			os.MkdirAll(bug, 0o755)
			mod, _ := os.ReadFile(filepath.Join(repo, "go.mod"))
			os.WriteFile(filepath.Join(bug, "go.mod"), mod, 0o644)
			os.WriteFile(filepath.Join(bug, "main.go"), text, 0o644)
			source = "bug"
		case "java":
			os.MkdirAll(bug, 0o755)
			os.WriteFile(filepath.Join(bug, "Server.java"), text, 0o644)
			source = "bug/Server.java"
		case "csharp":
			os.MkdirAll(bug, 0o755)
			proj, _ := os.ReadFile(filepath.Join(repo, "server.csproj"))
			os.WriteFile(filepath.Join(bug, "server.csproj"), proj, 0o644)
			os.WriteFile(filepath.Join(bug, "Program.cs"), text, 0o644)
			source = "bug"
		default:
			stem, ext, _ := strings.Cut(lang.source, ".")
			source = stem + "_bug." + ext
			os.WriteFile(filepath.Join(repo, source), text, 0o644)
		}
	}
	if lang.build == nil {
		return lang.run(source)
	}
	out := "server"
	if buggy {
		out = "server-bug"
	}
	lang.build(t, repo, source, out)
	return lang.run(out)
}

// The record and replay half of rust-anything's `check_language`, for the languages whose
// servers e2e_test.go does not run (python and ts are TestTServeRecordsAndReplaysItself...).
func TestParityTServeInEveryLanguageRecordsAndReplays(t *testing.T) {
	langs := []phttpLang{
		{name: "php", tool: "php", arg: "--version", source: "server.php",
			run: func(s string) string { return "php -S 127.0.0.1:{port} " + s }},
		{name: "ruby", tool: "ruby", arg: "--version", source: "server.rb",
			run: func(s string) string { return "ruby " + s }},
		{name: "c", tool: "cc", arg: "--version", source: "server.c",
			build: func(t *testing.T, repo, source, out string) { phttpSh(t, repo, "cc", "-O1", "-o", out, source) },
			run:   func(s string) string { return "./" + s }},
		{name: "go", tool: "go", arg: "version", source: "main.go",
			build: func(t *testing.T, repo, source, out string) {
				dir := repo
				if source == "bug" {
					dir = filepath.Join(repo, "bug")
				}
				phttpSh(t, dir, "go", "build", "-o", filepath.Join(repo, out), ".")
			},
			run: func(s string) string { return "./" + s }},
		{name: "java", tool: "javac", arg: "--version", source: "Server.java",
			build: func(t *testing.T, repo, source, out string) { phttpSh(t, repo, "javac", "-d", out, source) },
			run:   func(s string) string { return "java -cp ./" + s + " Server" }},
		{name: "csharp", tool: "dotnet", arg: "--version", source: "Program.cs",
			build: func(t *testing.T, repo, source, out string) {
				dir := repo
				if source == "bug" {
					dir = filepath.Join(repo, "bug")
				}
				phttpSh(t, dir, "dotnet", "build", "-c", "Release", "--nologo", "-v", "q", "-o", filepath.Join(repo, out))
			},
			run: func(s string) string { return "dotnet " + s + "/server.dll --urls http://127.0.0.1:{port}" }},
	}
	for _, lang := range langs {
		t.Run(lang.name, func(t *testing.T) {
			t.Parallel()
			need(t, lang.tool)
			if !phttpHave(lang.tool, lang.arg) {
				t.Skipf("%s does not run", lang.tool)
			}
			repo := fixture(t, "parity-http-"+lang.name)
			run := phttpPrepare(t, lang, repo, false)
			buggy := phttpPrepare(t, lang, repo, true)
			o := options(repo, strings.Fields(run)...)
			o.Traps = true
			recorded := record(t, o)
			if recorded.Examples != 6 || recorded.Traps <= 20 || !slices.Equal(recorded.Noisy, []string{"example-005-get-now"}) {
				t.Fatalf("%+v", recorded)
			}
			if len(recorded.Unstable) > 0 || len(recorded.TimedOut) > 0 {
				t.Fatalf("%+v", recorded)
			}
			if got := httpFile(t, repo, "example-005-get-now.body"); got != "now: [..]\n" {
				t.Errorf("%q", got)
			}
			upper := httpFile(t, repo, "example-002-post-upper.toml")
			for _, want := range []string{`body = "hello world"`, "status = 200", `content-type = "text/plain; charset=utf-8"`} {
				if !strings.Contains(upper, want) {
					t.Errorf("%s not in\n%s", want, upper)
				}
			}
			if !strings.Contains(httpFile(t, repo, "example-006-get-missing.toml"), "status = 404") {
				t.Error("the missing route is not a 404")
			}
			if original := replay(t, repo, ""); original.Passed != original.Total {
				t.Fatalf("%+v", original.Failures)
			}
			bug := replay(t, repo, buggy)
			if len(bug.Failures) == 0 {
				t.Fatal("the changed message was not caught")
			}
			for _, f := range bug.Failures {
				if !strings.HasPrefix(f.Args[1], "/div/") {
					t.Errorf("%+v", f)
				}
				for _, p := range f.Problems {
					if p.Field != "body" {
						t.Errorf("%+v", p)
					}
				}
				at := f.Problems[0].At
				if at.Channel != "body" || at.Kind != "text" || at.Line == nil || *at.Line != 1 || at.Column == nil || *at.Column != 12 {
					t.Errorf("%+v", at)
				}
				if at.Context == nil || !strings.Contains(at.Context.Actual, "divi⟨d⟩e") {
					t.Errorf("%+v", at.Context)
				}
			}
			if len(bug.Groups) != 1 || bug.Groups[0].Cases != len(bug.Failures) || bug.Groups[0].Label() != "body (text)" {
				t.Errorf("%+v", bug.Groups)
			}
			report, _ := os.ReadFile(bug.Report)
			for _, want := range []string{"## Distinct differences", "at body, line 1, column 12, char 11: "} {
				if !strings.Contains(string(report), want) {
					t.Errorf("%s not in\n%s", want, report)
				}
			}
			if err := app.Redacted(bug); err != nil {
				t.Fatal(err)
			}
			report, _ = os.ReadFile(bug.Report)
			if strings.Contains(string(report), "zero") || strings.Contains(string(report), "/div/") || !strings.Contains(string(report), "body (text), line 1, column 12") {
				t.Errorf("%s", report)
			}
		})
	}
}

// `--no-http` with a server-only option is refused before anything runs (in internal/app:
// rust-anything's `merge_config`).
func TestParityNoHTTPWithAServerOptionIsRefusedAndNamesIt(t *testing.T) {
	repo := t.TempDir()
	no, port, pace := false, 8080, uint64(10)
	for name, o := range map[string]app.RecordOptions{
		"ready": {ReadyReq: "GET /health"},
		"port":  {Port: &port},
		"arg":   {ServerArgs: []string{"db.json"}},
		"pace":  {PaceMS: &pace},
	} {
		o.Repo, o.Run, o.HTTP, o.ServerOnly = repo, []string{"true"}, &no, true
		_, err := app.Record(o)
		if err == nil || !strings.Contains(err.Error(), "--ready-timeout or --ready") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Clearing the arguments and the fresh list of a CLI recording (no saved server) does not make it
// a server.
func TestParityClearingServerListsOnACLIRecordingKeepsItACLI(t *testing.T) {
	t.Parallel()
	need(t, "python3")
	repo := oneOff(t, map[string]string{"cli.py": "print('hi')\n", "in.jsonl": `{"name":"a","args":[]}` + "\n"})
	record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "in.jsonl"), NoArgs: true, Fresh: []string{}})
	c, err := app.LoadConfig(repo)
	if err != nil || c == nil || len(c.HTTP) != 0 {
		t.Fatalf("%+v %v", c, err)
	}
}
