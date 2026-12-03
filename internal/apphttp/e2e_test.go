package apphttp_test

import (
	"encoding/json"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/app"
	_ "github.com/boracomet/go-anything/internal/apphttp"
)

// End-to-end tests with real servers: rust-anything's tests/http.rs, the parts about recording
// and replaying servers, ported, and the JSON servers of testdata/fixtures/app/http-json.

func need(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs real servers")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// fixture copies testdata/fixtures/app/<name> into a temporary repository.
func fixture(t *testing.T, name string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	copyDir(t, filepath.Join("..", "..", "testdata", "fixtures", "app", name), repo)
	return repo
}

// oneOff is a repository holding the given files.
func oneOff(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	for path, text := range files {
		full := filepath.Join(repo, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func yes() *bool { b := true; return &b }

// options are a server recording's: no traps unless the test asks.
func options(repo string, run ...string) app.RecordOptions {
	return app.RecordOptions{Repo: repo, Run: run, HTTP: yes()}
}

func record(t *testing.T, o app.RecordOptions) *app.RecordOutcome {
	t.Helper()
	out, err := app.Record(o)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func replay(t *testing.T, repo, build string) *app.ReplayOutcome {
	t.Helper()
	out, err := app.Replay(app.ReplayOptions{Repo: repo, Build: build, HTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func httpFile(t *testing.T, repo, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(app.Dir(repo), "http", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func fields(o *app.ReplayOutcome) []string {
	var out []string
	for _, f := range o.Failures {
		for _, p := range f.Problems {
			out = append(out, p.Field)
		}
	}
	return out
}

// tserve is rust-anything's small server, in Python and in TypeScript: recorded with traps and
// replayed against itself (every case passes) and against a copy whose division-by-zero message
// changed (only the /div/ cases fail, on the body, at the changed character).
func TestTServeRecordsAndReplaysItselfAndCatchesAChangedMessage(t *testing.T) {
	for _, lang := range []struct{ name, runtime, source string }{
		{"python", "python3", "server.py"},
		{"ts", "node", "server.js"},
	} {
		t.Run(lang.name, func(t *testing.T) {
			t.Parallel()
			need(t, lang.runtime)
			repo := fixture(t, filepath.Join("http", lang.name))
			text, err := os.ReadFile(filepath.Join(repo, lang.source))
			if err != nil || !strings.Contains(string(text), "division by zero") {
				t.Fatal(err)
			}
			stem, ext, _ := strings.Cut(lang.source, ".")
			bug := stem + "_bug." + ext
			os.WriteFile(filepath.Join(repo, bug), []byte(strings.ReplaceAll(string(text), "division by zero", "divide by zero")), 0o644)

			o := options(repo, lang.runtime, lang.source)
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

			original := replay(t, repo, "")
			if original.Passed != original.Total {
				t.Fatalf("%+v", original.Failures)
			}
			buggy := replay(t, repo, lang.runtime+" "+bug)
			if len(buggy.Failures) == 0 {
				t.Fatal("the changed message was not caught")
			}
			for _, f := range buggy.Failures {
				if f.Args[0] != "GET" || !strings.HasPrefix(f.Args[1], "/div/") {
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
			if len(buggy.Groups) != 1 || buggy.Groups[0].Cases != len(buggy.Failures) || buggy.Groups[0].Label() != "body (text)" {
				t.Errorf("%+v", buggy.Groups)
			}
			report, _ := os.ReadFile(buggy.Report)
			for _, want := range []string{"## Distinct differences", "at body, line 1, column 12, char 11: "} {
				if !strings.Contains(string(report), want) {
					t.Errorf("%s not in\n%s", want, report)
				}
			}
			if err := app.Redacted(buggy); err != nil {
				t.Fatal(err)
			}
			report, _ = os.ReadFile(buggy.Report)
			if strings.Contains(string(report), "zero") || strings.Contains(string(report), "/div/") || !strings.Contains(string(report), "body (text), line 1, column 12") {
				t.Errorf("%s", report)
			}
			if buggy.Failures[0].Args[0] != "GET" {
				t.Errorf("the method is kept when redacted: %v", buggy.Failures[0].Args)
			}
		})
	}
}

// headerServer's headers change with its first argument: noetag, cors, cache, or none.
const headerServer = `import os, sys
from http.server import BaseHTTPRequestHandler, HTTPServer

MODE = sys.argv[1] if len(sys.argv) > 1 else ""


class H(BaseHTTPRequestHandler):
    def do_GET(self):
        body = b'{"ok":true}'
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Cache-Control", "max-age=60" if MODE == "cache" else "no-store")
        if MODE != "noetag":
            self.send_header("ETag", '"v1"')
        if MODE == "cors":
            self.send_header("Access-Control-Allow-Origin", "*")
            self.send_header("Content-Disposition", "attachment; filename=x.exe")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

func TestReplayComparesTheHeadersTheOriginalSentAndThoseItDidNot(t *testing.T) {
	t.Parallel()
	need(t, "python3")
	repo := oneOff(t, map[string]string{"server.py": headerServer, "inputs.jsonl": `{"name":"a","path":"/a"}` + "\n"})
	o := options(repo, "python3", "server.py")
	o.Inputs = filepath.Join(repo, "inputs.jsonl")
	if out := record(t, o); out.Cases != 1 {
		t.Fatalf("%+v", out)
	}
	if same := replay(t, repo, "python3 server.py"); same.Passed != 1 {
		t.Fatalf("%+v", same.Failures)
	}
	for mode, want := range map[string][]string{
		"noetag": {"header etag"},
		"cors":   {"header access-control-allow-origin", "header content-disposition"},
		"cache":  {"header cache-control"},
	} {
		if got := fields(replay(t, repo, "python3 server.py "+mode)); !slices.Equal(got, want) {
			t.Errorf("%s: %v", mode, got)
		}
	}
}

func TestCurlExamplesTheRecorderCannotReadAreListed(t *testing.T) {
	t.Parallel()
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"server.py": headerServer,
		"README.md": "```sh\ncurl http://localhost:8080/a\ncurl --compressed -u admin:secret http://localhost:8080/admin\ncurl --frobnicate http://localhost:8080/b\n```\n",
	})
	out := record(t, options(repo, "python3", "server.py"))
	if out.Examples != 1 {
		t.Fatalf("%+v", out)
	}
	if !slices.ContainsFunc(out.SkippedExamples, func(l string) bool { return strings.Contains(l, "--frobnicate") }) {
		t.Errorf("%v", out.SkippedExamples)
	}
}

const counterServer = `const http = require("node:http");
let n = 0;
http.createServer((req, res) => {
  if (req.method === "POST" && req.url === "/add") n += 1;
  res.writeHead(200, { "content-type": "text/plain" });
  res.end(String(n));
}).listen(Number(process.env.PORT), "127.0.0.1");
`

// Recording sends requests in case-name order, and replay must too: as file names,
// `add-again.toml` comes before `add.toml`, and a server with state answers differently.
func TestReplaySendsCasesInTheOrderTheyWereRecorded(t *testing.T) {
	t.Parallel()
	need(t, "node")
	repo := oneOff(t, map[string]string{
		"server.js":    counterServer,
		"inputs.jsonl": `{"name":"add","method":"POST","path":"/add"}` + "\n" + `{"name":"add-again","method":"POST","path":"/add"}` + "\n",
	})
	o := options(repo, "node", "server.js")
	o.Inputs = filepath.Join(repo, "inputs.jsonl")
	record(t, o)
	if again := httpFile(t, repo, "add-again.body"); again != "2" {
		t.Errorf("%q", again)
	}
	if out := replay(t, repo, ""); out.Passed != 2 {
		t.Errorf("%+v", out.Failures)
	}
}

// Requests run in name order against one server, so state carries from case to case: the same
// request after a write is a case of its own.
func TestRecordKeepsANamedInputThatRepeatsAnEarlierRequest(t *testing.T) {
	t.Parallel()
	need(t, "node")
	repo := oneOff(t, map[string]string{
		"server.js": counterServer,
		"inputs.jsonl": `{"name":"1-count","path":"/count"}` + "\n" +
			`{"name":"2-add","method":"POST","path":"/add"}` + "\n" +
			`{"name":"3-count-again","path":"/count"}` + "\n",
	})
	o := options(repo, "node", "server.js")
	o.Inputs = filepath.Join(repo, "inputs.jsonl")
	if out := record(t, o); out.Cases != 3 {
		t.Fatalf("%+v", out)
	}
	if first, again := httpFile(t, repo, "1-count.body"), httpFile(t, repo, "3-count-again.body"); first != "0" || again != "1" {
		t.Errorf("%q %q", first, again)
	}
	if out := replay(t, repo, ""); out.Passed != 3 {
		t.Errorf("%+v", out.Failures)
	}
}

func TestRecordKeepsDistinctRequestsWithTheSameName(t *testing.T) {
	t.Parallel()
	need(t, "node")
	repo := fixture(t, "http/ts")
	os.Remove(filepath.Join(repo, "README.md"))
	os.WriteFile(filepath.Join(repo, "inputs.jsonl"), []byte(`{"name":"request","path":"/hello"}`+"\n"+
		`{"name":"request-003","path":"/div/1/1"}`+"\n"+
		`{"name":"request","path":"/div/2/1"}`+"\n"), 0o644)
	o := options(repo, "node", "server.js")
	o.Inputs = filepath.Join(repo, "inputs.jsonl")
	if out := record(t, o); out.Cases != 3 {
		t.Fatalf("%+v", out)
	}
	entries, _ := os.ReadDir(filepath.Join(app.Dir(repo), "http"))
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".toml") {
			names = append(names, e.Name())
		}
	}
	if !slices.Equal(names, []string{"request-003.toml", "request-3.toml", "request.toml"}) {
		t.Errorf("%v", names)
	}
	if out := replay(t, repo, ""); out.Passed != 3 {
		t.Errorf("%+v", out.Failures)
	}
}

const lateHealth = `import os
from http.server import BaseHTTPRequestHandler, HTTPServer

STATE = {"health": 0}


class H(BaseHTTPRequestHandler):
    def do_GET(self):
        # The port is open, the routes are not: what a framework does while it warms up.
        ready = STATE["health"] >= 3
        if self.path == "/health":
            STATE["health"] += 1
        if not ready and self.path == "/health":
            body = b'{"error":"no route"}'
            self.send_response(404)
        elif not ready:
            body = b'{"ready":false}'
            self.send_response(503)
        else:
            body = b'{"ok":true}'
            self.send_response(200)
        if self.path != "/health":
            open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "served.txt"), "a").write(
                "%d\n" % (200 if ready else 503)
            )
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

// The port accepting a connection is not the app being ready: with `--ready`, no case reaches
// an app that still answers 503.
func TestAReadyRequestWaitsUntilTheRoutesAnswer(t *testing.T) {
	t.Parallel()
	need(t, "python3")
	repo := oneOff(t, map[string]string{"server.py": lateHealth, "inputs.jsonl": `{"name":"ok","path":"/"}` + "\n"})
	o := options(repo, "python3", "server.py")
	o.Inputs = filepath.Join(repo, "inputs.jsonl")
	o.ReadyReq = "GET /health"
	if out := record(t, o); out.Cases != 1 {
		t.Fatalf("%+v", out)
	}
	saved, _ := os.ReadFile(filepath.Join(app.Dir(repo), app.ConfigFile))
	if !strings.Contains(string(saved), "GET /health") {
		t.Errorf("the request is not saved: %s", saved)
	}
	served, _ := os.ReadFile(filepath.Join(repo, "served.txt"))
	statuses := strings.Fields(string(served))
	if len(statuses) == 0 || slices.ContainsFunc(statuses, func(s string) bool { return s != "200" }) {
		t.Errorf("a case reached a not-ready app: %v", statuses)
	}
}

const pidServer = `import os, sys
from http.server import BaseHTTPRequestHandler, HTTPServer

open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "server.pid"), "w").write(str(os.getpid()))


class H(BaseHTTPRequestHandler):
    def do_GET(self):
        never = sys.argv[1:] == ["never-ready"]
        body = b'' if never else b'{"ok":true}'
        self.send_response(503 if never else 200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

// alive says whether pid is a process that can still run: `kill -0` also succeeds for a zombie.
func alive(t *testing.T, pid string) bool {
	t.Helper()
	out, err := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			t.Fatal(err)
		}
	}
	stat := strings.TrimSpace(string(out))
	// Z is a zombie; E is macOS's "exiting": the process was killed and is being torn down, and
	// the kernel's kill(-pgid, 0), which `stop` waits on, already skips it. Under load a test can
	// look between the two.
	return stat != "" && !strings.HasPrefix(stat, "Z") && !strings.HasPrefix(stat, "E")
}

func pidOf(t *testing.T, repo string) string {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(repo, "server.pid"))
	pid := strings.TrimSpace(string(data))
	if pid != "" {
		t.Cleanup(func() {
			if n, err := strconv.Atoi(pid); err == nil {
				if p, err := os.FindProcess(n); err == nil {
					p.Kill()
				}
			}
		})
	}
	return pid
}

// A server left behind keeps the next run's port company and answers requests meant for a fresh
// start: record and replay each start their own and stop it.
func TestServersAreStoppedAfterRecordAndReplay(t *testing.T) {
	t.Parallel()
	need(t, "python3", "ps")
	repo := oneOff(t, map[string]string{"server.py": pidServer, "inputs.jsonl": `{"name":"ok","path":"/"}` + "\n"})
	o := options(repo, "python3", "server.py")
	o.Inputs = filepath.Join(repo, "inputs.jsonl")
	record(t, o)
	recorded := pidOf(t, repo)
	if recorded == "" || alive(t, recorded) {
		t.Fatalf("the recording's server (%q) is still running", recorded)
	}
	os.Remove(filepath.Join(repo, "server.pid"))
	if out := replay(t, repo, ""); out.Passed != 1 {
		t.Fatalf("%+v", out.Failures)
	}
	started := pidOf(t, repo)
	if started == "" || started == recorded {
		t.Fatalf("the replay did not start its own server: %q %q", started, recorded)
	}
	if alive(t, started) {
		t.Errorf("the server (pid %s) is still running after replay", started)
	}
}

// The failure path of `--ready`: the error names the request and the last status, and the server
// is stopped.
func TestAReadyRequestThatNeverAnswers2xxFailsAndStopsTheServer(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "darwin" && os.Getenv("GITHUB_ACTIONS") == "true" {
		// On GitHub's macOS runners the server is reported as not listening within the ready
		// timeout (2s, then 10s), where it listens at once on a Mac by hand and on Linux CI. Not
		// understood yet; listed in docs/STATUS.md.
		t.Skip("known: fails on GitHub's macOS runners only, see docs/STATUS.md")
	}
	need(t, "python3", "ps")
	repo := oneOff(t, map[string]string{"server.py": pidServer, "inputs.jsonl": `{"name":"ok","path":"/"}` + "\n"})
	o := options(repo, "python3", "server.py", "never-ready")
	o.Inputs = filepath.Join(repo, "inputs.jsonl")
	o.ReadyReq = "GET /health"
	// Long enough for Python to start listening on a loaded runner (2s was not, on macOS CI), so
	// what fails is the ready request, not the listening.
	secs := uint64(10)
	o.ReadySecs = &secs
	started := time.Now()
	_, err := app.Record(o)
	if err == nil {
		t.Fatal("a server that never answers 2xx was recorded")
	}
	for _, want := range []string{"did not answer 2xx", "status 503", "GET /health"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s not in %v", want, err)
		}
	}
	if waited := time.Since(started); waited > 30*time.Second {
		t.Errorf("waited %v", waited)
	}
	pid := pidOf(t, repo)
	if pid == "" {
		t.Fatal("the server never started")
	}
	if alive(t, pid) {
		t.Errorf("the server (pid %s) is still running after the failed record", pid)
	}
}

// exitsOrWaits never listens, or exits 3 at once with `exit`.
const exitsOrWaits = `import sys, time
if sys.argv[1:] == ["exit"]:
    sys.exit(3)
time.sleep(600)
`

func TestAPortThatIsTakenIsNamedBeforeTheBuildRuns(t *testing.T) {
	t.Parallel()
	need(t, "python3")
	repo := oneOff(t, map[string]string{"server.py": exitsOrWaits})
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := taken.Addr().(*net.TCPAddr).Port
	o := options(repo, "python3", "server.py")
	o.Port = &port
	_, err = app.Record(o)
	if err == nil || !strings.Contains(err.Error(), "port "+strconv.Itoa(port)+" is already in use") {
		t.Fatal(err)
	}
}

func TestAReadyTimeoutShortensTheWaitForAServerThatNeverListens(t *testing.T) {
	t.Parallel()
	need(t, "python3")
	repo := oneOff(t, map[string]string{"server.py": exitsOrWaits})
	o := options(repo, "python3", "server.py")
	secs := uint64(1)
	o.ReadySecs = &secs
	started := time.Now()
	_, err := app.Record(o)
	if err == nil || !strings.Contains(err.Error(), "did not listen within 1s") {
		t.Fatal(err)
	}
	if waited := time.Since(started); waited > 30*time.Second {
		t.Errorf("waited %v", waited)
	}
	if _, err := os.Stat(filepath.Join(app.Dir(repo), app.ConfigFile)); err == nil {
		t.Error("a failed record wrote its settings")
	}
}

func TestABuildThatExitsBeforeListeningSaysSo(t *testing.T) {
	t.Parallel()
	need(t, "python3")
	repo := oneOff(t, map[string]string{"server.py": exitsOrWaits})
	_, err := app.Record(options(repo, "python3", "server.py", "exit"))
	if err == nil {
		t.Fatal("a server that exits was recorded")
	}
	for _, want := range []string{"before listening", "exited", "exit status 3"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s not in %v", want, err)
		}
	}
}

// `--fresh data` gives every start its own copy of data/, `--arg` reaches every start, and both
// are saved for replay.
func TestFreshFilesAndArgumentsReachEveryStart(t *testing.T) {
	t.Parallel()
	need(t, "node")
	repo := oneOff(t, map[string]string{
		"data/count.txt": "0",
		"counter.js": "const http = require('http');\nconst fs = require('fs');\n" +
			"const file = process.argv[2];\n" +
			"http.createServer((req, res) => {\n" +
			"  let n = Number(fs.readFileSync(file, 'utf8'));\n" +
			"  if (req.method === 'POST') { n += 1; fs.writeFileSync(file, String(n)); }\n" +
			"  setTimeout(() => res.end(String(n)), 1);\n" +
			"}).listen(Number(process.env.PORT), '127.0.0.1');\n",
		"inputs.jsonl": `{"name":"a1","method":"POST","path":"/"}` + "\n" + `{"name":"a2","path":"/"}` + "\n",
	})
	pace := uint64(5)
	o := app.RecordOptions{Repo: repo, Run: []string{"node", "counter.js"}, Inputs: filepath.Join(repo, "inputs.jsonl"),
		ServerArgs: []string{"data/count.txt"}, ServerOnly: true, PaceMS: &pace, Fresh: []string{"data"}}
	out := record(t, o)
	if len(out.Noisy) > 0 {
		t.Errorf("%+v", out.Noise)
	}
	if body := httpFile(t, repo, "a2.body"); body != "1" {
		t.Errorf("%q", body)
	}
	if untouched, _ := os.ReadFile(filepath.Join(repo, "data", "count.txt")); string(untouched) != "0" {
		t.Errorf("the repository's own file changed: %q", untouched)
	}
	config, err := app.LoadConfig(repo)
	if err != nil {
		t.Fatal(err)
	}
	var saved struct {
		Args   []string `json:"args"`
		Fresh  []string `json:"fresh"`
		PaceMS *uint64  `json:"pace_ms"`
	}
	if err := json.Unmarshal(config.HTTP, &saved); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(saved.Args, []string{"data/count.txt"}) || !slices.Equal(saved.Fresh, []string{"data"}) || saved.PaceMS == nil || *saved.PaceMS != 5 {
		t.Errorf("%s", config.HTTP)
	}
	if replayed := replay(t, repo, ""); replayed.Passed != 2 {
		t.Errorf("%+v", replayed.Failures)
	}
}

// A second recording with no --port uses the saved one.
func TestARecordingAgainUsesTheSavedFixedPort(t *testing.T) {
	t.Parallel()
	need(t, "node")
	repo := fixture(t, "http/ts")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	server := filepath.Join(repo, "server.js")
	text, _ := os.ReadFile(server)
	os.WriteFile(server, []byte("if (Number(process.env.PORT) !== "+strconv.Itoa(port)+") process.exit(2);\n"+string(text)), 0o644)
	o := options(repo, "node", "server.js")
	o.Port = &port
	if first := record(t, o); first.Cases == 0 {
		t.Fatal("nothing recorded")
	}
	if second := record(t, options(repo, "node", "server.js")); second.Cases == 0 {
		t.Fatal("nothing recorded")
	}
}

// dataServer answers with its path and the value of MY_GA_TEST_TOKEN.
const dataServer = `import os, http.server
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = f"{self.path} {os.environ.get('MY_GA_TEST_TOKEN', '')}\n".encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *a):
        pass
http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

func TestARecordingThatWouldHoldASecretIsRefused(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{"server.py": dataServer, "inputs.jsonl": `{"name":"a","path":"/a"}` + "\n"})
	t.Setenv("MY_GA_TEST_TOKEN", "supersecret123")
	o := options(repo, "python3", "server.py")
	o.Inputs = filepath.Join(repo, "inputs.jsonl")
	_, err := app.Record(o)
	if err == nil || !strings.Contains(err.Error(), "MY_GA_TEST_TOKEN") || strings.Contains(err.Error(), "supersecret123") {
		t.Fatal(err)
	}
	filepath.WalkDir(filepath.Join(repo, "go"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if data, _ := os.ReadFile(path); strings.Contains(string(data), "supersecret123") {
				t.Errorf("the secret was written to %s", path)
			}
		}
		return nil
	})
}

// The JSON servers of testdata/fixtures/app/http-json, recorded and replayed against themselves
// and against copies that differ in one thing each.
func TestJSONServersReportEachDifference(t *testing.T) {
	for _, lang := range []struct{ name, runtime, source string }{
		{"python", "python3", "server.py"},
		{"node", "node", "server.js"},
	} {
		t.Run(lang.name, func(t *testing.T) {
			t.Parallel()
			need(t, lang.runtime)
			repo := fixture(t, filepath.Join("http-json", lang.name))
			text, err := os.ReadFile(filepath.Join(repo, lang.source))
			if err != nil {
				t.Fatal(err)
			}
			stem, ext, _ := strings.Cut(lang.source, ".")
			variant := func(name, old, new string) string {
				if !strings.Contains(string(text), old) {
					t.Fatalf("%s: no %q in the server", name, old)
				}
				file := stem + "_" + name + "." + ext
				os.WriteFile(filepath.Join(repo, file), []byte(strings.Replace(string(text), old, new, 1)), 0o644)
				return lang.runtime + " " + file
			}
			status := variant("status", "STATUS_CREATED = 201", "STATUS_CREATED = 200")
			header := variant("header", `API_VERSION = "1"`, `API_VERSION = "2"`)
			price := map[string]string{"python": `"pear", "price": 5`, "node": `name: "pear", price: 5`}[lang.name]
			value := variant("value", price, strings.Replace(price, "5", "6", 1))
			order := map[string][2]string{
				"python": {`{"id": 3, "name": given["name"], "price": given.get("price", 0)}`, `{"name": given["name"], "id": 3, "price": given.get("price", 0)}`},
				"node":   {`{ id: 3, name: given.name, price: given.price ?? 0 }`, `{ name: given.name, id: 3, price: given.price ?? 0 }`},
			}[lang.name]
			keys := variant("order", order[0], order[1])

			recorded := record(t, options(repo, lang.runtime, lang.source))
			if recorded.Examples != 5 || len(recorded.Unstable) > 0 || len(recorded.TimedOut) > 0 {
				t.Fatalf("%+v", recorded)
			}
			// The timestamp differs between the two runs: a wildcard over the part that differed,
			// not a refusal. Only the part that differed: a replay a second later can fail it,
			// which is what the timestamps normalizer is for, so the replays below use it.
			if !slices.Equal(recorded.Noisy, []string{"example-005-get-time"}) {
				t.Errorf("%+v", recorded.Noise)
			}
			if body := httpFile(t, repo, "example-005-get-time.body"); !strings.Contains(body, "[..]") {
				t.Errorf("%q", body)
			}
			o := options(repo, lang.runtime, lang.source)
			o.Normalize = []string{"timestamps"}
			if recorded = record(t, o); len(recorded.Noisy) != 0 {
				t.Errorf("%+v", recorded.Noise)
			}
			if body := httpFile(t, repo, "example-005-get-time.body"); body != `{"now":"[..]"}` {
				t.Errorf("%q", body)
			}
			if same := replay(t, repo, ""); same.Passed != same.Total || same.Total != recorded.Cases {
				t.Fatalf("%+v", same.Failures)
			}
			byCase := func(o *app.ReplayOutcome) map[string][]string {
				out := map[string][]string{}
				for _, f := range o.Failures {
					for _, p := range f.Problems {
						out[f.Case] = append(out[f.Case], p.Field)
					}
				}
				return out
			}
			if got := byCase(replay(t, repo, status)); !slices.Equal(got["example-004-post-items"], []string{"status"}) || len(got) != 1 {
				t.Errorf("status: %v", got)
			}
			// Every answer carries the version, the 404s too.
			got := byCase(replay(t, repo, header))
			if len(got) != recorded.Cases {
				t.Errorf("header: %v", got)
			}
			for c, f := range got {
				if !slices.Equal(f, []string{"header x-api-version"}) {
					t.Errorf("header: %s: %v", c, f)
				}
			}
			valued := replay(t, repo, value)
			for _, f := range valued.Failures {
				if len(f.Problems) != 1 || f.Problems[0].Field != "body" {
					t.Errorf("value: %+v", f)
				}
			}
			if len(valued.Failures) == 0 {
				t.Error("value: the changed price was not caught")
			}
			if got := byCase(replay(t, repo, keys)); !slices.Equal(got["example-004-post-items"], []string{"body"}) {
				t.Errorf("key order without the normalizer: %v", got)
			}

			// Recorded with key-order too, the reordered keys pass.
			o.Normalize = []string{"key-order", "timestamps"}
			if again := record(t, o); len(again.Noisy) != 0 {
				t.Errorf("%+v", again.Noise)
			}
			if out := replay(t, repo, keys); out.Passed != out.Total {
				t.Errorf("key order with the normalizer: %+v", out.Failures)
			}
			if out := replay(t, repo, status); out.Passed == out.Total {
				t.Error("the status difference passes with the normalizers")
			}
		})
	}
}
