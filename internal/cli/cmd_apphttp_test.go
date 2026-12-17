package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppCaptureCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()
	upstream := strings.TrimPrefix(srv.URL, "http://")
	outDir := filepath.Join(t.TempDir(), "cap")

	root := NewRoot()
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs([]string{"app", "capture", "--upstream", upstream, "--out", outDir, "--requests", "1", "--json"})

	errCh := make(chan error, 1)
	go func() {
		errCh <- root.Execute()
	}()

	var listenAddr string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, after, ok := strings.Cut(stderr.String(), "Capturing on http://"); ok {
			line, _, _ := strings.Cut(after, "\n")
			if line != "" {
				listenAddr = strings.TrimSpace(line)
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if listenAddr == "" {
		t.Fatalf("capture did not report listen address; stderr=%q", stderr.String())
	}

	resp, err := http.Get("http://" + listenAddr + "/ping")
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(resp.Body)
	resp.Body.Close()

	if err := <-errCh; err != nil {
		t.Fatalf("app capture failed: %v", err)
	}
	var got struct {
		Requests       int    `json:"requests"`
		Responses      int    `json:"responses"`
		Saved          int    `json:"saved"`
		Skipped        int    `json:"skipped"`
		UpstreamErrors int    `json:"upstream_errors"`
		Trace          string `json:"trace"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("invalid json %q: %v", stdout.String(), err)
	}
	if got.Requests != 1 || got.Responses != 1 || got.Saved != 0 || got.Skipped != 0 || got.UpstreamErrors != 0 {
		t.Fatalf("unexpected json outcome: %+v", got)
	}
}

func TestAppInspectCLI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("pong"))
	}))
	defer srv.Close()
	upstream := strings.TrimPrefix(srv.URL, "http://")
	outDir := filepath.Join(t.TempDir(), "cap-inspect")

	root := NewRoot()
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs([]string{"app", "capture", "--upstream", upstream, "--out", outDir, "--requests", "1", "--save-cases", "--json"})
	errCh := make(chan error, 1)
	go func() { errCh <- root.Execute() }()

	var listenAddr string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, after, ok := strings.Cut(stderr.String(), "Capturing on http://"); ok {
			line, _, _ := strings.Cut(after, "\n")
			if line != "" {
				listenAddr = strings.TrimSpace(line)
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if listenAddr == "" {
		t.Fatalf("no listen addr; stderr=%q", stderr.String())
	}
	resp, err := http.Get("http://" + listenAddr + "/health")
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(resp.Body)
	resp.Body.Close()
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}

	// Inspect metadata via CLI.
	root2 := NewRoot()
	var out2 bytes.Buffer
	root2.SetOut(&out2)
	root2.SetArgs([]string{"app", "inspect", outDir, "--method", "GET", "--status", "200", "--json"})
	if err := root2.Execute(); err != nil {
		t.Fatalf("app inspect failed: %v", err)
	}
	var report struct {
		Total    int `json:"total"`
		Selected int `json:"selected"`
		Payload  any `json:"payload"`
	}
	if err := json.Unmarshal(out2.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.Total != 1 || report.Selected != 1 || report.Payload != nil {
		t.Fatalf("unexpected inspect report: %+v", report)
	}

	// Inspect with --show-case.
	root3 := NewRoot()
	var out3 bytes.Buffer
	root3.SetOut(&out3)
	root3.SetArgs([]string{"app", "inspect", outDir, "--show-case", "1", "--json"})
	if err := root3.Execute(); err != nil {
		t.Fatalf("app inspect --show-case failed: %v", err)
	}
	if !strings.Contains(out3.String(), `"response_body": "pong"`) {
		t.Fatalf("expected saved response body in payload, got %s", out3.String())
	}
}

func TestAppShadowReplayCLI(t *testing.T) {
	dir := t.TempDir()
	tracePath := filepath.Join(dir, "traces.jsonl")
	line := `{"input":"hi","events":[{"call":"svc","request":"hi","reply":"ok"}],"output":"ok"}` + "\n"
	if err := os.WriteFile(tracePath, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(dir, "adapter.sh")
	script := "#!/bin/sh\nread -r _\nprintf '%s\\n' '{\"call\":\"svc\",\"request\":\"hi\"}'\nread -r _\nprintf '%s\\n' '{\"output\":\"ok\"}'\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	root := NewRoot()
	var stdout bytes.Buffer
	root.SetOut(&stdout)
	root.SetArgs([]string{"app", "shadow-replay", "--inputs", tracePath, "--expected", "1", "--externally-isolated", "--build", "/bin/sh " + scriptPath, "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("app shadow-replay failed: %v", err)
	}
	var report struct {
		Cases       int   `json:"cases"`
		Matched     int   `json:"matched"`
		RepliesSent int   `json:"replies_sent"`
		Failures    []any `json:"failures"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid json %q: %v", stdout.String(), err)
	}
	if report.Cases != 1 || report.Matched != 1 || report.RepliesSent != 1 || len(report.Failures) != 0 {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestAppClientCheckCLI(t *testing.T) {
	// Plan mode.
	root := NewRoot()
	var stdout bytes.Buffer
	root.SetOut(&stdout)
	root.SetArgs([]string{"app", "client-check", "retry"})
	if err := root.Execute(); err != nil {
		t.Fatalf("client-check retry plan failed: %v", err)
	}
	var plan []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &plan); err != nil {
		t.Fatalf("invalid plan json %q: %v", stdout.String(), err)
	}
	if len(plan) != 4 {
		t.Fatalf("expected 4 retry plan cases, got %d", len(plan))
	}

	// --local transport probe.
	root2 := NewRoot()
	var out2 bytes.Buffer
	root2.SetOut(&out2)
	root2.SetArgs([]string{"app", "client-check", "transport", "--local"})
	if err := root2.Execute(); err != nil {
		t.Fatalf("client-check transport --local failed: %v", err)
	}
	var localRows []map[string]any
	if err := json.Unmarshal(out2.Bytes(), &localRows); err != nil {
		t.Fatalf("invalid local json %q: %v", out2.String(), err)
	}
	if len(localRows) != 3 {
		t.Fatalf("expected 3 local transport rows, got %d", len(localRows))
	}

	// --local with non-transport suite fails.
	root3 := NewRoot()
	root3.SetArgs([]string{"app", "client-check", "retry", "--local"})
	if err := root3.Execute(); err == nil {
		t.Fatal("expected --local with retry to fail")
	}
}
