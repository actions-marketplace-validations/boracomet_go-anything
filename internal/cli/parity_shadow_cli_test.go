package cli

import (
	"net"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// `app shadow` from the command line (rust-anything's main.rs AppCmd::Shadow): its help, its
// refusals, and one request shadowed end to end with the output main.rs prints.

func TestParityShadowCLIHelpAndRefusals(t *testing.T) {
	stdout, _, status := appRun(t, t.TempDir(), "app", "shadow", "--help")
	if status != 0 || !strings.Contains(stdout, "app shadow [repo]") || !strings.Contains(stdout, "shadow/mismatches.jsonl") {
		t.Fatalf("%d\n%s", status, stdout)
	}
	for _, flag := range []string{"--build", "--listen", "--upstream", "--requests", "--timeout", "--keep", "--json"} {
		if !strings.Contains(stdout, flag) {
			t.Errorf("no %s in\n%s", flag, stdout)
		}
	}
	if _, stderr, status := appRun(t, t.TempDir(), "app", "shadow"); status != 2 || !strings.Contains(stderr, `"build" not set`) {
		t.Fatalf("%d %s", status, stderr)
	}
	if _, stderr, status := appRun(t, t.TempDir(), "app", "shadow", "--build", "x"); status != 2 || !strings.Contains(stderr, "record the server first") {
		t.Fatalf("%d %s", status, stderr)
	}
	if _, stderr, status := appRun(t, t.TempDir(), "app", "shadow", "--build", "x", "--requests", "0"); status != 2 || !strings.Contains(stderr, "--requests must be at least 1") {
		t.Fatalf("%d %s", status, stderr)
	}
}

const pshCLIServer = `import os, http.server
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = (self.path + " " + os.environ.get("FLAVOR", "plain") + "\n").encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *a):
        pass
http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

func TestParityShadowCLIPrintsTheMismatchAsAShapeAndExitsOne(t *testing.T) {
	if testing.Short() {
		t.Skip("runs real servers")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	repo := appRepo(t, map[string]string{
		"server.py":    pshCLIServer,
		"inputs.jsonl": "{\"name\":\"a\",\"path\":\"/a\"}\n",
	})
	if _, stderr, status := appRun(t, repo, "app", "record", ".", "--http", "--no-traps", "--inputs", "inputs.jsonl", "--", "python3", "server.py"); status != 0 {
		t.Fatal(stderr)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	answers := make(chan string, 1)
	go func() {
		deadline := time.Now().Add(120 * time.Second)
		for time.Now().Before(deadline) {
			if c, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
				c.Write([]byte("GET /secret-path HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n"))
				buf := make([]byte, 4096)
				n, _ := c.Read(buf)
				c.Close()
				answers <- string(buf[:n])
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		answers <- ""
	}()
	stdout, stderr, status := appRun(t, repo, "app", "shadow", ".", "--build", "env FLAVOR=spicy python3 server.py", "--listen", strconv.Itoa(port), "--requests", "1", "--keep")
	answer := <-answers
	if !strings.Contains(answer, "/secret-path plain") {
		t.Fatalf("the client did not get the original's answer: %q", answer)
	}
	if status != 1 || !strings.Contains(stderr, "1 mismatches across 1 compared responses") {
		t.Fatalf("%d\n%s\n%s", status, stdout, stderr)
	}
	for _, want := range []string{
		"Shadowing on http://127.0.0.1:" + strconv.Itoa(port) + ": answers come from the original, `env FLAVOR=spicy python3 server.py` is compared",
		"- GET ",
		": body (text)",
		"0/1 responses matched (1 selected, 1 eligible, 1 requests)",
		"1 distinct difference in 1 case:",
		filepath.Join("go", "app-cases", "shadow", "mismatches.jsonl") + "\n",
		"Kept: ",
		"app record --inputs ",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("no %q in\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "secret-path") || strings.Contains(stdout, "spicy\n") {
		t.Errorf("a value in the output:\n%s", stdout)
	}
}
