package apphttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/app"
)

type rwBuf struct {
	r *bytes.Reader
	w bytes.Buffer
}

func (b *rwBuf) Read(p []byte) (int, error)  { return b.r.Read(p) }
func (b *rwBuf) Write(p []byte) (int, error) { return b.w.Write(p) }

func TestLimitedStreamLimitIsNeverCleanEOF(t *testing.T) {
	src := &rwBuf{r: bytes.NewReader([]byte("abc"))}
	ls := NewLimitedStream(src, time.Now().Add(time.Second))
	ls.remaining = 2
	got, err := io.ReadAll(ls)
	if !errors.Is(err, ErrCaptureLimitExceeded) {
		t.Fatalf("expected ErrCaptureLimitExceeded, got err=%v data=%q", err, got)
	}
	if string(got) != "ab" {
		t.Fatalf("expected prefix \"ab\", got %q", got)
	}
	late := NewLimitedStream(&rwBuf{r: bytes.NewReader([]byte("abc"))}, time.Now().Add(-time.Millisecond))
	var one [1]byte
	if _, err := late.Read(one[:]); !errors.Is(err, ErrCaptureTimeout) {
		t.Fatalf("expected ErrCaptureTimeout, got %v", err)
	}
}

func TestCaptureMethodNameAndSensitive(t *testing.T) {
	if got := captureMethodName("UNTRUSTED"); got != "OTHER" {
		t.Fatalf("method_name(UNTRUSTED) = %q, want OTHER", got)
	}
	for _, s := range []string{"/?API%5fKey=abc", "ProXY-Authorization", `{"password":"x"}`} {
		if !captureSensitive(s) {
			t.Fatalf("expected sensitive(%q) = true", s)
		}
	}
	if captureSensitive("/items?page=1") {
		t.Fatal("expected sensitive(/items?page=1) = false")
	}
}

func TestCaptureAtomicCaseSave(t *testing.T) {
	out := t.TempDir()
	cases, err := newCaptureCases(out, 30)
	if err != nil {
		t.Fatal(err)
	}
	// Block the second rename (.toml) after .body has moved.
	blocked := filepath.Join(cases.dir, Dir, "capture-0000000001.toml")
	if err := os.Mkdir(blocked, 0o755); err != nil {
		t.Fatal(err)
	}
	req := &Req{Method: "GET", Path: "/"}
	resp := &Resp{Status: 200, Headers: map[string]string{}, Body: []byte("ok")}
	if _, err := cases.save(1, req, resp); err == nil {
		t.Fatal("expected save to fail when target .toml is a directory")
	}
	cfgBytes, err := os.ReadFile(filepath.Join(cases.dir, app.ConfigFile))
	if err == nil && strings.Contains(string(cfgBytes), "capture-0000000001") {
		t.Fatal("a failed save must not list the case in go-anything.json")
	}
}

func TestReadRequestHardening(t *testing.T) {
	t.Run("multiple host headers rejected", func(t *testing.T) {
		rw := &rwBuf{r: bytes.NewReader([]byte("GET / HTTP/1.1\r\nHost: a\r\nhost: b\r\n\r\n"))}
		if _, err := ReadRequest(rw); err == nil {
			t.Fatal("expected error for multiple Host headers")
		}
	})
	t.Run("conflicting content-length rejected", func(t *testing.T) {
		rw := &rwBuf{r: bytes.NewReader([]byte("POST / HTTP/1.1\r\nContent-Length: 1\r\nContent-Length: 2\r\n\r\nab"))}
		if _, err := ReadRequest(rw); err == nil {
			t.Fatal("expected error for conflicting Content-Length headers")
		}
	})
	t.Run("connection nominated header tracked in RemovedHeaders", func(t *testing.T) {
		rw := &rwBuf{r: bytes.NewReader([]byte("GET / HTTP/1.1\r\nX-Auth: secret\r\nConnection: X-Auth\r\n\r\n"))}
		inc, err := ReadRequest(rw)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := inc.Req.Headers["X-Auth"]; ok {
			t.Fatal("Connection-nominated header must be stripped from Req.Headers")
		}
		if inc.RemovedHeaders["x-auth"] != "secret" {
			t.Fatalf("expected removed header x-auth=secret, got %v", inc.RemovedHeaders)
		}
	})
	t.Run("cookie joined with semicolon and options star allowed", func(t *testing.T) {
		rw := &rwBuf{r: bytes.NewReader([]byte("OPTIONS * HTTP/1.1\r\nCookie: a=1\r\ncookie: b=2\r\n\r\n"))}
		inc, err := ReadRequest(rw)
		if err != nil {
			t.Fatal(err)
		}
		if inc.Req.Path != "*" {
			t.Fatalf("path = %q, want *", inc.Req.Path)
		}
		if inc.Req.Headers["Cookie"] != "a=1; b=2" {
			t.Fatalf("Cookie = %q, want 'a=1; b=2'", inc.Req.Headers["Cookie"])
		}
	})
}

func TestCaptureMetadataOnlyAndSaveCases(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/secret-path":
			w.Header().Set("X-Token", "top-secret-value")
			w.WriteHeader(200)
			_, _ = w.Write([]byte("private-body-content"))
		case "/ok":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/wild":
			w.Header().Set("X-Note", "has [..] wildcard")
			w.WriteHeader(200)
			_, _ = w.Write([]byte("ok"))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte("nope"))
		}
	}))
	defer srv.Close()
	upstream := strings.TrimPrefix(srv.URL, "http://")

	// Reject non-loopback upstream and existing out dir.
	existing := t.TempDir()
	if _, err := Capture(CaptureOptions{Out: filepath.Join(existing, "x"), Upstream: "8.8.8.8:80"}); err == nil {
		t.Fatal("expected non-loopback upstream to fail")
	}
	if _, err := Capture(CaptureOptions{Out: existing, Upstream: upstream}); err == nil {
		t.Fatal("expected existing --out dir to fail")
	}

	// Default mode: metadata only — no URLs, headers, or bodies in trace.jsonl.
	metaOut := filepath.Join(t.TempDir(), "cap-meta")
	ready := make(chan string, 1)
	done := make(chan *CaptureOutcome, 1)
	errCh := make(chan error, 1)
	n1 := 1
	go func() {
		out, err := Capture(CaptureOptions{
			Out:      metaOut,
			Upstream: upstream,
			Requests: &n1,
			Progress: func(e CaptureEvent) {
				if e.Listening != "" {
					ready <- e.Listening
				}
			},
		})
		if err != nil {
			errCh <- err
			return
		}
		done <- out
	}()
	addr := <-ready
	req, _ := http.NewRequest("GET", "http://"+addr+"/secret-path?foo=bar", nil)
	req.Header.Set("Authorization", "Bearer supersecret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "private-body-content" {
		t.Fatalf("unexpected proxied body: %q", body)
	}
	select {
	case err := <-errCh:
		t.Fatal(err)
	case out := <-done:
		if out.Requests != 1 || out.Responses != 1 || out.Saved != 0 || out.Skipped != 0 || out.UpstreamErrors != 0 {
			t.Fatalf("unexpected outcome: %+v", out)
		}
	}
	traceBytes, err := os.ReadFile(filepath.Join(metaOut, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	traceStr := string(traceBytes)
	for _, leak := range []string{"secret-path", "foo=bar", "supersecret", "top-secret-value", "private-body-content"} {
		if strings.Contains(traceStr, leak) {
			t.Fatalf("default trace leaked %q:\n%s", leak, traceStr)
		}
	}
	if _, err := os.Stat(filepath.Join(metaOut, "go", "app-cases")); !os.IsNotExist(err) {
		t.Fatal("default capture must not create app-cases")
	}

	// --save-cases mode: saves clean request, skips sensitive & ambiguous header.
	casesOut := filepath.Join(t.TempDir(), "cap-cases")
	ready2 := make(chan string, 1)
	done2 := make(chan *CaptureOutcome, 1)
	errCh2 := make(chan error, 1)
	n3 := 3
	go func() {
		out, err := Capture(CaptureOptions{
			Out:       casesOut,
			Upstream:  upstream,
			Requests:  &n3,
			SaveCases: true,
			Progress: func(e CaptureEvent) {
				if e.Listening != "" {
					ready2 <- e.Listening
				}
			},
		})
		if err != nil {
			errCh2 <- err
			return
		}
		done2 <- out
	}()
	addr2 := <-ready2
	for _, u := range []string{"/ok", "/secret-path", "/wild"} {
		r, err := http.Get("http://" + addr2 + u)
		if err != nil {
			t.Fatal(err)
		}
		io.ReadAll(r.Body)
		r.Body.Close()
	}
	var out2 *CaptureOutcome
	select {
	case err := <-errCh2:
		t.Fatal(err)
	case out2 = <-done2:
	}
	if out2.Requests != 3 || out2.Responses != 3 || out2.Saved != 1 || out2.Skipped != 2 {
		t.Fatalf("unexpected save-cases outcome: %+v", out2)
	}
	// Verify trace lines record saved / sensitive / ambiguous_header.
	rawTrace, err := os.ReadFile(out2.Trace)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawTrace)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 trace lines, got %d", len(lines))
	}
	wantResults := []string{"saved", "sensitive", "ambiguous_header"}
	for i, l := range lines {
		var row CaptureExchange
		if err := json.Unmarshal([]byte(l), &row); err != nil {
			t.Fatal(err)
		}
		if row.Result != wantResults[i] {
			t.Fatalf("row %d result = %q, want %q", i+1, row.Result, wantResults[i])
		}
	}
	// Verify saved case is readable by loadSpecs (what `app replay` uses).
	specs, err := loadSpecs(filepath.Join(app.Dir(casesOut), Dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 1 || specs[0].name != "capture-0000000001" || specs[0].req.Path != "/ok" || specs[0].status != 200 || string(specs[0].body) != `{"ok":true}` {
		t.Fatalf("unexpected saved spec: %+v", specs)
	}
}

func TestHelperCaptureServer(t *testing.T) {
	if os.Getenv("GO_ANYTHING_TEST_CAPTURE_SERVER") != "1" {
		return
	}
	port := os.Getenv("PORT")
	if port == "" {
		t.Fatal("missing PORT")
	}
	failMode := os.Getenv("GO_ANYTHING_TEST_CAPTURE_FAIL") == "1"
	mux := http.NewServeMux()
	mux.HandleFunc("/items", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if failMode {
			w.WriteHeader(200)
			_, _ = w.Write([]byte(`{"count":999}`))
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"count":2}`))
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, mux)
}

func TestCaptureSaveCasesReplaysEndToEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"count":2}`))
	}))
	defer srv.Close()
	upstream := strings.TrimPrefix(srv.URL, "http://")

	outDir := filepath.Join(t.TempDir(), "captured")
	ready := make(chan string, 1)
	done := make(chan error, 1)
	n1 := 1
	go func() {
		_, err := Capture(CaptureOptions{
			Out:       outDir,
			Upstream:  upstream,
			Requests:  &n1,
			SaveCases: true,
			Progress: func(e CaptureEvent) {
				if e.Listening != "" {
					ready <- e.Listening
				}
			},
		})
		done <- err
	}()
	addr := <-ready
	resp, err := http.Get("http://" + addr + "/items")
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(resp.Body)
	resp.Body.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	// Replay captured cases against matching server -> passes.
	t.Setenv("GO_ANYTHING_TEST_CAPTURE_SERVER", "1")
	t.Setenv("GO_ANYTHING_TEST_CAPTURE_FAIL", "")
	replayOut, err := app.Replay(app.ReplayOptions{
		Repo:    outDir,
		Command: []string{os.Args[0], "-test.run=^TestHelperCaptureServer$"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if replayOut.Passed != 1 || replayOut.Total != 1 || len(replayOut.Failures) != 0 {
		t.Fatalf("expected 1/1 passed, got %+v", replayOut)
	}

	// Replay against changed server -> catches the regression.
	t.Setenv("GO_ANYTHING_TEST_CAPTURE_FAIL", "1")
	replayFail, err := app.Replay(app.ReplayOptions{
		Repo:    outDir,
		Command: []string{os.Args[0], "-test.run=^TestHelperCaptureServer$"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if replayFail.Passed != 0 || len(replayFail.Failures) != 1 {
		t.Fatalf("expected 1 failure on changed server, got %+v", replayFail)
	}
}

func TestCaptureUpstreamErrorRecordedWithoutLeaking(t *testing.T) {
	// Start and immediately close a listener to get an unused loopback port.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadUpstream := strings.TrimPrefix(srv.URL, "http://")
	srv.Close()

	outDir := filepath.Join(t.TempDir(), "cap-err")
	ready := make(chan string, 1)
	done := make(chan *CaptureOutcome, 1)
	errCh := make(chan error, 1)
	n1 := 1
	t5 := uint64(5)
	go func() {
		out, err := Capture(CaptureOptions{
			Out:         outDir,
			Upstream:    deadUpstream,
			Requests:    &n1,
			TimeoutSecs: &t5,
			Progress: func(e CaptureEvent) {
				if e.Listening != "" {
					ready <- e.Listening
				}
			},
		})
		if err != nil {
			errCh <- err
			return
		}
		done <- out
	}()
	addr := <-ready
	resp, err := http.Get("http://" + addr + "/private-route")
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 502 {
		t.Fatalf("status = %d, want 502", resp.StatusCode)
	}
	select {
	case err := <-errCh:
		t.Fatal(err)
	case out := <-done:
		if out.Requests != 1 || out.Responses != 0 || out.UpstreamErrors != 1 {
			t.Fatalf("unexpected outcome: %+v", out)
		}
	}
	traceData, err := os.ReadFile(filepath.Join(outDir, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(traceData), "private-route") {
		t.Fatalf("trace leaked path on error: %s", traceData)
	}
	var row CaptureExchange
	if err := json.Unmarshal(bytes.TrimSpace(traceData), &row); err != nil {
		t.Fatal(err)
	}
	if row.Status != nil || row.ResponseBytes != nil || row.Result != "upstream_error" {
		t.Fatalf("unexpected error row: %+v", row)
	}
}
