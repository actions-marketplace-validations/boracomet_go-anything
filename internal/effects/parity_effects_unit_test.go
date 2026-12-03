package effects

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Ports of the `#[cfg(test)]` tests of rust-anything's src/effects.rs (`mod tests` and
// `mod merge_tests`).

func TestParityABinaryBodyCountsItsBytesInTheSingularForOne(t *testing.T) {
	for in, want := range map[string]string{"\xff": "(1 byte)", "\xff\xfe": "(2 bytes)", "hi": "hi", "": ""} {
		if got := bodyText([]byte(in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestParityDBDumpLinesEndWithANewlineOnEveryOS(t *testing.T) {
	for in, want := range map[string]string{"1 dave\r\n2 erin\r\n": "1 dave\n2 erin\n", "1 dave\n": "1 dave\n", "a\rb\r\n": "a\rb\n"} {
		if got := dumpText([]byte(in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// The Go side encodes with encoding/base64 (ParseResponseRule) and decodes with its own lenient
// decodeBase64; both are checked against the vectors.
func TestParityBase64MatchesTheRFC4648Vectors(t *testing.T) {
	for _, v := range [][2]string{{"", ""}, {"f", "Zg=="}, {"fo", "Zm8="}, {"foo", "Zm9v"}, {"foob", "Zm9vYg=="}, {"fooba", "Zm9vYmE="}, {"foobar", "Zm9vYmFy"}} {
		if got := base64.StdEncoding.EncodeToString([]byte(v[0])); got != v[1] {
			t.Errorf("encode %q: %q", v[0], got)
		}
		if got := string(decodeBase64(v[1])); got != v[0] {
			t.Errorf("decode %q: %q", v[1], got)
		}
	}
}

func TestParityBase64RoundTripsEveryByteValue(t *testing.T) {
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	for _, n := range []int{256, 255, 254} {
		if got := decodeBase64(base64.StdEncoding.EncodeToString(all[:n])); !reflect.DeepEqual(got, all[:n]) {
			t.Errorf("%d bytes: % x", n, got)
		}
	}
}

func TestParityBase64DecodingSkipsLineBreaks(t *testing.T) {
	for _, in := range []string{"Zm9v\r\nYmFy", "Zm9v\nYmFy\n"} {
		if got := string(decodeBase64(in)); got != "foobar" {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// pfxRepo makes a repository holding the given (empty) files and returns it with quoted(path).
func pfxRepo(t *testing.T, files ...string) (string, func(string) string) {
	t.Helper()
	repo := t.TempDir()
	for _, f := range files {
		p := filepath.Join(repo, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo, func(f string) string { return quoted(filepath.Join(repo, f)) }
}

func pfxScripts(t *testing.T, repo string, cases [][2]string) {
	t.Helper()
	for _, c := range cases {
		if got := withRepoScripts(c[0], repo); got != c[1] {
			t.Errorf("%q:\n got %q\nwant %q", c[0], got, c[1])
		}
	}
}

func TestParityOnlyScriptsOfTheRepositoryArePointedAtIt(t *testing.T) {
	repo, at := pfxRepo(t, "reset.py", "scripts/seed.sh", "app.db")
	absolute := filepath.Join(repo, "reset.py")
	pfxScripts(t, repo, [][2]string{
		{"python3 reset.py --all", "python3 " + at("reset.py") + " --all"},
		{"sh scripts/seed.sh && sqlite3 app.db .dump", "sh " + at("scripts/seed.sh") + " && sqlite3 app.db .dump"},
		{"python3 missing.py", "python3 missing.py"},
		{"python3 " + absolute, "python3 " + absolute},
	})
}

func TestParityScriptWordsAreReadAsTheShellReadsThem(t *testing.T) {
	repo, at := pfxRepo(t, "reset.py", "my scripts/seed.py", "schema.sql", "snapshot.sql")
	pfxScripts(t, repo, [][2]string{
		{`python3 "reset.py"`, "python3 " + at("reset.py")},
		{`python3 "my scripts/seed.py" --all`, "python3 " + at("my scripts/seed.py") + " --all"},
		{"sqlite3 app.db < schema.sql", "sqlite3 app.db < " + at("schema.sql")},
		{"sqlite3 app.db <schema.sql", "sqlite3 app.db <" + at("schema.sql")},
		{"sqlite3 app.db .dump > snapshot.sql", "sqlite3 app.db .dump > snapshot.sql"},
		{"sqlite3 app.db .dump >> snapshot.sql", "sqlite3 app.db .dump >> snapshot.sql"},
		{"sqlite3 app.db .dump >snapshot.sql", "sqlite3 app.db .dump >snapshot.sql"},
		{"sqlite3 app.db .dump 2> snapshot.sql", "sqlite3 app.db .dump 2> snapshot.sql"},
		{"python3  reset.py;  echo  ok", "python3  " + at("reset.py") + ";  echo  ok"},
	})
}

func pfxWords(cmd string, unix bool) []string {
	out := []string{}
	for _, w := range shellWords(cmd, unix) {
		out = append(out, w.text)
	}
	return out
}

func pfxWantWords(t *testing.T, unix bool, cases map[string][]string) {
	t.Helper()
	for cmd, want := range cases {
		if got := pfxWords(cmd, unix); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %q, want %q", cmd, got, want)
		}
	}
}

func TestParityShContinuationsEscapesAndParenthesesAreReadAsShReadsThem(t *testing.T) {
	pfxWantWords(t, true, map[string][]string{
		"python3 \\\nreset.py":     {"python3", "reset.py"},
		"python3 \\\n  reset.py":   {"python3", "reset.py"},
		"echo '' x":                {"echo", "", "x"},
		"python3 re\\\nset.py":     {"python3", "reset.py"},
		"python3 \"re\\\nset.py\"": {"python3", "reset.py"},
		"(python3 reset.py)":       {"python3", "reset.py"},
		"python3 '(x).py'":         {"python3", "(x).py"},
		`echo "a\"b" "c\d"`:        {"echo", `a"b`, `c\d`},
		`echo 'a\b'`:               {"echo", `a\b`},
	})
	type op struct {
		text string
		op   bool
	}
	var ops []op
	for _, w := range shellWords("echo result > \\\n snapshot.sql", true) {
		ops = append(ops, op{w.text, w.op})
	}
	if want := []op{{"echo", false}, {"result", false}, {">", true}, {"snapshot.sql", false}}; !reflect.DeepEqual(ops, want) {
		t.Errorf("%+v", ops)
	}
}

func TestParityCmdBlocksAndCaretsAreReadAsCmdReadsThem(t *testing.T) {
	pfxWantWords(t, false, map[string][]string{
		"if exist app.db (python reset.py)": {"if", "exist", "app.db", "python", "reset.py"},
		"(python reset.py)":                 {"python", "reset.py"},
		"python my(1).py":                   {"python", "my(1).py"},
		`python "a (1).py"`:                 {"python", "a (1).py"},
		"(echo ^(x^))":                      {"echo", "(x)"},
	})
}

func TestParityShCommentsGiveNoWords(t *testing.T) {
	pfxWantWords(t, true, map[string][]string{
		"# <<EOF\npython3 reset.py":              {"python3", "reset.py"},
		"python3 reset.py # then <<EOF\necho ok": {"python3", "reset.py", "echo", "ok"},
		`echo a#b '#c' "#d"`:                     {"echo", "a#b", "#c", "#d"},
	})
	pfxWantWords(t, false, map[string][]string{"echo # x": {"echo", "#", "x"}})
}

func TestParityRedirectsAndHereDocumentsAreReadAsTheShellReadsThem(t *testing.T) {
	repo, at := pfxRepo(t, "reset.py", "schema.sql", "snapshot.sql")
	cases := [][2]string{
		{"sqlite3 app.db<schema.sql", "sqlite3 app.db<" + at("schema.sql")},
		{"echo result> snapshot.sql", "echo result> snapshot.sql"},
		{"echo result>snapshot.sql", "echo result>snapshot.sql"},
		{"echo result>>snapshot.sql", "echo result>>snapshot.sql"},
		{"python3 check.py 2>&1 >snapshot.sql", "python3 check.py 2>&1 >snapshot.sql"},
		{"cat <<EOF > notes.txt\nschema.sql\nEOF\npython3 reset.py", "cat <<EOF > notes.txt\nschema.sql\nEOF\npython3 " + at("reset.py")},
		{"cat <<-END\n\tschema.sql\n\tEND\npython3 reset.py", "cat <<-END\n\tschema.sql\n\tEND\npython3 " + at("reset.py")},
		{"sqlite3 app.db <<< schema.sql", "sqlite3 app.db <<< schema.sql"},
	}
	if runtime.GOOS != "windows" {
		cases = append(cases, [2]string{"cat <<'EOF'\nschema.sql\nEOF\npython3 reset.py", "cat <<'EOF'\nschema.sql\nEOF\npython3 " + at("reset.py")})
	}
	pfxScripts(t, repo, cases)
}

// pfxSend writes text to a sink port and reads the answer until the sink closes.
func pfxSend(t *testing.T, port, text string) string {
	t.Helper()
	c, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(c, text); err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(c)
	return string(out)
}

func pfxEnv(s *Sinks) map[string]string {
	env := map[string]string{}
	for _, kv := range s.Env() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	return env
}

func pfxStart(t *testing.T, c *Config) (*Sinks, map[string]string) {
	t.Helper()
	s, err := Start(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, pfxEnv(s)
}

func pfxPort(url string) string { return url[strings.LastIndex(url, ":")+1:] }

func pfxConfig(t *testing.T, kinds, env []string, reset, dump string) *Config {
	t.Helper()
	c, err := FromArgs(kinds, env, nil, ".", reset, dump)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestParityHTTPRequestsAndMailBecomeEffects(t *testing.T) {
	s, env := pfxStart(t, pfxConfig(t, []string{"http", "smtp"}, []string{"HOOK=http-url"}, "", ""))
	reply := pfxSend(t, pfxPort(env["HOOK"]), "POST http://hooks.example/new HTTP/1.1\r\nHost: hooks.example\r\nContent-Type: application/json\r\nContent-Length: 7\r\n\r\n{\"a\":1}")
	if !strings.HasPrefix(reply, "HTTP/1.1 200") {
		t.Fatal(reply)
	}
	out := pfxSend(t, env["SMTP_PORT"], "EHLO me\r\nMAIL FROM:<a@x.test>\r\nRCPT TO:<b@y.test>\r\nDATA\r\nSubject: hi\r\n\r\n..dot\r\n.\r\nQUIT\r\n")
	if !strings.Contains(out, "221") {
		t.Fatal(out)
	}
	want := "http POST http://hooks.example/new\ncontent-type: application/json\n\n{\"a\":1}\n" +
		"smtp from <a@x.test> to <b@y.test>\nSubject: hi\npart text/plain\n.dot\n"
	if got := string(s.Take(".", ".")); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if again := s.Take(".", "."); len(again) != 0 {
		t.Fatalf("%q", again)
	}
}

func TestParitySMTPRawRecordsUnparsedMIMEData(t *testing.T) {
	c := pfxConfig(t, []string{"smtp-raw"}, nil, "", "")
	if !c.SMTP || c.SMTPParts {
		t.Fatalf("%+v", c)
	}
	s, env := pfxStart(t, c)
	out := pfxSend(t, env["SMTP_PORT"], "EHLO me\r\nMAIL FROM:<a@x.test>\r\nRCPT TO:<b@y.test>\r\nDATA\r\nX-Custom: keep\r\nSubject: hi\r\n\r\n..dot\r\n.\r\nQUIT\r\n")
	if !strings.Contains(out, "221") {
		t.Fatal(out)
	}
	if got := string(s.Take(".", ".")); got != "smtp from <a@x.test> to <b@y.test>\nX-Custom: keep\nSubject: hi\n\n.dot\n" {
		t.Fatalf("%q", got)
	}
}

// pfxRoundTrip saves a configuration as go-anything.json does and reads it back. NamedKinds is
// not saved (it only says what this run's flags named), so it is left out of the comparison.
func pfxRoundTrip(t *testing.T, c *Config) *Config {
	t.Helper()
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	var back Config
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	want := *c
	want.NamedKinds = false
	if !reflect.DeepEqual(&back, &want) {
		t.Errorf("round trip:\n got %+v\nwant %+v", back, want)
	}
	return &back
}

func TestParityAConfigSavedBeforeSMTPPartsKeepsRecordingRawMail(t *testing.T) {
	var old Config
	if err := json.Unmarshal([]byte(`{"smtp":true}`), &old); err != nil || !old.SMTP || old.SMTPParts {
		t.Fatalf("%+v %v", old, err)
	}
	parts := pfxConfig(t, []string{"smtp"}, nil, "", "")
	if !parts.SMTPParts {
		t.Fatalf("%+v", parts)
	}
	pfxRoundTrip(t, parts)
	if envOnly := pfxConfig(t, nil, []string{"MAIL=smtp-url"}, "", ""); !envOnly.SMTPParts {
		t.Fatalf("%+v", envOnly)
	}
	if raw := pfxConfig(t, []string{"smtp,smtp-raw"}, nil, "", ""); !raw.SMTP || raw.SMTPParts {
		t.Fatalf("%+v", raw)
	}
}

func TestParityEffectArgumentsAreChecked(t *testing.T) {
	if c, err := FromArgs(nil, nil, nil, ".", "", ""); c != nil || err != nil {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := FromArgs([]string{"ftp"}, nil, nil, ".", "", ""); err == nil {
		t.Error("ftp")
	}
	if _, err := FromArgs(nil, []string{"X"}, nil, ".", "", ""); err == nil {
		t.Error("X")
	}
	c := pfxConfig(t, nil, []string{"URL=smtp-url"}, "", "cat db")
	if !c.SMTP || c.HTTP || !c.Serial() {
		t.Fatalf("%+v", c)
	}
}

func TestParityHTTPEffectResponsesMatchMethodWildcardsFixturesAndFallback(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "fixtures"), 0o755)
	os.WriteFile(filepath.Join(dir, "fixtures", "charge.json"), []byte(`{"id":"ch_123","ok":true}`), 0o644)
	c, err := FromArgs(nil, []string{"API_URL=http-url"}, []string{
		"POST /v1/charges=201 @fixtures/charge.json",
		"POST /hooks/ok=202 accepted",
		"POST /hooks/*=500",
		`GET /token=200 {"token":"abc"}`,
	}, dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !c.HTTP || len(c.HTTPResponses) != 4 {
		t.Fatalf("%+v", c)
	}
	saved := pfxRoundTrip(t, c)
	_, env := pfxStart(t, saved)
	port := pfxPort(env["API_URL"])
	check := func(req string, prefix string, also ...string) {
		t.Helper()
		r := pfxSend(t, port, req)
		if !strings.HasPrefix(r, prefix) {
			t.Errorf("%q: %q", req, r)
		}
		for _, a := range also {
			if !strings.Contains(r, a) {
				t.Errorf("%q: want %q in %q", req, a, r)
			}
		}
	}
	check("POST http://pay.example/v1/charges?dry=1 HTTP/1.1\r\nHost: pay.example\r\nContent-Length: 2\r\n\r\n{}",
		"HTTP/1.1 201 Created\r\n", "Content-Type: application/json\r\n")
	if r := pfxSend(t, port, "POST http://pay.example/v1/charges?dry=1 HTTP/1.1\r\nHost: pay.example\r\nContent-Length: 2\r\n\r\n{}"); !strings.HasSuffix(r, `{"id":"ch_123","ok":true}`) {
		t.Error(r)
	}
	check("POST /hooks/ok HTTP/1.1\r\nHost: localhost\r\nContent-Length: 0\r\n\r\n", "HTTP/1.1 202 Accepted\r\n")
	if r := pfxSend(t, port, "POST /hooks/ok HTTP/1.1\r\nHost: localhost\r\nContent-Length: 0\r\n\r\n"); !strings.HasSuffix(r, "accepted") {
		t.Error(r)
	}
	check("POST /hooks/v2/fail HTTP/1.1\r\nHost: localhost\r\nContent-Length: 0\r\n\r\n", "HTTP/1.1 500 Internal Server Error\r\n", "Content-Length: 0\r\n")
	if r := pfxSend(t, port, "GET /hooks/v2/fail HTTP/1.1\r\nHost: localhost\r\n\r\n"); !strings.HasPrefix(r, "HTTP/1.1 200 OK\r\n") || !strings.HasSuffix(r, "{}") {
		t.Error(r)
	}
	if r := pfxSend(t, port, "GET /token HTTP/1.1\r\nHost: localhost\r\n\r\n"); !strings.HasPrefix(r, "HTTP/1.1 200 OK\r\n") || !strings.HasSuffix(r, `{"token":"abc"}`) {
		t.Error(r)
	}
	for _, bad := range []string{"no-equals", "POST relative=200", "POST /x=103", "POST /x=999", "POST /x=200 @fixtures/missing.json"} {
		if _, err := ParseResponseRule(bad, dir); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func pfxRule(t *testing.T, spec string) ResponseRule {
	t.Helper()
	r, err := ParseResponseRule(spec, ".")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestParityHTTPEffectResponsesFollowRFCMatchingAndBodyRules(t *testing.T) {
	q := pfxRule(t, `GET /items?mode=full=201 {"ok":true}`)
	if q.Method != "GET" || q.Path != "/items?mode=full" || q.Status != 201 || q.Body != `{"ok":true}` {
		t.Fatalf("%+v", q)
	}
	if !q.matches("GET", "/items?mode=full") || q.matches("GET", "/items?mode=short") {
		t.Error("query")
	}
	upper, lower := pfxRule(t, "POST /x=201"), pfxRule(t, "post /x=410")
	if !upper.matches("POST", "/x") || upper.matches("post", "/x") || !lower.matches("post", "/x") || lower.matches("POST", "/x") {
		t.Error("method case")
	}
	if m := pfxRule(t, "M-SEARCH /devices=201 ok"); m.Method != "M-SEARCH" || !m.matches("M-SEARCH", "/devices") {
		t.Errorf("%+v", m)
	}
	if star := pfxRule(t, "GET /a*b=201"); !star.matches("GET", "/axb") || !star.matches("GET", "/a*xb") {
		t.Error("star")
	}
	if absQ := pfxRule(t, "GET /?next/*=201"); !absQ.matches("GET", "/?next/foo") || !absQ.matches("GET", "http://example.test?next/foo") {
		t.Error("absolute with query")
	}
	for spec, prefix := range map[string]string{"GET /x=204": "HTTP/1.1 204 No Content\r\n", "GET /x=304 stale": "HTTP/1.1 304 Not Modified\r\n", "GET /x=205 reset": "HTTP/1.1 205 "} {
		r := pfxRule(t, spec)
		got := string(r.response("GET"))
		if !strings.HasPrefix(got, prefix) || strings.Contains(got, "Content-Length") || !strings.HasSuffix(got, "\r\n\r\n") {
			t.Errorf("%s: %q", spec, got)
		}
	}
	for _, spec := range []string{"HEAD /x=200 sample", "HEAD /x=200"} {
		r := pfxRule(t, spec)
		got := string(r.response("HEAD"))
		if strings.Contains(got, "Content-Length") || !strings.HasSuffix(got, "\r\n\r\n") {
			t.Errorf("%s: %q", spec, got)
		}
	}
	nl := pfxRule(t, "GET /x=200 ready\n")
	if nl.Body != "ready\n" || !nl.matches("GET", "HTTP://example.test/x") || !nl.matches("GET", "HTTPS://example.test/x") || nl.matches("GET", "/aaaaaé") {
		t.Errorf("%+v", nl)
	}
	bad := &Config{HTTP: true, HTTPResponses: []ResponseRule{{Method: "GET", Path: "/x", Status: 103}}}
	if s, err := Start(bad); err == nil {
		s.Close()
		t.Error("a saved 103 started")
	}
}

// mod merge_tests

func TestParityASecondRecordWithOneFlagKeepsTheSavedEffects(t *testing.T) {
	saved := pfxConfig(t, []string{"http"}, []string{"HOOK=http-url"}, "", "")
	given := pfxConfig(t, nil, nil, "", "echo x")
	m := Merge(saved, given)
	if !m.HTTP || m.Env["HOOK"] != "http-url" || m.DBDump == nil || *m.DBDump != "echo x" {
		t.Fatalf("%+v", m)
	}
}

func TestParityAGivenKindListReplacesTheSavedKinds(t *testing.T) {
	m := Merge(pfxConfig(t, []string{"http", "smtp"}, nil, "", ""), pfxConfig(t, []string{"smtp"}, nil, "", ""))
	if m.HTTP || !m.SMTP {
		t.Fatalf("%+v", m)
	}
}

func TestParityAnEnvironmentOnlyUpdateKeepsBothSinksAndTheMailMode(t *testing.T) {
	saved := pfxConfig(t, []string{"http", "smtp-raw"}, nil, "", "")
	saved.Env = map[string]string{"MAIL": "smtp-host"}
	m := Merge(saved, pfxConfig(t, nil, []string{"HOOK=http-url"}, "", ""))
	if !m.HTTP || !m.SMTP || m.SMTPParts || len(m.Env) != 2 || m.Env["HOOK"] != "http-url" {
		t.Fatalf("%+v", m)
	}
}

func TestParityEffectResponsesReplaceTheSavedRulesAndSurviveOtherFlags(t *testing.T) {
	saved, err := FromArgs([]string{"http"}, nil, []string{"GET /a=404"}, ".", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if kept := Merge(saved, pfxConfig(t, nil, []string{"HOOK=http-url"}, "", "")); !reflect.DeepEqual(kept.HTTPResponses, saved.HTTPResponses) {
		t.Fatalf("%+v", kept)
	}
	given, err := FromArgs(nil, nil, []string{"POST /b=500"}, ".", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if r := Merge(saved, given); len(r.HTTPResponses) != 1 || r.HTTPResponses[0].Path != "/b" {
		t.Fatalf("%+v", r)
	}
}

func TestParityAnEnvironmentUpdateTurnsOnTheSinkItNeeds(t *testing.T) {
	m := Merge(pfxConfig(t, []string{"http"}, nil, "", ""), pfxConfig(t, nil, []string{"MAIL=smtp-host"}, "", ""))
	if !m.HTTP || !m.SMTP || !m.SMTPParts {
		t.Fatalf("%+v", m)
	}
}

func TestParityAnEffectEnvReplacesOneVariableAndKeepsTheOthers(t *testing.T) {
	saved := pfxConfig(t, []string{"http"}, []string{"HOOK=http-url", "MAIL=smtp-host"}, "", "")
	m := Merge(saved, pfxConfig(t, nil, []string{"HOOK=http-url"}, "", ""))
	if len(m.Env) != 2 || !m.HTTP || !m.SMTP {
		t.Fatalf("%+v", m)
	}
}

func TestParityNothingGivenKeepsEverythingSaved(t *testing.T) {
	saved := pfxConfig(t, []string{"http"}, nil, "rm x", "echo y")
	m := Merge(saved, nil)
	if !m.HTTP || m.DBReset == nil || *m.DBReset != "rm x" || m.DBDump == nil || *m.DBDump != "echo y" {
		t.Fatalf("%+v", m)
	}
	if Merge(nil, nil) != nil {
		t.Error("nil, nil")
	}
}

func TestParityStripHTTPSchemeDropsHTTPOrHTTPSInAnyCase(t *testing.T) {
	for in, want := range map[string]string{"http://host/a": "host/a", "https://host": "host", "HTTPS://Host/x": "Host/x", "Http://h": "h"} {
		if got, ok := stripScheme(in); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"ftp://host", "/a", "http:/"} {
		if got, ok := stripScheme(in); ok {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestParityRequestPathIsThePathAndQueryOfATarget(t *testing.T) {
	for in, want := range map[string]string{"http://host/a?b": "/a?b", "http://host?x": "/?x", "http://host": "/", "HTTPS://host/p": "/p", "?x": "/?x", "/a": "/a"} {
		if got := requestPath(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestParityGlobMatchStarMatchesAnyRunAndTheRestMatchesItself(t *testing.T) {
	for _, c := range [][2]string{{"/api/*", "/api/users"}, {"/api/*", "/api/"}, {"*", ""}, {"/a/*/b/*", "/a/x/b/y/z"}, {"*.json", "data.json"}, {"/exact", "/exact"}} {
		if !globMatch(c[0], c[1]) {
			t.Errorf("%q should match %q", c[0], c[1])
		}
	}
	for _, c := range [][2]string{{"/exact", "/exact/more"}, {"/api/*/b", "/api/x/c"}, {"/a", ""}} {
		if globMatch(c[0], c[1]) {
			t.Errorf("%q should not match %q", c[0], c[1])
		}
	}
}
