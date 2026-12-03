package effects

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFromArgsAndMerge(t *testing.T) {
	c, err := FromArgs([]string{"http,smtp"}, []string{"WEBHOOK_URL=http-url"}, nil, ".", "", "sqlite3 app.db .dump")
	if err != nil {
		t.Fatal(err)
	}
	if !c.HTTP || !c.SMTP || !c.SMTPParts || c.Env["WEBHOOK_URL"] != "http-url" || *c.DBDump != "sqlite3 app.db .dump" || !c.Serial() {
		t.Fatalf("%+v", c)
	}
	if none, err := FromArgs(nil, nil, nil, ".", "", ""); err != nil || none != nil {
		t.Fatalf("no flags: %+v %v", none, err)
	}
	for _, bad := range [][]string{{"ftp"}} {
		if _, err := FromArgs(bad, nil, nil, ".", "", ""); err == nil || !strings.Contains(err.Error(), "unknown effect `ftp`") {
			t.Fatalf("%v", err)
		}
	}
	if _, err := FromArgs(nil, []string{"X=ftp-url"}, nil, ".", "", ""); err == nil || !strings.Contains(err.Error(), "KIND is one of") {
		t.Fatalf("%v", err)
	}
	raw, _ := FromArgs([]string{"smtp-raw"}, nil, nil, ".", "", "")
	if !raw.SMTP || raw.SMTPParts {
		t.Fatalf("smtp-raw: %+v", raw)
	}
	// --effect-env alone turns on its sink without dropping the saved one or the dump.
	saved, _ := FromArgs([]string{"smtp"}, nil, nil, ".", "", "dump")
	given, _ := FromArgs(nil, []string{"HOOK=http-url"}, nil, ".", "", "")
	m := Merge(saved, given)
	if !m.HTTP || !m.SMTP || !m.SMTPParts || m.Env["HOOK"] != "http-url" || m.DBDump == nil || *m.DBDump != "dump" {
		t.Fatalf("merge: %+v", m)
	}
	// --effects names the kinds, so it replaces them.
	named, _ := FromArgs([]string{"http"}, nil, nil, ".", "", "")
	if m := Merge(saved, named); m.SMTP || !m.HTTP || m.DBDump == nil {
		t.Fatalf("named: %+v", m)
	}
	if Merge(nil, nil) != nil || Merge(saved, nil) != saved {
		t.Fatal("merge with nil")
	}
}

func TestResponseRules(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "reply.json"), []byte(`{"id": 7}`), 0o644)
	r, err := ParseResponseRule("POST /hooks/*=201 @reply.json", dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Method != "POST" || r.Path != "/hooks/*" || r.Status != 201 || r.Body != `{"id": 7}` || *r.ContentType != "application/json" {
		t.Fatalf("%+v", r)
	}
	if !r.matches("POST", "http://example.test/hooks/a?x=1") || r.matches("GET", "/hooks/a") || r.matches("POST", "/other") {
		t.Fatal("matches")
	}
	any, err := ParseResponseRule("/x=404 gone", dir)
	if err != nil || any.Method != "*" || any.Body != "gone" || *any.ContentType != "text/plain; charset=utf-8" {
		t.Fatalf("%+v %v", any, err)
	}
	for spec, want := range map[string]string{
		"GET /x=99":    "invalid HTTP status",
		"GET x=200":    "must start with `/`",
		"G@T /x=200":   "invalid HTTP method",
		"GET /x":       "give `METHOD",
		"GET /x=200 @": "missing file path",
	} {
		if _, err := ParseResponseRule(spec, dir); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", spec, err)
		}
	}
	if !globMatch("/a/*/c", "/a/b/c") || globMatch("/a/*/c", "/a/b/d") || !globMatch("*", "") {
		t.Fatal("glob")
	}
}

func TestDumpFailure(t *testing.T) {
	text := []byte("db\n(db dump failed: exit status 1)\n")
	if f := DumpFailure(text); f != "(db dump failed: exit status 1)" || DumpFailureReason(f) != "exit status 1" {
		t.Fatalf("%q", f)
	}
	if DumpFailure([]byte("db\n1 dave\n")) != "" {
		t.Fatal("no failure")
	}
	if dumpText([]byte("1 dave\r\n2 erin\r\n")) != "1 dave\n2 erin\n" || dumpText([]byte("a\rb\r\n")) != "a\rb\n" {
		t.Fatal("dumpText")
	}
	if bodyText([]byte{0xff}) != "(1 byte)" || bodyText([]byte{0xff, 0xfe}) != "(2 bytes)" || bodyText([]byte("hi")) != "hi" {
		t.Fatal("bodyText")
	}
}

func TestOnlyScriptsOfTheRepositoryArePointedAtIt(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, "my scripts"), 0o755)
	for _, f := range []string{"reset.py", "my scripts/seed.py", "schema.sql", "snapshot.sql", "app.db"} {
		os.WriteFile(filepath.Join(repo, f), nil, 0o644)
	}
	at := func(f string) string { return quoted(filepath.Join(repo, f)) }
	for cmd, want := range map[string]string{
		"python3 reset.py --all":                         "python3 " + at("reset.py") + " --all",
		`python3 "my scripts/seed.py" --all`:             "python3 " + at("my scripts/seed.py") + " --all",
		"sqlite3 app.db < schema.sql":                    "sqlite3 app.db < " + at("schema.sql"),
		"sqlite3 app.db <schema.sql":                     "sqlite3 app.db <" + at("schema.sql"),
		"sqlite3 app.db .dump > snapshot.sql":            "sqlite3 app.db .dump > snapshot.sql",
		"sqlite3 app.db .dump >> snapshot.sql":           "sqlite3 app.db .dump >> snapshot.sql",
		"sqlite3 app.db .dump 2> snapshot.sql":           "sqlite3 app.db .dump 2> snapshot.sql",
		"python3  reset.py;  echo  ok":                   "python3  " + at("reset.py") + ";  echo  ok",
		"python3 missing.py":                             "python3 missing.py",
		"python3 " + filepath.Join(repo, "reset.py"):     "python3 " + filepath.Join(repo, "reset.py"),
		"cat <<EOF\nreset.py\nEOF\npython3 reset.py":     "cat <<EOF\nreset.py\nEOF\npython3 " + at("reset.py"),
		"echo hi # python3 reset.py":                     "echo hi # python3 reset.py",
		"sqlite3 app.db <<< 'select 1' && echo reset.py": "sqlite3 app.db <<< 'select 1' && echo " + at("reset.py"),
	} {
		if got := withRepoScripts(cmd, repo); got != want {
			t.Errorf("%q:\n got %q\nwant %q", cmd, got, want)
		}
	}
	words := func(cmd string) []string {
		var out []string
		for _, w := range shellWords(cmd, true) {
			out = append(out, w.text)
		}
		return out
	}
	for cmd, want := range map[string][]string{
		"python3 \\\nreset.py":     {"python3", "reset.py"},
		"echo '' x":                {"echo", "", "x"},
		"python3 re\\\nset.py":     {"python3", "reset.py"},
		"(python3 reset.py)":       {"python3", "reset.py"},
		"python3 '(x).py'":         {"python3", "(x).py"},
		`echo "a\"b" "c\d"`:        {"echo", `a"b`, `c\d`},
		`echo 'a\b'`:               {"echo", `a\b`},
		"echo result > snap.sql":   {"echo", "result", ">", "snap.sql"},
		"python3 \"re\\\nset.py\"": {"python3", "reset.py"},
	} {
		if got := words(cmd); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q, want %q", cmd, got, want)
		}
	}
	cmdWords := shellWords(`python3 "my(1).py" ^& echo`, false)
	if len(cmdWords) != 4 || cmdWords[1].text != "my(1).py" || cmdWords[2].text != "&" {
		t.Errorf("cmd: %+v", cmdWords)
	}
}

const multipartMail = "From: =?UTF-8?B?QXBw?= <app@example.test>\r\n" +
	"To: alice@example.test\r\n" +
	"Subject: =?UTF-8?Q?Hello_=E2=80=94?= =?UTF-8?Q?_alice?=\r\n" +
	"Date: Thu, 03 Dec 2026 09:00:00 +0000\r\n" +
	"Message-ID: <1@x>\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: multipart/mixed; boundary=outer\r\n" +
	"\r\n" +
	"--outer\r\n" +
	"Content-Type: multipart/alternative; boundary=\"alt\"\r\n" +
	"\r\n" +
	"--alt\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"Content-Transfer-Encoding: quoted-printable\r\n" +
	"\r\n" +
	"hi alice from caf=C3=A9\r\n" +
	"--alt\r\n" +
	"Content-Type: text/html; charset=iso-8859-1\r\n" +
	"Content-Transfer-Encoding: base64\r\n" +
	"\r\n" +
	"PHA+Y2Fm6TwvcD4=\r\n" +
	"--alt--\r\n" +
	"--outer\r\n" +
	"Content-Type: application/pdf\r\n" +
	"Content-Disposition: attachment; filename=\"doc.pdf\"\r\n" +
	"Content-Transfer-Encoding: base64\r\n" +
	"\r\n" +
	"JVBERi0xLjQ=\r\n" +
	"--outer--\r\n"

func TestFormatEmail(t *testing.T) {
	got := FormatEmail(multipartMail)
	want := "From: App <app@example.test>\n" +
		"To: alice@example.test\n" +
		"Subject: Hello — alice\n" +
		"part text/plain\n" +
		"hi alice from café\n" +
		"part text/html\n" +
		"<p>café</p>\n" +
		"attachment doc.pdf (application/pdf, 8 bytes, sha256:e16fa5d9b51928755db85b917f0297babaf22c7a47e97d9212adab56e61ba04e)\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	// An unknown charset gives its bytes, so two different texts never read as the same.
	if got := decodeCharset([]byte{0x82, 0xa0}, "x-no-such-charset"); got != "[x-no-such-charset bytes: 82a0]" {
		t.Fatal(got)
	}
	if got := decodeCharset([]byte{0x80}, "windows-1252"); got != "€" {
		t.Fatal(got)
	}
}

func TestSinksRecordHTTPAndMail(t *testing.T) {
	c, err := FromArgs([]string{"http,smtp"}, []string{"HOOK=http-url", "MAIL_URL=smtp-url"}, []string{"POST /teapot=418 short and stout"}, ".", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Start(c)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	env := map[string]string{}
	for _, kv := range s.Env() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	if env["HOOK"] == "" || env["HOOK"] != env["HTTP_PROXY"] || env["NO_PROXY"] != "" || env["SMTP_HOST"] != "127.0.0.1" ||
		env["MAIL_URL"] != "smtp://127.0.0.1:"+env["SMTP_PORT"] || env[SMTPSinkEnv] != env["MAIL_URL"] {
		t.Fatalf("%v", env)
	}
	res, err := http.Post(env["HOOK"]+"/signup", "application/json", strings.NewReader(`{"user": "alice"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(body) != "{}" {
		t.Fatalf("%d %q", res.StatusCode, body)
	}
	res, err = http.Post(env["HOOK"]+"/teapot", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 418 || string(body) != "short and stout" {
		t.Fatalf("%d %q", res.StatusCode, body)
	}
	// A proxied HTTPS request is recorded as its CONNECT and refused.
	conn, err := net.Dial("tcp", strings.TrimPrefix(env["HOOK"], "http://"))
	if err != nil {
		t.Fatal(err)
	}
	conn.Write([]byte("CONNECT api.example.test:443 HTTP/1.1\r\nHost: api.example.test:443\r\n\r\n"))
	line, _ := bufio.NewReader(conn).ReadString('\n')
	conn.Close()
	if !strings.HasPrefix(line, "HTTP/1.1 502") {
		t.Fatal(line)
	}
	msg := "From: app@example.test\r\nTo: bob@example.test\r\nSubject: welcome\r\n\r\nhi bob\r\n.leading dot\r\n"
	if err := smtp.SendMail("127.0.0.1:"+env["SMTP_PORT"], nil, "app@example.test", []string{"bob@example.test"}, []byte(msg)); err != nil {
		t.Fatal(err)
	}
	got := string(s.Take(t.TempDir(), "."))
	want := "http POST http://sink/signup\ncontent-type: application/json\n\n{\"user\": \"alice\"}\n" +
		"http POST http://sink/teapot\ncontent-type: text/plain\n" +
		"https CONNECT api.example.test:443\n" +
		"smtp from <app@example.test> to <bob@example.test>\nFrom: app@example.test\nTo: bob@example.test\nSubject: welcome\npart text/plain\nhi bob\n.leading dot\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := s.Take(t.TempDir(), "."); len(again) != 0 {
		t.Fatalf("taken twice: %q", again)
	}
}

func TestDBResetAndDumpRunWhereTheCaseRuns(t *testing.T) {
	repo, work := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(repo, "reset.sh"), []byte("echo reset > state.txt\n"), 0o644)
	c, _ := FromArgs(nil, nil, nil, repo, "sh reset.sh", "cat state.txt; printf 'x\\r\\n'")
	s, err := Start(c)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Reset(work, repo); err != nil {
		t.Fatal(err)
	}
	if got := string(s.Take(work, repo)); got != "db\nreset\nx\n" {
		t.Fatalf("%q", got)
	}
	bad, _ := FromArgs(nil, nil, nil, repo, "exit 3", "echo half; exit 2")
	s2, _ := Start(bad)
	defer s2.Close()
	if err := s2.Reset(work, repo); err == nil || !strings.Contains(err.Error(), "--db-reset `exit 3` failed") {
		t.Fatal(err)
	}
	if got := string(s2.Take(work, repo)); got != "db\nhalf\n(db dump failed: exit status 2)\n" {
		t.Fatalf("%q", got)
	}
}
