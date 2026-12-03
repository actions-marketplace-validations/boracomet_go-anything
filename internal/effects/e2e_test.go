package effects_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	_ "github.com/boracomet/go-anything/internal/apphttp" // registers the server recorder
	"github.com/boracomet/go-anything/internal/effects"
)

// fixture copies testdata/fixtures/effects/<name> into a new folder.
func fixture(t *testing.T, name string, tools ...string) string {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	repo := t.TempDir()
	src := filepath.Join("..", "..", "testdata", "fixtures", "effects", name)
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(repo, e.Name()), data, 0o644)
	}
	return repo
}

func record(t *testing.T, opts app.RecordOptions) *app.RecordOutcome {
	t.Helper()
	out, err := app.Record(opts)
	if err != nil {
		t.Fatal(err)
	}
	if out.Cases < 2 || len(out.Unstable) > 0 || len(out.TimedOut) > 0 {
		t.Fatalf("%+v", out)
	}
	return out
}

func replay(t *testing.T, repo string, command ...string) *app.ReplayOutcome {
	t.Helper()
	out, err := app.Replay(app.ReplayOptions{Repo: repo, Command: command})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// refusedOnEffects: every case fails, and only on its effects.
func refusedOnEffects(t *testing.T, out *app.ReplayOutcome, also ...string) {
	t.Helper()
	if out.Passed != 0 || out.Total < 2 {
		t.Fatalf("passed %d of %d: %+v", out.Passed, out.Total, out.Failures)
	}
	for _, f := range out.Failures {
		named := false
		for _, p := range f.Problems {
			switch {
			case p.Field == effects.Ext:
				named = true
			case !contains(also, p.Field):
				t.Errorf("%s: unexpected problem %s: %s", f.Case, p.Field, p.Detail)
			}
		}
		if !named {
			t.Errorf("%s: the effects are not named: %+v", f.Case, f.Problems)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func fxOf(t *testing.T, kinds, env []string, dbReset, dbDump string) *effects.Config {
	c, err := effects.FromArgs(kinds, env, nil, ".", dbReset, dbDump)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAPythonCLIThatForgetsTheWebhookFails(t *testing.T) {
	repo := fixture(t, "webhook-cli", "python3")
	record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "notify.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"),
		Effects: fxOf(t, nil, []string{"WEBHOOK_URL=http-url"}, "", "")})
	got, _ := os.ReadFile(filepath.Join(app.Dir(repo), "alice.effects"))
	if string(got) != "http POST http://sink/signup\ncontent-type: application/json\n\n{\"user\": \"alice\"}\n" {
		t.Fatalf("%q", got)
	}
	config, err := app.LoadConfig(repo)
	if err != nil || config.Effects == nil || config.Effects.Env["WEBHOOK_URL"] != "http-url" {
		t.Fatalf("saved: %+v %v", config, err)
	}
	if same := replay(t, repo); same.Passed != same.Total {
		t.Fatalf("%+v", same.Failures)
	}
	refusedOnEffects(t, replay(t, repo, "python3", "notify_skip.py"))
}

func TestANodeServerThatForgetsTheMailFails(t *testing.T) {
	repo := fixture(t, "mail-server", "node")
	yes := true
	record(t, app.RecordOptions{Repo: repo, Run: []string{"node", "server.js"}, HTTP: &yes, Effects: fxOf(t, []string{"smtp"}, nil, "", "")})
	got, _ := os.ReadFile(filepath.Join(app.Dir(repo), "http", "example-001-post-signup.effects"))
	want := "smtp from <app@example.test> to <alice@example.test>\nFrom: App <app@example.test>\nTo: alice@example.test\nSubject: welcome\npart text/plain\nhi alice\n"
	if string(got) != want {
		t.Fatalf("%q", got)
	}
	if same := replay(t, repo, "node", "server.js"); same.Passed != same.Total || same.Total != 2 {
		t.Fatalf("%+v", same.Failures)
	}
	refusedOnEffects(t, replay(t, repo, "env", "MAILS=0", "node", "server.js"))
	twice := replay(t, repo, "env", "MAILS=2", "node", "server.js")
	refusedOnEffects(t, twice)
	if !strings.Contains(twice.Failures[0].Problems[0].Detail, "smtp from") {
		t.Fatalf("%+v", twice.Failures[0])
	}
}

func TestACLIThatForgetsTheRowFails(t *testing.T) {
	repo := fixture(t, "sqlite-cli", "python3", "sqlite3")
	record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "add.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"),
		Effects: fxOf(t, nil, nil, "", "sqlite3 app.db .dump")})
	got, _ := os.ReadFile(filepath.Join(app.Dir(repo), "dave.effects"))
	if !strings.HasPrefix(string(got), "db\n") || !strings.Contains(string(got), "INSERT INTO users VALUES(1,'dave');") {
		t.Fatalf("%q", got)
	}
	if same := replay(t, repo); same.Passed != same.Total {
		t.Fatalf("%+v", same.Failures)
	}
	// The database file the app wrote is compared too; the dump says which row is missing.
	out := replay(t, repo, "env", "ROWS=0", "python3", "add.py")
	refusedOnEffects(t, out, "file app.db")
	if !strings.Contains(out.Failures[0].Problems[0].Detail, "INSERT INTO users") {
		t.Fatalf("%+v", out.Failures[0])
	}
}

func TestADumpThatFailsIsAnError(t *testing.T) {
	repo := fixture(t, "sqlite-cli", "python3")
	_, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "add.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"),
		Effects: fxOf(t, nil, nil, "", "exit 4")})
	if err == nil || !strings.Contains(err.Error(), "--db-dump failed while recording (exit status 4)") {
		t.Fatalf("%v", err)
	}
}
