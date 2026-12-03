//go:build unix

package apphttp_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/app"
)

// phttpSlowServer takes a minute to answer `/slow`, writes its pid, and `slow.started` once it
// handles that request.
const phttpSlowServer = `import http.server, os, time
open("server.pid", "w").write(str(os.getpid()))
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/slow":
            open("slow.started", "w").close()
            time.sleep(60)
        body = b"hi"
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass
http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

// TestParityHTTPInterruptChild is `app record` for the test below, run in a process of its own
// (this test binary again): it does nothing unless that test starts it.
func TestParityHTTPInterruptChild(t *testing.T) {
	repo := os.Getenv("PHTTP_INTERRUPT_REPO")
	if repo == "" {
		t.Skip("run by TestParityAnInterruptedRecordLeavesNoServerListening")
	}
	port, _ := strconv.Atoi(os.Getenv("PHTTP_INTERRUPT_PORT"))
	yes := true
	app.Record(app.RecordOptions{Repo: repo, Run: []string{"sh", "wrapper.sh"}, HTTP: &yes, Port: &port, Inputs: filepath.Join(repo, "inputs.jsonl")})
}

// A terminal sends Ctrl-C to its foreground process group. A server runs in a group of its own,
// so an interrupted `app record` must stop it itself, or it is left listening.
func TestParityAnInterruptedRecordLeavesNoServerListening(t *testing.T) {
	need(t, "python3", "sh", "ps")
	repo := oneOff(t, map[string]string{
		"server.py":    phttpSlowServer,
		"inputs.jsonl": `{"name":"slow","path":"/slow"}` + "\n",
	})
	marker := "interrupted-record-" + strconv.Itoa(os.Getpid())
	os.WriteFile(filepath.Join(repo, "wrapper.sh"), []byte("python3 server.py "+marker+"\necho done\n"), 0o644)
	port := phttpPort(t)
	cli := exec.Command(os.Args[0], "-test.run=^TestParityHTTPInterruptChild$", "-test.count=1")
	cli.Env = append(os.Environ(), "PHTTP_INTERRUPT_REPO="+repo, "PHTTP_INTERRUPT_PORT="+strconv.Itoa(port))
	// As a shell runs a foreground job: a process group of its own.
	cli.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cli.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cli.Wait(); close(exited) }()
	// Everything is stopped before the test ends, whatever it saw.
	defer func() {
		syscall.Kill(-cli.Process.Pid, syscall.SIGKILL)
		<-exited
		if data, err := os.ReadFile(filepath.Join(repo, "server.pid")); err == nil {
			pid := strings.TrimSpace(string(data))
			if out, _ := exec.Command("ps", "-o", "args=", "-p", pid).Output(); strings.Contains(string(out), marker) {
				exec.Command("kill", "-9", pid).Run()
			}
		}
	}()
	wait := func(limit time.Duration, done func() bool) bool {
		for deadline := time.Now().Add(limit); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if done() {
				return true
			}
		}
		return done()
	}
	if !wait(60*time.Second, func() bool { return phttpListening(port) }) {
		t.Fatalf("the server never listened on port %d", port)
	}
	// Interrupt while the request is handled, not only once the port is open.
	if !wait(60*time.Second, func() bool { return phttpExists(filepath.Join(repo, "slow.started")) }) {
		t.Fatal("the server never started handling /slow")
	}
	// Ctrl-C: SIGINT to the whole foreground group.
	syscall.Kill(-cli.Process.Pid, syscall.SIGINT)
	if !wait(20*time.Second, func() bool {
		select {
		case <-exited:
			return true
		default:
			return false
		}
	}) {
		t.Fatal("app record did not stop on SIGINT")
	}
	// The server is single-threaded and busy with /slow: once its backlog fills, a connection
	// no longer succeeds while it still runs, so the process is asked about, not the port.
	data, _ := os.ReadFile(filepath.Join(repo, "server.pid"))
	pid := strings.TrimSpace(string(data))
	if pid == "" {
		t.Fatal("the server wrote no pid")
	}
	if !wait(10*time.Second, func() bool { return !alive(t, pid) }) {
		t.Errorf("the server (pid %s) still runs after app record was interrupted", pid)
	}
}
