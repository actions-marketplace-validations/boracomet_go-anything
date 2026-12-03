package effects_test

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/effects"
)

// Ports of rust-anything's tests/effects.rs: `app record --effects` and `app replay` on real
// Python apps (the reference's `common::python()` is python3 here).

const pfxNotify = `import json, os, smtplib, sys, urllib.request
from email.message import EmailMessage

name = sys.argv[1] if len(sys.argv) > 1 else "nobody"
times = int(os.environ.get("MAILS", "1"))
req = urllib.request.Request(
    os.environ["WEBHOOK_URL"] + "/signup",
    data=json.dumps({"user": name}).encode(),
    headers={"Content-Type": "application/json"},
    method="POST",
)
urllib.request.urlopen(req).read()
for _ in range(times):
    m = EmailMessage()
    m["From"] = "app@example.test"
    m["To"] = name + "@example.test"
    m["Subject"] = "welcome"
    m.set_content("hi " + name)
    with smtplib.SMTP(os.environ["SMTP_HOST"], int(os.environ["SMTP_PORT"]), local_hostname="localhost") as s:
        s.send_message(m)
print("signed up", name)
`

// pfxRepo writes files into a new repository; it skips without python3 or in -short.
func pfxRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("records real apps")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	repo := t.TempDir()
	for name, text := range files {
		p := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func pfxConfig(t *testing.T, kinds, env, responses []string, repo, reset, dump string) *effects.Config {
	t.Helper()
	c, err := effects.FromArgs(kinds, env, responses, repo, reset, dump)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func pfxRecord(t *testing.T, opts app.RecordOptions) *app.RecordOutcome {
	t.Helper()
	if opts.Inputs == "" {
		opts.Inputs = filepath.Join(opts.Repo, "inputs.jsonl")
	}
	out, err := app.Record(opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Unstable) > 0 {
		t.Fatalf("unstable: %+v", out)
	}
	return out
}

func pfxReplay(t *testing.T, repo, build string) *app.ReplayOutcome {
	t.Helper()
	out, err := app.Replay(app.ReplayOptions{Repo: repo, Build: build})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func pfxRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func pfxFreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestParityASecondEmailFailsReplayEvenWhenTheOutputMatches(t *testing.T) {
	repo := pfxRepo(t, map[string]string{
		"notify.py":    pfxNotify,
		"twice.py":     strings.Replace(pfxNotify, `"MAILS", "1"`, `"MAILS", "2"`, 1),
		"inputs.jsonl": "{\"name\": \"alice\", \"args\": [\"alice\"]}\n{\"name\": \"bob\", \"args\": [\"bob\"]}\n",
	})
	out := pfxRecord(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "notify.py"}, Name: "notify",
		Effects: pfxConfig(t, []string{"smtp"}, []string{"WEBHOOK_URL=http-url"}, nil, repo, "", "")})
	if out.Cases < 2 {
		t.Fatalf("%+v", out)
	}
	recorded := pfxRead(t, filepath.Join(app.Dir(repo), "alice.effects"))
	if !strings.HasPrefix(recorded, "http POST http://sink/signup\ncontent-type: application/json\n") ||
		!strings.Contains(recorded, `{"user": "alice"}`) ||
		strings.Count(recorded, "smtp from <app@example.test> to <alice@example.test>") != 1 {
		t.Fatal(recorded)
	}
	if same := pfxReplay(t, repo, "python3 notify.py"); same.Passed != same.Total {
		t.Fatalf("%+v", same.Failures)
	}
	twice := pfxReplay(t, repo, "python3 twice.py")
	if twice.Passed != 0 {
		t.Fatalf("%+v", twice)
	}
	for _, f := range twice.Failures {
		if len(f.Problems) != 1 || f.Problems[0].Field != effects.Ext {
			t.Errorf("%+v", f)
		}
	}
}

func TestParityAnHTTPSRequestReachesTheSinkAndNotTheNetwork(t *testing.T) {
	repo := pfxRepo(t, map[string]string{
		"notify.py":    "import urllib.request\ntry:\n    urllib.request.urlopen('https://hooks.example.test/a', data=b'x')\nexcept Exception as e:\n    print('failed', type(e).__name__)\n",
		"inputs.jsonl": "{\"name\": \"a\", \"args\": []}\n",
	})
	out := pfxRecord(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "notify.py"}, Name: "notify",
		Effects: pfxConfig(t, []string{"http"}, nil, nil, repo, "", "")})
	if out.Cases != 1 {
		t.Fatalf("%+v", out)
	}
	if recorded := pfxRead(t, filepath.Join(app.Dir(repo), "a.effects")); !strings.Contains(recorded, "https CONNECT hooks.example.test:443") {
		t.Fatal(recorded)
	}
}

const pfxServer = `import json, os, smtplib
from email.message import EmailMessage
from http.server import BaseHTTPRequestHandler, HTTPServer

MAILS = int(os.environ.get("MAILS", "1"))

class H(BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def reply(self, code, body):
        data = json.dumps(body).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        self.reply(200, {"ok": True})

    def do_POST(self):
        n = int(self.headers.get("Content-Length", "0"))
        user = json.loads(self.rfile.read(n) or b"{}").get("user", "nobody")
        for _ in range(MAILS):
            m = EmailMessage()
            m["From"] = "app@example.test"
            m["To"] = user + "@example.test"
            m["Subject"] = "welcome"
            m.set_content("hi " + user)
            with smtplib.SMTP(os.environ["SMTP_HOST"], int(os.environ["SMTP_PORT"]), local_hostname="localhost") as s:
                s.send_message(m)
        self.reply(201, {"user": user})

HTTPServer(("127.0.0.1", int(os.environ["PORT"])), H).serve_forever()
`

func TestParityAServerThatMailsTwiceFailsOnlyOnThatRequest(t *testing.T) {
	repo := pfxRepo(t, map[string]string{
		"server.py": pfxServer,
		"twice.py":  strings.Replace(pfxServer, `"MAILS", "1"`, `"MAILS", "2"`, 1),
		"inputs.jsonl": "{\"name\": \"health\", \"method\": \"GET\", \"path\": \"/health\"}\n" +
			"{\"name\": \"signup\", \"method\": \"POST\", \"path\": \"/signup\", \"headers\": {\"Content-Type\": \"application/json\"}, \"body\": \"{\\\"user\\\": \\\"carol\\\"}\"}\n",
	})
	yes, port := true, pfxFreePort(t)
	out := pfxRecord(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "server.py"}, Name: "server", HTTP: &yes, Port: &port,
		Effects: pfxConfig(t, []string{"smtp"}, nil, nil, repo, "", "")})
	if out.Cases != 2 {
		t.Fatalf("%+v", out)
	}
	httpDir := filepath.Join(app.Dir(repo), "http")
	if got := pfxRead(t, filepath.Join(httpDir, "health.effects")); got != "" {
		t.Fatalf("%q", got)
	}
	if mail := pfxRead(t, filepath.Join(httpDir, "signup.effects")); !strings.HasPrefix(mail, "smtp from <app@example.test> to <carol@example.test>\n") {
		t.Fatal(mail)
	}
	if same := pfxReplay(t, repo, "python3 server.py"); same.Passed != same.Total {
		t.Fatalf("%+v", same.Failures)
	}
	twice := pfxReplay(t, repo, "python3 twice.py")
	if twice.Passed != 1 || twice.Total != 2 || twice.Failures[0].Case != "signup" || twice.Failures[0].Problems[0].Field != effects.Ext {
		t.Fatalf("%+v", twice)
	}
}

const pfxDBApp = `import os, sqlite3, sys
db = sqlite3.connect("app.db")
name = sys.argv[1] if len(sys.argv) > 1 else "nobody"
for _ in range(int(os.environ.get("ROWS", "1"))):
    db.execute("insert into users(name) values (?)", (name,))
db.commit()
print("added", name)
`

func TestParityRowsWrittenDifferentlyFailReplayThroughTheDBDump(t *testing.T) {
	repo := pfxRepo(t, map[string]string{
		"add.py":       pfxDBApp,
		"add_twice.py": strings.Replace(pfxDBApp, `"ROWS", "1"`, `"ROWS", "2"`, 1),
		"reset.py":     "import sqlite3\ndb = sqlite3.connect('app.db')\ndb.execute('drop table if exists users')\ndb.execute('create table users(id integer primary key, name text)')\ndb.commit()\n",
		"dump.py":      "import sqlite3\nfor row in sqlite3.connect('app.db').execute('select id, name from users order by id'):\n    print(*row)\n",
		"inputs.jsonl": "{\"name\": \"dave\", \"args\": [\"dave\"]}\n",
	})
	pfxRecord(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "add.py"}, Name: "add",
		Effects: pfxConfig(t, nil, nil, nil, repo, "python3 reset.py", "python3 dump.py")})
	if got := pfxRead(t, filepath.Join(app.Dir(repo), "dave.effects")); got != "db\n1 dave\n" {
		t.Fatalf("%q", got)
	}
	if same := pfxReplay(t, repo, "python3 add.py"); same.Passed != same.Total {
		t.Fatalf("%+v", same.Failures)
	}
	twice := pfxReplay(t, repo, "python3 add_twice.py")
	for _, f := range twice.Failures {
		if f.Case == "dave" {
			if f.Problems[0].Field != effects.Ext {
				t.Fatalf("%+v", f)
			}
			return
		}
	}
	t.Fatalf("dave did not fail: %+v", twice)
}

const pfxMailerA = `import os, smtplib, sys
from email.message import EmailMessage

name = sys.argv[1] if len(sys.argv) > 1 else "nobody"
m = EmailMessage()
m["From"] = "App <app@example.test>"
m["To"] = f"{name}@example.test"
m["Subject"] = f"Hello — {name}"
m.set_content(f"hi {name} from café", cte="quoted-printable")
m.add_alternative(f"<p>hi {name}</p>", subtype="html", cte="7bit")
m.add_attachment(b"%PDF-1.4", maintype="application", subtype="pdf", filename="doc.pdf")
with smtplib.SMTP(os.environ["SMTP_HOST"], int(os.environ["SMTP_PORT"]), local_hostname="localhost") as s:
    s.send_message(m)
print("sent", name)
`

const pfxMailerB = `import base64, os, smtplib, sys

name = sys.argv[1] if len(sys.argv) > 1 else "nobody"
plain_b64 = base64.b64encode(f"hi {name} from café".encode("utf-8")).decode("ascii")
subj_b64 = base64.b64encode(f"Hello — {name}".encode("utf-8")).decode("ascii")
raw = (
    f"To: {name}@example.test\r\n"
    f"Subject: =?UTF-8?B?{subj_b64}?=\r\n"
    "From: App <app@example.test>\r\n"
    "Message-ID: <lettre-1@rust.local>\r\n"
    "MIME-Version: 1.0\r\n"
    "Content-Type: multipart/mixed; boundary=rust_outer\r\n"
    "\r\n"
    "--rust_outer\r\n"
    "Content-Type: multipart/alternative; boundary=rust_alt\r\n"
    "\r\n"
    "--rust_alt\r\n"
    "Content-Type: text/plain; charset=utf-8\r\n"
    "Content-Transfer-Encoding: base64\r\n"
    "\r\n"
    f"{plain_b64}\r\n"
    "--rust_alt\r\n"
    "Content-Type: text/html; charset=utf-8\r\n"
    "Content-Transfer-Encoding: quoted-printable\r\n"
    "\r\n"
    f"<p>hi {name}</p>\r\n"
    "--rust_alt--\r\n"
    "--rust_outer\r\n"
    "Content-Type: application/pdf; name=\"doc.pdf\"\r\n"
    "Content-Disposition: attachment; filename=\"doc.pdf\"\r\n"
    "Content-Transfer-Encoding: base64\r\n"
    "\r\n"
    "JVBERi0xLjQ=\r\n"
    "--rust_outer--\r\n"
)
with smtplib.SMTP(os.environ["SMTP_HOST"], int(os.environ["SMTP_PORT"]), local_hostname="localhost") as s:
    s.sendmail("app@example.test", [f"{name}@example.test"], raw.encode("utf-8"))
print("sent", name)
`

func TestParitySameMailWithDifferentMIMEFramingMatchesUnlessSMTPRaw(t *testing.T) {
	repo := pfxRepo(t, map[string]string{
		"mailer_a.py":  pfxMailerA,
		"mailer_b.py":  pfxMailerB,
		"inputs.jsonl": "{\"name\": \"alice\", \"args\": [\"alice\"]}\n",
	})
	pfxRecord(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "mailer_a.py"}, Name: "mailer",
		Effects: pfxConfig(t, []string{"smtp"}, nil, nil, repo, "", "")})
	if parts := pfxReplay(t, repo, "python3 mailer_b.py"); parts.Passed != parts.Total {
		t.Fatalf("parts: %+v", parts.Failures)
	}
	pfxRecord(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "mailer_a.py"}, Name: "mailer",
		Effects: pfxConfig(t, []string{"smtp-raw"}, nil, nil, repo, "", "")})
	raw := pfxReplay(t, repo, "python3 mailer_b.py")
	if raw.Passed != 0 || len(raw.Failures) == 0 || raw.Failures[0].Problems[0].Field != effects.Ext {
		t.Fatalf("raw: %+v", raw)
	}
}

func TestParityDBResetAndDumpRunWhereTheCaseRuns(t *testing.T) {
	repo := pfxRepo(t, map[string]string{
		"notes.py": "import sys\nopen('notes.txt', 'a', newline='').write(sys.argv[1] + '\\n')\nprint('added')\n",
		// The repository's own notes.txt must be left alone by the reset and unseen by the dump.
		"notes.txt":       "repo copy\n",
		"reset.py":        "import os\nif os.path.exists('notes.txt'):\n    os.remove('notes.txt')\n",
		"scripts/dump.py": "import os, sys\nsys.stdout.buffer.write(open('notes.txt', 'rb').read() if os.path.exists('notes.txt') else b'(no notes.txt)\\n')\n",
		"inputs.jsonl":    "{\"name\": \"add\", \"args\": [\"hello\"]}\n",
	})
	// Scripts named by a relative path still come from the repository.
	pfxRecord(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "notes.py"}, Name: "notes",
		Effects: pfxConfig(t, nil, nil, nil, repo, "python3 reset.py", "python3 scripts/dump.py")})
	if got := pfxRead(t, filepath.Join(app.Dir(repo), "add.effects")); got != "db\nhello\n" {
		t.Fatalf("%q", got)
	}
	if got := pfxRead(t, filepath.Join(repo, "notes.txt")); got != "repo copy\n" {
		t.Fatalf("%q", got)
	}
	if same := pfxReplay(t, repo, "python3 notes.py"); same.Passed != same.Total {
		t.Fatalf("%+v", same.Failures)
	}
}

func TestParityHTTPEffectResponsesAreSavedAndReplayed(t *testing.T) {
	repo := pfxRepo(t, map[string]string{
		"fixtures/charge.json": `{"id":"ch_42","status":"paid"}`,
		"pay.py": `import json, os, sys, urllib.error, urllib.request
base = os.environ["PAY_API"]
mode = sys.argv[1]
if mode == "charge":
    req = urllib.request.Request(f"{base}/v1/charges", data=b'{"amount":10}', method="POST")
    with urllib.request.urlopen(req) as r:
        data = json.loads(r.read().decode())
        print(f"charged:{r.status}:{data['id']}")
else:
    req = urllib.request.Request(f"{base}/hooks/dead", data=b"{}", method="POST")
    try:
        urllib.request.urlopen(req)
        print("hook:ok")
    except urllib.error.HTTPError as e:
        print(f"hook:err:{e.code}")
`,
		"inputs.jsonl": "{\"name\": \"charge\", \"args\": [\"charge\"]}\n{\"name\": \"gone\", \"args\": [\"gone\"]}\n",
	})
	pfxRecord(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "pay.py"}, Name: "pay",
		Effects: pfxConfig(t, nil, []string{"PAY_API=http-url"}, []string{"POST /v1/charges=201 @fixtures/charge.json", "POST /hooks/*=410"}, repo, "", "")})
	if got := strings.TrimSpace(pfxRead(t, filepath.Join(app.Dir(repo), "charge.stdout"))); got != "charged:201:ch_42" {
		t.Fatalf("%q", got)
	}
	if got := strings.TrimSpace(pfxRead(t, filepath.Join(app.Dir(repo), "gone.stdout"))); got != "hook:err:410" {
		t.Fatalf("%q", got)
	}
	// Replay uses the saved responses even when the fixture file is gone.
	if err := os.Remove(filepath.Join(repo, "fixtures", "charge.json")); err != nil {
		t.Fatal(err)
	}
	if replayed := pfxReplay(t, repo, "python3 pay.py"); replayed.Passed != replayed.Total {
		t.Fatalf("%+v", replayed.Failures)
	}
}
