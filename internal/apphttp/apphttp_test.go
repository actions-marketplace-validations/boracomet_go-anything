package apphttp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
)

// rust-anything's unit tests in src/http.rs about curl lines, traps, percent coding and the
// server settings, ported.

func TestCurlLinesBecomeRequests(t *testing.T) {
	r, ok := parseCurl("curl -sS -X POST -H 'Content-Type: text/plain' -d 'hello world' http://localhost:8080/upper?x=1", ".", ".")
	if !ok || r.Method != "POST" || r.Path != "/upper?x=1" || r.Body == nil || *r.Body != "hello world" || r.Headers["Content-Type"] != "text/plain" {
		t.Fatalf("%+v", r)
	}
	if g, ok := parseCurl("curl 127.0.0.1:3000", ".", "."); !ok || g.Method != "GET" || g.Path != "/" {
		t.Errorf("%+v", g)
	}
	form, ok := parseCurl("curl -d a=1 http://[::1]:80/f", ".", ".")
	if !ok || form.Method != "POST" || form.Headers["Content-Type"] != "application/x-www-form-urlencoded" {
		t.Errorf("%+v", form)
	}
	if q, ok := parseCurl("curl 'http://localhost?x=y#section'", ".", "."); !ok || q.Path != "/?x=y" {
		t.Errorf("%+v", q)
	}
	if f, ok := parseCurl("curl 'http://[::1]:8080/path#section'", ".", "."); !ok || f.Path != "/path" {
		t.Errorf("%+v", f)
	}
	for _, line := range []string{
		"curl https://example.com/x",
		"curl ftp://localhost/file",
		"curl --unknown x http://localhost/",
		"curl http://localhost/ | jq .",
	} {
		if r, ok := parseCurl(line, ".", "."); ok {
			t.Errorf("%s: %+v", line, r)
		}
	}
}

func TestACurlExampleWrappedOverLinesIsOneRequest(t *testing.T) {
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "README.md"), []byte("```sh\ncurl -X POST http://localhost:8080/users \\\n  -H 'Content-Type: application/json' \\\n  -d '{\"name\":\"ada\"}'\n```\n"), 0o644)
	var reqs []*Req
	app.ScanExamples(repo, func(line, docDir string) {
		if r, ok := parseCurl(line, repo, docDir); ok {
			reqs = append(reqs, r)
		}
	})
	if len(reqs) != 1 || reqs[0].Method != "POST" || reqs[0].Path != "/users" || *reqs[0].Body != `{"name":"ada"}` || reqs[0].Headers["Content-Type"] != "application/json" {
		t.Fatalf("%+v", reqs)
	}
}

func TestTrapsChangePathSegmentsQueriesAndBodies(t *testing.T) {
	traps, dropped := traps([]*Req{{Method: "POST", Path: "/div/7/2?name=bob", Body: str(`{"a":1}`)}})
	if dropped != 0 {
		t.Error(dropped)
	}
	has := func(f func(*Req) bool) bool {
		for _, r := range traps {
			if f(r) {
				return true
			}
		}
		return false
	}
	for _, path := range []string{"/div/-7/2?name=bob", "/div/7/0?name=bob", "/div/7/2?name=%F0%9F%91%8D%F0%9F%8F%BD%20thumbs"} {
		if !has(func(r *Req) bool { return r.Path == path }) {
			t.Errorf("no trap %s", path)
		}
	}
	if has(func(r *Req) bool { return !strings.HasPrefix(r.Path, "/div/") && r.Path != unknownRoute }) {
		t.Error("a trap left the route")
	}
	if !has(func(r *Req) bool { return r.Body != nil && *r.Body == app.JSONTraps[0] }) {
		t.Error("no JSON body trap")
	}
	for in, want := range map[string]string{"a%20b%zz": "a b%zz", "%+1": "%+1", "%-1": "%-1", "%2b": "+", "%2B": "+", "%4": "%4"} {
		if got := percentDecode(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}

func TestTrapsSpreadAcrossAllEndpointsKeepTheUnknownRouteAndDeduplicate(t *testing.T) {
	var bases []*Req
	for i := range 40 {
		bases = append(bases, &Req{Method: "GET", Path: fmt.Sprintf("/ep%02d/7?name=bob", i)})
	}
	got, dropped := traps(bases)
	if len(got) != app.MaxTraps || dropped == 0 {
		t.Fatalf("%d traps, %d dropped", len(got), dropped)
	}
	keys := map[string]bool{}
	unknown := false
	for _, r := range got {
		keys[r.key()] = true
		unknown = unknown || (r.Method == "GET" && r.Path == unknownRoute)
	}
	if !unknown {
		t.Error("the unknown-route trap was dropped")
	}
	for i := range 40 {
		prefix := fmt.Sprintf("/ep%02d/", i)
		n := 0
		for _, r := range got {
			if strings.HasPrefix(r.Path, prefix) {
				n++
			}
		}
		if n < 7 {
			t.Errorf("%s got %d traps", prefix, n)
		}
	}
	if len(keys) != len(got) {
		t.Error("duplicate traps")
	}
	for _, b := range bases {
		if keys[b.key()] {
			t.Errorf("a trap repeats %s", b.Path)
		}
	}

	// Traps colliding across bases deduplicate before the cap, so nothing is dropped.
	var colliding []*Req
	for i := 1; i <= 40; i++ {
		colliding = append(colliding, &Req{Method: "GET", Path: fmt.Sprintf("/items/%d", i)})
	}
	colliding = append(colliding, &Req{Method: "GET", Path: "/tail/hello"})
	ct, cdropped := traps(colliding)
	tail, unknown := false, false
	ckeys := map[string]bool{}
	for _, r := range ct {
		ckeys[r.key()] = true
		tail = tail || strings.HasPrefix(r.Path, "/tail/")
		unknown = unknown || r.Path == unknownRoute
	}
	if cdropped != 0 || !tail || !unknown || len(ckeys) != len(ct) {
		t.Errorf("dropped %d, tail %v, unknown %v, %d/%d unique", cdropped, tail, unknown, len(ckeys), len(ct))
	}
}

func TestPercentEncodeKeepsUnreservedBytesAndEscapesTheRest(t *testing.T) {
	for in, want := range map[string]string{"aZ09-._~": "aZ09-._~", "a b/c": "a%20b%2Fc", "é": "%C3%A9", "": ""} {
		if got := percentEncode(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestReadyRequestNeedsAnUppercaseMethodAndAPathFromRoot(t *testing.T) {
	for _, good := range []string{"/health", "GET /health", "HEAD /", "POST /api/ready?x=1"} {
		if err := checkReadyRequest(good); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	for _, bad := range []string{"health", "get /health", "GET health", "GET  /health", " /health", "GET /health ", "GET /health extra", "GÉT /h"} {
		err := checkReadyRequest(bad)
		if want := fmt.Sprintf("--ready takes `METHOD /path`, e.g. `GET /health`, not `%s`", bad); err == nil || err.Error() != want {
			t.Errorf("%q: %v", bad, err)
		}
	}
	c := &Config{}
	if err := c.merge(app.RecordOptions{ReadyReq: "get /health"}); err == nil {
		t.Error("a lower-case method was saved")
	}
	if err := c.merge(app.RecordOptions{ReadyReq: "GET /health"}); err != nil || c.ReadyRequest == nil || *c.ReadyRequest != "GET /health" {
		t.Errorf("%v %+v", err, c)
	}
}

func TestAReadyTimeoutIsSavedKeptAndReset(t *testing.T) {
	c := &Config{}
	five, zero := uint64(5), uint64(0)
	c.merge(app.RecordOptions{ReadySecs: &five})
	if c.ReadySecs == nil || *c.ReadySecs != 5 {
		t.Fatalf("%+v", c)
	}
	c.merge(app.RecordOptions{})
	if c.ReadySecs == nil || *c.ReadySecs != 5 {
		t.Fatalf("not kept: %+v", c)
	}
	c.merge(app.RecordOptions{ReadySecs: &zero})
	if c.ReadySecs != nil {
		t.Fatalf("not reset: %+v", c)
	}
}

func TestMergeClearsSavedLists(t *testing.T) {
	port, pace, zero := 8080, uint64(25), uint64(0)
	c := &Config{}
	c.merge(app.RecordOptions{Port: &port, ServerArgs: []string{"a"}, Fresh: []string{"data"}, PaceMS: &pace})
	if c.Port == nil || len(c.Args) != 1 || len(c.Fresh) != 1 || c.PaceMS == nil {
		t.Fatalf("%+v", c)
	}
	c.merge(app.RecordOptions{})
	if c.Port == nil || len(c.Args) != 1 || len(c.Fresh) != 1 || c.PaceMS == nil {
		t.Fatalf("not kept: %+v", c)
	}
	noPort := 0
	c.merge(app.RecordOptions{Port: &noPort, NoArgs: true, Fresh: []string{}, PaceMS: &zero})
	if c.Port != nil || c.Args != nil || c.Fresh != nil || c.PaceMS != nil {
		t.Fatalf("not cleared: %+v", c)
	}
}

func TestACaseRoundTripsThroughItsFiles(t *testing.T) {
	dir := t.TempDir()
	b64 := encodeBase64([]byte{0, 1, 0xff})
	req := &Req{Method: "PUT", Path: "/x?y=1", Headers: map[string]string{"X-A": "1"}, BodyBase64: &b64}
	if err := writeCase(dir, "c", req, 418, map[string]string{"content-type": "text/plain"}, []string{"x-trace"}, []byte("short\n"), false); err != nil {
		t.Fatal(err)
	}
	s, err := loadSpec(dir, filepath.Join(dir, "c.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if s.req.Method != "PUT" || s.req.Path != "/x?y=1" || s.req.BodyBase64 == nil || *s.req.BodyBase64 != b64 || s.req.Headers["X-A"] != "1" {
		t.Errorf("%+v", s.req)
	}
	if s.status != 418 || s.headers["content-type"] != "text/plain" || len(s.optional) != 1 || string(s.body) != "short\n" {
		t.Errorf("%+v", s)
	}
	os.WriteFile(filepath.Join(dir, "d.toml"), []byte("[request]\npath = \"/\"\nbody = \"a\"\nbody_base64 = \"YQ==\"\n[response]\nstatus = 200\n"), 0o644)
	if _, err := loadSpec(dir, filepath.Join(dir, "d.toml")); err == nil || !strings.Contains(err.Error(), "at most one of body") {
		t.Error(err)
	}
	os.WriteFile(filepath.Join(dir, "e.toml"), []byte("[request]\npath = \"/\"\nbody_file = \"../secret\"\n[response]\nstatus = 200\n"), 0o644)
	if _, err := loadSpec(dir, filepath.Join(dir, "e.toml")); err == nil || !strings.Contains(err.Error(), "relative path under http/") {
		t.Error(err)
	}
}
