package apphttp

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
)

func TestHelperSelectionServer(t *testing.T) {
	if os.Getenv("GO_ANYTHING_TEST_SELECTION_SERVER") != "1" {
		return
	}
	port := os.Getenv("PORT")
	dupMode := os.Getenv("GO_ANYTHING_TEST_DUP_DROP") == "1"
	mux := http.NewServeMux()
	mux.HandleFunc("/one", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		if dupMode {
			_, _ = w.Write([]byte(`{"a":2}`))
			return
		}
		_, _ = w.Write([]byte(`{"a":1,"a":2}`))
	})
	mux.HandleFunc("/two", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, mux)
}

func TestHTTPReplaySelectionAndDuplicateJSON(t *testing.T) {
	repo := t.TempDir()
	casesDir := app.Dir(repo)
	httpDir := filepath.Join(casesDir, Dir)
	if err := os.MkdirAll(httpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := app.NewConfig("srv")
	cfg.HTTP = json.RawMessage("{}")
	cfg.Normalize = []string{"key-order"}
	cfg.Recorded = []string{"one", "two"}
	if err := cfg.Save(repo); err != nil {
		t.Fatal(err)
	}
	if err := writeCase(httpDir, "one", &Req{Method: "GET", Path: "/one"}, 200, map[string]string{"content-type": "application/json"}, nil, []byte(`{"a":1,"a":2}`), false); err != nil {
		t.Fatal(err)
	}
	if err := writeCase(httpDir, "two", &Req{Method: "GET", Path: "/two"}, 200, map[string]string{"content-type": "application/json"}, nil, []byte(`{"ok":true}`), false); err != nil {
		t.Fatal(err)
	}

	t.Setenv("GO_ANYTHING_TEST_SELECTION_SERVER", "1")
	t.Setenv("GO_ANYTHING_TEST_DUP_DROP", "")
	cmd := []string{os.Args[0], "-test.run=^TestHelperSelectionServer$"}

	// --case selects 1 of 2 and preserves duplicate JSON members.
	out, err := app.Replay(app.ReplayOptions{Repo: repo, Command: cmd, Case: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Selection == nil || out.Selection.Kind != "cases" || out.Selection.Selected != 1 || out.Selection.Available != 2 {
		t.Fatalf("unexpected HTTP selection: %+v", out.Selection)
	}
	if out.Passed != 1 || out.Total != 1 || len(out.Failures) != 0 {
		t.Fatalf("expected 1/1 passed, got %+v", out)
	}

	// Dropping the duplicate member must fail even with --normalize key-order!
	t.Setenv("GO_ANYTHING_TEST_DUP_DROP", "1")
	failOut, err := app.Replay(app.ReplayOptions{Repo: repo, Command: cmd, Case: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if failOut.Passed != 0 || len(failOut.Failures) != 1 {
		t.Fatalf("expected failure when duplicate JSON member is dropped, got %+v", failOut)
	}
}
