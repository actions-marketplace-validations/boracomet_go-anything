package appshadow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/apphttp"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/effects"
)

// rust-anything's src/app_shadow.rs unit tests, ported.

func pshNorm(t *testing.T, normalize ...string) *app.Normalizers {
	t.Helper()
	n, err := app.NewNormalizers(&app.Config{Schema: app.Schema, Name: "server", Run: []string{"node", "server.js"}, Normalize: normalize})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func pshResp(status int, headers map[string]string, body string) *Resp {
	if headers == nil {
		headers = map[string]string{}
	}
	return &Resp{Status: status, Headers: headers, Body: []byte(body)}
}

func pshFields(problems []app.Problem) []string {
	out := []string{}
	for _, p := range problems {
		out = append(out, p.Field)
	}
	return out
}

func TestParityShadowAnswersCompareByStatusHeadersAndBodyAsShapes(t *testing.T) {
	norm := pshNorm(t, "timestamps")
	none := map[string]bool{}
	a := pshResp(200, map[string]string{"content-type": "text/plain", "date": "x", "x-at": "2024-01-02T03:04:05Z"}, "at 2024-01-02T03:04:05Z: secret\n")
	same := pshResp(200, map[string]string{"content-type": "text/plain", "x-at": "2025-06-07T08:09:10Z"}, "at 2025-06-07T08:09:10Z: secret\n")
	if p := compare(norm, none, a, same); len(p) != 0 {
		t.Fatalf("%+v", p)
	}
	other := pshResp(500, map[string]string{"x-at": "2025-06-07T08:09:10Z"}, "at 2025: oops\n")
	problems := compare(norm, none, a, other)
	if got := pshFields(problems); !slices.Equal(got, []string{"status", "header content-type", "body"}) {
		t.Fatalf("%v", got)
	}
	text, _ := json.Marshal(problems)
	if strings.Contains(string(text), "secret") || strings.Contains(string(text), "oops") {
		t.Fatal(string(text))
	}
	for i, want := range []string{
		"status (200→500)\n",
		"header content-type (missing key)\n",
		"body (text), line 1, column 4, char 3, length 16 expected, 14 got\n",
	} {
		if problems[i].Detail != want {
			t.Errorf("problem %d: %q, want %q", i, problems[i].Detail, want)
		}
	}
}

func TestParityShadowAHeaderTheOriginalVariedOnIsCheckedForPresenceOnly(t *testing.T) {
	norm := pshNorm(t)
	noisy := map[string]bool{"set-cookie": true}
	a := pshResp(200, map[string]string{"set-cookie": "id=1"}, "")
	if p := compare(norm, noisy, a, pshResp(200, map[string]string{"set-cookie": "id=2"}, "")); len(p) != 0 {
		t.Fatalf("%+v", p)
	}
	if got := pshFields(compare(norm, noisy, a, pshResp(200, nil, ""))); !slices.Equal(got, []string{"header set-cookie"}) {
		t.Fatalf("%v", got)
	}
}

func TestParityShadowTheBuildGetsBothSinksAndNoDatabaseCommands(t *testing.T) {
	saved, err := effects.FromArgs([]string{"smtp-raw"}, []string{"HOOK=http-url"}, nil, "", "reset", "dump")
	if err != nil || saved == nil {
		t.Fatal(err)
	}
	sinks := sinksFor(saved)
	if !sinks.HTTP || !sinks.SMTP || sinks.SMTPParts {
		t.Fatalf("%+v", sinks)
	}
	if sinks.Env["HOOK"] != "http-url" {
		t.Fatalf("%+v", sinks.Env)
	}
	if sinks.DBReset != nil || sinks.DBDump != nil {
		t.Fatalf("%+v", sinks)
	}
	if saved.DBReset == nil {
		t.Fatal("sinksFor changed the saved configuration")
	}
	fresh := sinksFor(nil)
	if !fresh.HTTP || !fresh.SMTP || !fresh.SMTPParts {
		t.Fatalf("%+v", fresh)
	}
}

func TestParityShadowKeptInputsCarryNoCredentials(t *testing.T) {
	// `--keep` wrote every header but `host`, `Authorization` and cookies included, into a file
	// the workflow says to commit.
	dir := t.TempDir()
	inputs := filepath.Join(dir, InputsFile)
	req := &apphttp.Req{Method: "GET", Path: "/users", Headers: map[string]string{
		"Host":          "example.test",
		"Authorization": "Bearer hunter2",
		"Cookie":        "sid=abc",
		"X-Api-Key":     "k-123",
		"x-csrf-token":  "t",
		"Accept":        "application/json",
	}}
	outcome := &Outcome{Requests: 1, Log: filepath.Join(dir, "log.jsonl"), Inputs: inputs}
	if err := record(outcome, mismatchOf(req, nil), req); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(inputs)
	if err != nil {
		t.Fatal(err)
	}
	written := string(data)
	for _, secret := range []string{"hunter2", "sid=abc", "k-123", "example.test"} {
		if strings.Contains(written, secret) {
			t.Errorf("%s in %s", secret, written)
		}
	}
	if !strings.Contains(written, "application/json") {
		t.Error(written)
	}
}

func TestParityShadowABuildThatDoesNotStartLeavesNoScratchFolder(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a build")
	}
	repo := t.TempDir()
	dir := app.Dir(repo)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	config := `{"schema": "` + app.Schema + `", "name": "server", "run": ["node", "server.js"], "http": {}}`
	if err := os.WriteFile(filepath.Join(dir, app.ConfigFile), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	scratch := func(pid int) int {
		prefix := fmt.Sprintf("%s-app-shadow-%d-", core.Name, pid)
		entries, _ := os.ReadDir(os.TempDir())
		n := 0
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), prefix) {
				n++
			}
		}
		return n
	}
	one, secs := 1, uint64(1)
	_, err := Shadow(Options{Repo: repo, Build: "sh -c 'exit 3'", Upstream: "127.0.0.1:1", Requests: &one, TimeoutSecs: &secs})
	left := scratch(os.Getpid())
	if err == nil || !strings.Contains(err.Error(), "starting the build") {
		t.Fatalf("%v", err)
	}
	if left != 0 {
		t.Fatal("the shadow's scratch folder was left behind")
	}
}

func TestParityShadowAMismatchNamesTheRequestByMethodAndPathHash(t *testing.T) {
	req := &apphttp.Req{Method: "GET", Path: "/users/alice"}
	failure := mismatchOf(req, nil)
	if failure.Case != "GET "+hash("/users/alice") {
		t.Fatal(failure.Case)
	}
	if len(failure.Case) != len("GET ")+16 {
		t.Fatal(failure.Case)
	}
	if text := fmt.Sprintf("%+v", failure); strings.Contains(text, "alice") {
		t.Fatal(text)
	}
	if hash("/users/alice") == hash("/users/bob") {
		t.Fatal("same hash")
	}
}
