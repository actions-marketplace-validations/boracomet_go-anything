package appshadow

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/apphttp"
)

func TestHelperShadowBuild(t *testing.T) {
	if os.Getenv("GO_ANYTHING_TEST_SHADOW_BUILD") != "1" {
		return
	}
	port := os.Getenv("PORT")
	logFile := os.Getenv("GO_ANYTHING_TEST_SHADOW_LOG")
	failBuild := os.Getenv("GO_ANYTHING_TEST_SHADOW_FAIL") == "1"
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if logFile != "" {
			f, err := os.OpenFile(logFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			if err == nil {
				_, _ = f.WriteString(r.Method + " " + r.URL.RequestURI() + "\n")
				f.Close()
			}
		}
		if failBuild {
			// Close connection without answering to trigger build_errors.
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					conn.Close()
					return
				}
			}
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok:" + r.URL.Path))
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, mux)
}

func TestShadowEligibleScope(t *testing.T) {
	req := func(method, path string) *apphttp.Req { return &apphttp.Req{Method: method, Path: path} }

	// Without sampling, writes are eligible.
	if !eligible(req("POST", "/v1/items"), "", false) {
		t.Fatal("POST should be eligible when sampling is disabled")
	}
	// With sampling, writes are never eligible.
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		if eligible(req(m, "/v1/items"), "/v1", true) {
			t.Fatalf("%s must not be eligible when sampling", m)
		}
	}
	// Read methods match whole path segments only.
	for _, m := range []string{"GET", "HEAD", "OPTIONS"} {
		if !eligible(req(m, "/v1"), "/v1", true) {
			t.Fatalf("%s /v1 should match /v1", m)
		}
		if !eligible(req(m, "/v1/items?x=1"), "/v1", true) {
			t.Fatalf("%s /v1/items?x=1 should match /v1", m)
		}
		if !eligible(req(m, "/v1/items"), "/v1/", true) {
			t.Fatalf("%s /v1/items should match /v1/", m)
		}
	}
	if eligible(req("GET", "/v10"), "/v1", true) {
		t.Fatal("/v10 must not match /v1")
	}
	if eligible(req("GET", "/other?next=/v1"), "/v1", true) {
		t.Fatal("query string must not match /v1 prefix")
	}
	if !eligible(req("GET", "/anything"), "/", true) {
		t.Fatal("root / prefix should match any GET path")
	}
}

func TestShadowSliceValidation(t *testing.T) {
	zero := 0
	if _, err := Shadow(Options{Repo: t.TempDir(), Build: "true", SampleEvery: &zero}); err == nil || !strings.Contains(err.Error(), "--sample-every") {
		t.Fatalf("expected --sample-every validation error, got %v", err)
	}
	for _, bad := range []string{"v1", "/v1?a=1", "/v1#frag", "/v1 /x"} {
		if _, err := Shadow(Options{Repo: t.TempDir(), Build: "true", PathPrefix: bad}); err == nil || !strings.Contains(err.Error(), "--path-prefix") {
			t.Fatalf("expected --path-prefix validation error for %q, got %v", bad, err)
		}
	}
}

func makeMinimalShadowRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	casesDir := app.Dir(repo)
	if err := os.MkdirAll(casesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := app.NewConfig("server")
	cfg.Run = []string{"true"}
	cfg.HTTP = json.RawMessage("{}")
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(casesDir, app.ConfigFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestShadowSliceCountersAndSamplingIsolation(t *testing.T) {
	repo := makeMinimalShadowRepo(t)
	orig := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok:" + r.URL.Path))
	}))
	defer orig.Close()
	upstream := strings.TrimPrefix(orig.URL, "http://")

	buildLog := filepath.Join(t.TempDir(), "build.log")
	t.Setenv("GO_ANYTHING_TEST_SHADOW_BUILD", "1")
	t.Setenv("GO_ANYTHING_TEST_SHADOW_LOG", buildLog)
	t.Setenv("GO_ANYTHING_TEST_SHADOW_FAIL", "")

	ready := make(chan string, 1)
	done := make(chan *Outcome, 1)
	errCh := make(chan error, 1)
	five := 5
	every2 := 2
	go func() {
		out, err := Shadow(Options{
			Repo:        repo,
			Build:       app.ShellQuote(os.Args[0]) + " -test.run=^TestHelperShadowBuild$",
			Upstream:    upstream,
			PathPrefix:  "/v1",
			SampleEvery: &every2,
			Requests:    &five,
			Progress: func(e Event) {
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

	// 5 requests:
	// 1. POST /v1/write -> not eligible (write)
	// 2. GET /v10/other -> not eligible (/v10 != /v1)
	// 3. GET /v1/one -> eligible #1 (not selected; every=2)
	// 4. GET /v1/two -> eligible #2 (SELECTED!)
	// 5. GET /v1/three -> eligible #3 (not selected)
	send := func(method, path string) {
		req, _ := http.NewRequest(method, "http://"+addr+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	send("POST", "/v1/write")
	send("GET", "/v10/other")
	send("GET", "/v1/one")
	send("GET", "/v1/two")
	send("GET", "/v1/three")

	var out *Outcome
	select {
	case err := <-errCh:
		t.Fatal(err)
	case out = <-done:
	}

	if out.Requests != 5 || out.Eligible != 3 || out.Selected != 1 || out.Compared != 1 || out.Matched != 1 || out.OriginalErrors != 0 || out.BuildErrors != 0 || len(out.Mismatches) != 0 {
		t.Fatalf("unexpected counters: %+v", out)
	}
	seen, err := os.ReadFile(buildLog)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(seen)) != "GET /v1/two" {
		t.Fatalf("build saw unexpected requests:\n%s", seen)
	}
}

func TestShadowSeparateErrorCounters(t *testing.T) {
	repo := makeMinimalShadowRepo(t)
	orig := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	}))
	defer orig.Close()
	upstream := strings.TrimPrefix(orig.URL, "http://")

	t.Setenv("GO_ANYTHING_TEST_SHADOW_BUILD", "1")
	t.Setenv("GO_ANYTHING_TEST_SHADOW_LOG", "")
	t.Setenv("GO_ANYTHING_TEST_SHADOW_FAIL", "1")

	ready := make(chan string, 1)
	done := make(chan *Outcome, 1)
	errCh := make(chan error, 1)
	one := 1
	t5 := uint64(5)
	go func() {
		out, err := Shadow(Options{
			Repo:        repo,
			Build:       app.ShellQuote(os.Args[0]) + " -test.run=^TestHelperShadowBuild$",
			Upstream:    upstream,
			Requests:    &one,
			TimeoutSecs: &t5,
			Progress: func(e Event) {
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
	resp, err := http.Get("http://" + addr + "/v1/check")
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(resp.Body)
	resp.Body.Close()

	select {
	case err := <-errCh:
		t.Fatal(err)
	case out := <-done:
		if out.Requests != 1 || out.Eligible != 1 || out.Selected != 1 || out.Compared != 0 || out.Matched != 0 || out.OriginalErrors != 0 || out.BuildErrors != 1 || len(out.Mismatches) != 1 {
			t.Fatalf("unexpected build error counters: %+v", out)
		}
	}
}
