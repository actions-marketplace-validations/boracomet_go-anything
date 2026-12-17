package apphttp_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
)

// rust-anything's tests/app_stale.rs, the server side: recording again removes the HTTP cases
// the last recording wrote and this one did not, and keeps those it never wrote.

const staleServer = `import http.server, os
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        body = ("at " + self.path).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *args):
        pass
http.server.HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

func withInputs(repo string, run ...string) app.RecordOptions {
	o := options(repo, run...)
	o.Inputs = filepath.Join(repo, "in.jsonl")
	return o
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	return names
}

func TestAnHTTPCaseDroppedFromTheInputsIsRemovedOnRerecord(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"server.py": staleServer,
		"in.jsonl":  "{\"name\":\"one\",\"path\":\"/one\"}\n{\"name\":\"two\",\"path\":\"/two\"}\n",
	})
	if first := record(t, withInputs(repo, "python3", "server.py")); first.Cases != 2 {
		t.Fatalf("%+v", first)
	}
	os.WriteFile(filepath.Join(repo, "in.jsonl"), []byte("{\"name\":\"one\",\"path\":\"/one\"}\n"), 0o644)
	second := record(t, withInputs(repo, "python3", "server.py"))
	if !slices.Equal(second.Stale, []string{"two"}) {
		t.Fatalf("%+v", second)
	}
	for _, f := range entries(t, filepath.Join(app.Dir(repo), "http")) {
		if strings.HasPrefix(f, "two.") {
			t.Errorf("two's file %s is left", f)
		}
	}
	if again := replay(t, repo, ""); again.Passed != 1 || again.Total != 1 {
		t.Errorf("%+v", again.Failures)
	}
}

func TestNamesACLIRecordingWroteAreNotRemovedFromHTTPCases(t *testing.T) {
	need(t, "python3")
	// An HTTP case `two`, recorded elsewhere, to put in by hand.
	other := oneOff(t, map[string]string{"server.py": staleServer, "in.jsonl": "{\"name\":\"two\",\"path\":\"/two\"}\n"})
	record(t, withInputs(other, "python3", "server.py"))
	theirs := filepath.Join(app.Dir(other), "http")

	repo := oneOff(t, map[string]string{
		"cli.py":    "import sys\nprint(sys.argv[1:])\n",
		"server.py": staleServer,
		"in.jsonl":  "{\"name\":\"one\",\"args\":[\"a\"]}\n{\"name\":\"two\",\"args\":[\"b\"]}\n",
	})
	cli := app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "in.jsonl")}
	record(t, cli)
	httpDir := filepath.Join(app.Dir(repo), "http")
	os.MkdirAll(httpDir, 0o755)
	for _, file := range []string{"two.toml", "two.body"} {
		data, err := os.ReadFile(filepath.Join(theirs, file))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(httpDir, file), data, 0o644)
	}

	os.WriteFile(filepath.Join(repo, "in.jsonl"), []byte("{\"name\":\"one\",\"path\":\"/one\"}\n"), 0o644)
	second := record(t, withInputs(repo, "python3", "server.py"))
	if len(second.Stale) > 0 || !slices.Equal(second.Kept, []string{"two"}) {
		t.Fatalf("%+v", second)
	}
	if !slices.Contains(entries(t, httpDir), "two.toml") {
		t.Error("two.toml was removed")
	}
	if again := replay(t, repo, ""); again.Passed != 2 || again.Total != 2 {
		t.Errorf("%+v", again.Failures)
	}
}

// Upstream #1848: a case file the recording wrote and someone deleted fails the replay.
func TestARecordedHTTPCaseWhoseFilesAreGoneIsNotACaseThatPassed(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"server.py": staleServer,
		"in.jsonl":  "{\"name\":\"one\",\"path\":\"/one\"}\n{\"name\":\"two\",\"path\":\"/two\"}\n",
	})
	record(t, withInputs(repo, "python3", "server.py"))
	if whole := replay(t, repo, ""); whole.Passed != 2 || whole.Total != 2 {
		t.Fatalf("%+v", whole)
	}
	dir := filepath.Join(app.Dir(repo), "http")
	for _, f := range []string{"one.body", "two.toml"} {
		if err := os.Remove(filepath.Join(dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	got := replay(t, repo, "")
	if got.Passed != 0 || got.Total != 2 || len(got.Failures) != 2 {
		t.Fatalf("%+v", got)
	}
	for i, file := range []string{"http/one.body", "http/two.toml"} {
		p := got.Failures[i].Problems
		if len(p) != 1 || p[0].Field != "recording" || !strings.Contains(p[0].Detail, file) {
			t.Errorf("%s: %+v", file, p)
		}
	}
}
