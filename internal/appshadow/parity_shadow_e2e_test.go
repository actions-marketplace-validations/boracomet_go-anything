package appshadow_test

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/app"
	_ "github.com/boracomet/go-anything/internal/apphttp"
	"github.com/boracomet/go-anything/internal/appshadow"
)

// End-to-end tests of `app shadow` with real servers: rust-anything's tests/http.rs and
// tests/effects.rs shadow tests, ported.

func pshNeed(t *testing.T, tools ...string) {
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

func pshFixture(t *testing.T, name string) string {
	t.Helper()
	from := filepath.Join("..", "..", "testdata", "fixtures", "app", name)
	repo := filepath.Join(t.TempDir(), "repo")
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(repo, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(repo, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func pshWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// pshPort is a loopback port free right now.
func pshPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// pshAsk sends one raw request to port, retrying while the proxy is not accepting yet, and
// returns the whole answer.
func pshAsk(t *testing.T, port int, raw string) string {
	t.Helper()
	deadline := time.Now().Add(120 * time.Second)
	for {
		if c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			defer c.Close()
			if _, err := c.Write([]byte(raw)); err != nil {
				t.Fatal(err)
			}
			out, _ := io.ReadAll(c)
			return string(out)
		}
		if time.Now().After(deadline) {
			t.Fatal("the proxy never listened")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type pshResult struct {
	out *appshadow.Outcome
	err error
}

func pshStart(opts appshadow.Options) chan pshResult {
	done := make(chan pshResult, 1)
	go func() {
		out, err := appshadow.Shadow(opts)
		done <- pshResult{out, err}
	}()
	return done
}

func pshRecord(t *testing.T, o app.RecordOptions) *app.RecordOutcome {
	t.Helper()
	out, err := app.Record(o)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func pshYes() *bool { b := true; return &b }

func TestParityShadowAnswersWithTheOriginalAndLogsTheBuildMismatchAsAShape(t *testing.T) {
	pshNeed(t, "node")
	repo := pshFixture(t, filepath.Join("http", "ts"))
	source, err := os.ReadFile(filepath.Join(repo, "server.js"))
	if err != nil {
		t.Fatal(err)
	}
	pshWrite(t, filepath.Join(repo, "server_bug.js"), strings.ReplaceAll(string(source), "division by zero", "divide by zero"))
	pshRecord(t, app.RecordOptions{Repo: repo, Run: []string{"node", "server.js"}, HTTP: pshYes()})

	port := pshPort(t)
	three := 3
	done := pshStart(appshadow.Options{Repo: repo, Build: "node server_bug.js", Listen: port, Requests: &three, Keep: true})
	hello := pshAsk(t, port, "GET /hello HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n")
	if !strings.Contains(hello, `{"message":"hello"}`) {
		t.Fatal(hello)
	}
	upper := pshAsk(t, port, "POST /upper HTTP/1.1\r\nHost: localhost\r\nContent-Length: 11\r\nConnection: close\r\n\r\nhello world")
	if !strings.Contains(upper, "HELLO WORLD") {
		t.Fatal(upper)
	}
	div := pshAsk(t, port, "GET /div/5/0 HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n")
	if !strings.HasPrefix(div, "HTTP/1.1 400") || !strings.Contains(div, "error: division by zero") {
		t.Fatal(div)
	}

	res := <-done
	if res.err != nil {
		t.Fatal(res.err)
	}
	outcome := res.out
	if outcome.Requests != 3 || outcome.Matched != 2 || len(outcome.Mismatches) != 1 {
		t.Fatalf("%+v", outcome)
	}
	var fields []string
	for _, p := range outcome.Mismatches[0].Problems {
		fields = append(fields, p.Field)
	}
	if !slices.Equal(fields, []string{"body"}) {
		t.Fatalf("%v", fields)
	}
	at := outcome.Mismatches[0].Problems[0].At
	if at == nil || at.Channel != "body" || at.Kind != "text" || at.Context != nil {
		t.Fatalf("%+v", at)
	}
	if len(outcome.Groups) != 1 {
		t.Fatalf("%+v", outcome.Groups)
	}
	text := fmt.Sprintf("%+v %+v %+v", outcome, outcome.Mismatches, *at)
	if strings.Contains(text, "zero") || strings.Contains(text, "/div") {
		t.Fatal(text)
	}

	logData, err := os.ReadFile(outcome.Log)
	if err != nil {
		t.Fatal(err)
	}
	log := string(logData)
	if strings.Count(log, "\n") != 1 || !strings.Contains(log, `"body"`) || !strings.Contains(log, `"kind":"text"`) || !strings.HasPrefix(log, `{"case":"GET `) {
		t.Fatal(log)
	}
	if strings.Contains(log, "zero") || strings.Contains(log, "/div") {
		t.Fatal(log)
	}

	if outcome.Inputs == "" {
		t.Fatal("no kept inputs")
	}
	inputs, err := os.ReadFile(outcome.Inputs)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(inputs), "\n") != 1 || !strings.Contains(string(inputs), `"path":"/div/5/0"`) {
		t.Fatal(string(inputs))
	}
	rerecorded := pshRecord(t, app.RecordOptions{Repo: repo, Inputs: outcome.Inputs})
	if rerecorded.Inputs != 1 {
		t.Fatalf("%+v", rerecorded)
	}
	bug, err := app.Replay(app.ReplayOptions{Repo: repo, Build: "node server_bug.js", HTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(bug.Failures, func(f app.Failure) bool { return strings.HasPrefix(f.Case, "input-") }) {
		t.Fatalf("%+v", bug.Failures)
	}
}

// pshDataServer answers `<path> <data.txt> <MY_RA_TEST_TOKEN>` (tests/http.rs DATA_SERVER).
const pshDataServer = `import os, http.server
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        data = open("data.txt").read().strip()
        if self.path == "/b" and "break" in data:
            open("stop", "w").close()
        body = f"{self.path} {data} {os.environ.get('MY_RA_TEST_TOKEN', '')}\n".encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *a):
        pass
http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

func TestParityShadowNamesARequestTheOriginalDidNotAnswer(t *testing.T) {
	pshNeed(t, "python3")
	repo := filepath.Join(t.TempDir(), "repo")
	pshWrite(t, filepath.Join(repo, "server.py"), pshDataServer)
	pshWrite(t, filepath.Join(repo, "data.txt"), "v1\n")
	pshWrite(t, filepath.Join(repo, "inputs.jsonl"), "{\"name\":\"a\",\"path\":\"/a\"}\n{\"name\":\"b\",\"path\":\"/b\"}\n")
	t.Setenv("MY_RA_TEST_TOKEN", "")
	pshRecord(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "server.py"}, HTTP: pshYes()})

	upstream := "127.0.0.1:" + strconv.Itoa(pshPort(t))
	port := pshPort(t)
	one, secs := 1, uint64(5)
	done := pshStart(appshadow.Options{Repo: repo, Build: "python3 server.py", Listen: port, Upstream: upstream, Requests: &one, TimeoutSecs: &secs})
	answer := pshAsk(t, port, "GET /a HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n")
	res := <-done
	if res.err != nil {
		t.Fatal(res.err)
	}
	outcome := res.out
	if !strings.HasPrefix(answer, "HTTP/1.1 502") {
		t.Fatal(answer)
	}
	if outcome.Requests != 1 || outcome.Matched != 0 || len(outcome.Mismatches) != 1 {
		t.Fatalf("%+v", outcome)
	}
	p := outcome.Mismatches[0].Problems[0]
	if p.Field != "original" || !strings.Contains(p.Detail, "not sent") {
		t.Fatalf("%+v", p)
	}
}

// pshMailServer mails `MAILS` welcome messages per POST /signup (tests/effects.rs SERVER).
const pshMailServer = `import json, os, smtplib
from email.message import EmailMessage
from http.server import BaseHTTPRequestHandler, HTTPServer

MAILS = int(os.environ.get("MAILS", "1"))

class H(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def reply(self, code, body):
        data = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        self.reply(200, {"ok": True})

    def do_POST(self):
        n = int(self.headers.get("Content-Length", "0"))
        user = json.loads(self.rfile.read(n) or b"{}").get("user", "nobody")
        for _ in range(MAILS):
            m = EmailMessage()
            m["From"] = "app@example.test"
            m["To"] = user + "@example.test"
            m["Subject"] = "welcome"
            m.set_content("hi " + user)
            with smtplib.SMTP(os.environ["SMTP_HOST"], int(os.environ["SMTP_PORT"]), local_hostname="localhost") as s:
                s.send_message(m)
        self.reply(201, {"user": user})

HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

// pshCountingSMTP is an SMTP server that counts the messages it is sent.
func pshCountingSMTP(t *testing.T) (int, *atomic.Int64) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var mails atomic.Int64
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				c.Write([]byte("220 test\r\n"))
				lines := bufio.NewReader(c)
				data := false
				for {
					line, err := lines.ReadString('\n')
					if err != nil {
						return
					}
					var reply string
					upper := strings.ToUpper(line)
					switch {
					case data:
						if strings.TrimRight(line, "\r\n") == "." {
							data = false
							mails.Add(1)
							reply = "250 ok\r\n"
						}
					case strings.HasPrefix(upper, "DATA"):
						data = true
						reply = "354 go on\r\n"
					case strings.HasPrefix(upper, "QUIT"):
						c.Write([]byte("221 bye\r\n"))
						return
					default:
						reply = "250 ok\r\n"
					}
					c.Write([]byte(reply))
				}
			}(c)
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, &mails
}

func TestParityShadowLetsTheOriginalMailOnceAndSendsTheBuildMailToASink(t *testing.T) {
	pshNeed(t, "python3")
	repo := filepath.Join(t.TempDir(), "repo")
	pshWrite(t, filepath.Join(repo, "server.py"), pshMailServer)
	pshWrite(t, filepath.Join(repo, "twice.py"), strings.Replace(pshMailServer, `"MAILS", "1"`, `"MAILS", "2"`, 1))
	pshWrite(t, filepath.Join(repo, "inputs.jsonl"), "{\"name\": \"health\", \"method\": \"GET\", \"path\": \"/health\"}\n")
	recordPort := pshPort(t)
	pshRecord(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "server.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Name: "server", HTTP: pshYes(), Port: &recordPort})

	smtpPort, mails := pshCountingSMTP(t)
	originalPort := pshPort(t)
	original := exec.Command("python3", "server.py")
	original.Dir = repo
	original.Env = append(os.Environ(), "PORT="+strconv.Itoa(originalPort), "SMTP_HOST=127.0.0.1", "SMTP_PORT="+strconv.Itoa(smtpPort))
	if err := original.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { original.Process.Kill(); original.Wait() }()
	deadline := time.Now().Add(60 * time.Second)
	for {
		if c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(originalPort)); err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the original never listened")
		}
		time.Sleep(50 * time.Millisecond)
	}

	port := pshPort(t)
	one := 1
	done := pshStart(appshadow.Options{Repo: repo, Build: "python3 twice.py", Listen: port, Upstream: "127.0.0.1:" + strconv.Itoa(originalPort), Requests: &one})
	body := `{"user": "erin"}`
	answer := pshAsk(t, port, fmt.Sprintf("POST /signup HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(body), body))
	res := <-done
	if res.err != nil {
		t.Fatal(res.err)
	}
	outcome := res.out
	if !strings.Contains(answer, "201") || !strings.Contains(answer, `"erin"`) {
		t.Fatal(answer)
	}
	if outcome.Requests != 1 || outcome.Matched != 1 {
		t.Fatalf("%+v", outcome)
	}
	if n := mails.Load(); n != 1 {
		t.Fatalf("the build mailed outside the sink: %d mails", n)
	}
}
