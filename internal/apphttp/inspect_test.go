package apphttp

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
)

func TestInspectFiltersAndShowCase(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a":
			w.WriteHeader(200)
			_, _ = w.Write([]byte("alpha"))
		case "/b":
			w.WriteHeader(201)
			_, _ = w.Write([]byte("beta"))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte("missing"))
		}
	}))
	defer srv.Close()
	upstream := strings.TrimPrefix(srv.URL, "http://")

	outDir := filepath.Join(t.TempDir(), "cap")
	ready := make(chan string, 1)
	done := make(chan error, 1)
	n3 := 3
	go func() {
		_, err := Capture(CaptureOptions{
			Out:       outDir,
			Upstream:  upstream,
			Requests:  &n3,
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
	r1, _ := http.Get("http://" + addr + "/a")
	io.ReadAll(r1.Body)
	r1.Body.Close()
	r2, _ := http.Post("http://"+addr+"/b", "text/plain", strings.NewReader("hi"))
	io.ReadAll(r2.Body)
	r2.Body.Close()
	r3, _ := http.Get("http://" + addr + "/c")
	io.ReadAll(r3.Body)
	r3.Body.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	// Unfiltered metadata inspection never loads payload.
	rep, err := Inspect(outDir, InspectFilter{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 3 || rep.Selected != 3 || len(rep.Rows) != 3 || rep.Payload != nil {
		t.Fatalf("unexpected report: %+v", rep)
	}
	if rep.Statuses[200] != 1 || rep.Statuses[201] != 1 || rep.Statuses[404] != 1 {
		t.Fatalf("unexpected statuses: %+v", rep.Statuses)
	}

	// Filter by method (case-insensitive) and status.
	s201 := 201
	repPost, err := Inspect(outDir, InspectFilter{Method: "post", Status: &s201, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if repPost.Total != 3 || repPost.Selected != 1 || len(repPost.Rows) != 1 || repPost.Rows[0].Index != 2 {
		t.Fatalf("unexpected filtered report: %+v", repPost)
	}

	// Limit 0 returns counts without rows.
	repZero, err := Inspect(outDir, InspectFilter{Limit: 0})
	if err != nil {
		t.Fatal(err)
	}
	if repZero.Selected != 3 || len(repZero.Rows) != 0 {
		t.Fatalf("limit=0 report: %+v", repZero)
	}

	// Explicit --show-case loads fixture TOML + response body.
	idx2 := 2
	repCase, err := Inspect(outDir, InspectFilter{ShowCase: &idx2, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if repCase.Payload == nil || repCase.Payload.ResponseBody != "beta" || !strings.Contains(repCase.Payload.FixtureTOML, `path = "/b"`) {
		t.Fatalf("unexpected payload: %+v", repCase.Payload)
	}

	// Tampered saved case body length fails verification against trace.
	bodyPath := filepath.Join(outDir, app.CasesDir, Dir, "capture-0000000002.body")
	if err := os.WriteFile(bodyPath, []byte("tampered-longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(outDir, InspectFilter{ShowCase: &idx2, Limit: 20}); err == nil || !strings.Contains(err.Error(), "disagrees with the trace") {
		t.Fatalf("expected trace disagreement error, got %v", err)
	}
}

func TestInspectSecurityGuards(t *testing.T) {
	t.Run("unknown fields and forged case name rejected", func(t *testing.T) {
		dir := t.TempDir()
		line := `{"index":1,"method":"GET","status":200,"elapsed_ms":1,"request_bytes":0,"response_bytes":2,"result":"metadata","extra":"leak"}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(dir, InspectFilter{Limit: 20}); err == nil {
			t.Fatal("expected unknown field in trace to fail")
		}
		// Forged case path pointing outside capture dir.
		forged := `{"index":1,"method":"GET","status":200,"elapsed_ms":1,"request_bytes":0,"response_bytes":2,"result":"saved","case":"../../../etc/passwd"}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(forged), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(dir, InspectFilter{Limit: 20}); err == nil {
			t.Fatal("expected forged case name to fail")
		}
	})

	t.Run("symlink trace rejected", func(t *testing.T) {
		dir := t.TempDir()
		realFile := filepath.Join(dir, "real.jsonl")
		if err := os.WriteFile(realFile, []byte(""), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realFile, filepath.Join(dir, "trace.jsonl")); err != nil {
			t.Skip("symlinks unavailable")
		}
		if _, err := Inspect(dir, InspectFilter{Limit: 20}); err == nil || !strings.Contains(err.Error(), "unexpected link") {
			t.Fatalf("expected symlink refusal, got %v", err)
		}
	})

	t.Run("overlong trace line rejected", func(t *testing.T) {
		dir := t.TempDir()
		long := strings.Repeat("a", 4100) + "\n"
		if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), []byte(long), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(dir, InspectFilter{Limit: 20}); err == nil || !strings.Contains(err.Error(), "too long") {
			t.Fatalf("expected too long error, got %v", err)
		}
	})

	t.Run("show-case on metadata-only exchange rejected", func(t *testing.T) {
		dir := t.TempDir()
		row := CaptureExchange{Index: 1, Method: "GET", RequestBytes: 0, ElapsedMS: 1, Result: "metadata"}
		s200, b2 := 200, 2
		row.Status, row.ResponseBytes = &s200, &b2
		line, _ := json.Marshal(row)
		if err := os.WriteFile(filepath.Join(dir, "trace.jsonl"), append(line, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		idx := 1
		if _, err := Inspect(dir, InspectFilter{ShowCase: &idx, Limit: 20}); err == nil || !strings.Contains(err.Error(), "no saved case") {
			t.Fatalf("expected no saved case error, got %v", err)
		}
	})
}
