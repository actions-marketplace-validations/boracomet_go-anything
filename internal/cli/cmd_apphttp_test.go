package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
