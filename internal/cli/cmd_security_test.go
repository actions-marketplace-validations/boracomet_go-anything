package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/security"
)

func runSecCLI(args ...string) (string, error) {
	root := NewRoot()
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs(args)
	err := root.Execute()
	return buf.String(), err
}

func TestSecurityListAndInitCLI(t *testing.T) {
	out, err := runSecCLI("security", "list", "--json")
	if err != nil {
		t.Fatalf("security list --json: %v\n%s", err, out)
	}
	var listRep security.ListReport
	if err := json.Unmarshal([]byte(out), &listRep); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(listRep.Checks) != 11 {
		t.Fatalf("expected 11 checks, got %d", len(listRep.Checks))
	}

	dir := t.TempDir()
	out, err = runSecCLI("security", "init", "all", "--out", dir, "--json")
	if err != nil {
		t.Fatalf("security init all: %v\n%s", err, out)
	}
	var initRep security.InitReport
	if err := json.Unmarshal([]byte(out), &initRep); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(initRep.Files) != 11 {
		t.Fatalf("expected 11 plan files, got %d", len(initRep.Files))
	}
}

func TestSecurityDemoCLI(t *testing.T) {
	out, err := runSecCLI("security", "demo", "cors", "--json")
	if err != nil {
		t.Fatalf("security demo cors --json: %v\n%s", err, out)
	}
	var demoRep security.DemoReport
	if err := json.Unmarshal([]byte(out), &demoRep); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if !demoRep.Passed || len(demoRep.Checks) != 1 || !demoRep.Checks[0].BrokenRefused || !demoRep.Checks[0].FixedPassed {
		t.Fatalf("unexpected demo report: %+v", demoRep)
	}
}

func TestSecurityRunVerdictAndLoopbackRefusalCLI(t *testing.T) {
	dir := t.TempDir()
	planPath := filepath.Join(dir, "cors.toml")
	planText := `version = 1
[cors]
enabled = true
path = "/api"
`
	if err := os.WriteFile(planPath, []byte(planText), 0o600); err != nil {
		t.Fatal(err)
	}

	// Non-loopback host must be refused with a non-verdict error.
	_, err := runSecCLI("security", "run", planPath, "--original", "http://example.com", "--port", "http://127.0.0.1:8080")
	if err == nil || !strings.Contains(err.Error(), "non-loopback") {
		t.Fatalf("expected non-loopback refusal, got: %v", err)
	}

	origSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer origSrv.Close()

	// Broken port reflects untrusted origin with credentials -> regression verdict (exit 1).
	brokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Get("Origin"); o != "" {
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer brokenSrv.Close()

	out, err := runSecCLI("security", "run", planPath, "--original", origSrv.URL, "--port", brokenSrv.URL, "--json")
	var v verdict
	if !errors.As(err, &v) {
		t.Fatalf("expected Verdict error on regression, got: %v\noutput: %s", err, out)
	}
	var rep security.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if !rep.HasFailure || rep.Summary.Regression != 1 {
		t.Fatalf("expected 1 regression, got %+v", rep.Summary)
	}

	// Fixed port passes with exit 0.
	fixedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer fixedSrv.Close()

	out, err = runSecCLI("security", "run", planPath, "--original", origSrv.URL, "--port", fixedSrv.URL, "--json")
	if err != nil {
		t.Fatalf("expected pass for fixed port, got: %v\n%s", err, out)
	}
	var passRep security.Report
	if err := json.Unmarshal([]byte(out), &passRep); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if !passRep.Passed || passRep.HasFailure {
		t.Fatalf("expected Passed=true, got %+v", passRep)
	}
}

// A plan whose checks could not run must not look like a pass to CI.
func TestSecurityRunFailsWhenNothingWasChecked(t *testing.T) {
	dir := t.TempDir()
	if _, err := runSecCLI("security", "init", "access_control", "--out", dir); err != nil {
		t.Fatal(err)
	}
	plans, _ := filepath.Glob(filepath.Join(dir, "*.toml"))
	if len(plans) == 0 {
		t.Fatal("init wrote no plan")
	}
	_, err := runSecCLI("security", "run", plans[0], "--original", "http://127.0.0.1:1", "--port", "http://127.0.0.1:1")
	if err == nil || !strings.Contains(err.Error(), "not checked") {
		t.Fatalf("err = %v, want an incomplete verdict", err)
	}
}
