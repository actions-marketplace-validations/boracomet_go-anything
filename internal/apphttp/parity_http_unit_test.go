package apphttp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/effects"
)

// rust-anything's unit tests in src/http.rs that apphttp_test.go does not port yet. The
// reference reads responses with a parser of its own; go-anything reads them with net/http, so
// the tests about response framing send the reference's raw bytes from a real socket to `send`.

// phttpRaw serves one connection: it reads the request head, writes raw and closes (or, with
// hang, keeps the connection open until the test ends).
func phttpRaw(t *testing.T, raw string, hang bool) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() { close(done); l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		for {
			line, err := r.ReadString('\n')
			if err != nil || line == "\r\n" {
				break
			}
		}
		c.Write([]byte(raw))
		if hang {
			<-done
		}
	}()
	return l.Addr().String()
}

func phttpGet(addr string, timeout time.Duration) (*resp, error) {
	return send(addr, &Req{Method: "GET", Path: "/"}, timeout)
}

func TestParityReplayReadsExactlyTheTextFieldsTheSharedListNames(t *testing.T) {
	// The fields `load_spec` reads beside the `.toml`, and whether `binary` applies to each:
	// obligations/standing's `httpTextFields`, which the wildcard sweep walks.
	fields := []struct {
		field         string
		binaryApplies bool
	}{{"body", true}, {effects.Ext, false}}
	dir := t.TempDir()
	toml := filepath.Join(dir, "a.toml")
	os.WriteFile(toml, []byte("[request]\nmethod = \"GET\"\npath = \"/a\"\n[response]\nstatus = 200\nbinary = true\n"), 0o644)
	// Without an expected file nothing is read; a file with another name is not a field.
	os.WriteFile(filepath.Join(dir, "a.other"), []byte("x"), 0o644)
	s, err := loadSpec(dir, toml)
	if err != nil {
		t.Fatal(err)
	}
	if s.hasBody || s.body != nil || s.effects != nil {
		t.Fatalf("%+v", s)
	}
	for _, f := range fields {
		want := "<" + f.field + ">"
		os.WriteFile(filepath.Join(dir, "a."+f.field), []byte(want), 0o644)
		s, err := loadSpec(dir, toml)
		if err != nil {
			t.Fatal(err)
		}
		var read []byte
		switch f.field {
		case "body":
			read = s.body
		case effects.Ext:
			read = s.effects
		}
		if string(read) != want {
			t.Errorf("%s: %q", f.field, read)
		}
		if f.binaryApplies != (f.field == "body") {
			t.Errorf("%s: binary applies %v", f.field, f.binaryApplies)
		}
	}
	s, _ = loadSpec(dir, toml)
	if !s.binary || !s.hasBody || s.effects == nil {
		t.Errorf("%+v", s)
	}
}

func TestParityAReadyTimeoutDefaultsToAMinuteAndLeavesNoKeyOnceReset(t *testing.T) {
	old, err := loadConfig(json.RawMessage(`{"port":8080}`))
	if err != nil {
		t.Fatal(err)
	}
	if old.ready() != defaultReady || defaultReady != 60*time.Second {
		t.Errorf("%v", old.ready())
	}
	five, zero := uint64(5), uint64(0)
	old.merge(app.RecordOptions{ReadySecs: &five})
	if old.ready() != 5*time.Second {
		t.Errorf("%v", old.ready())
	}
	old.merge(app.RecordOptions{ReadySecs: &zero})
	data, _ := json.Marshal(old)
	if strings.Contains(string(data), "ready") {
		t.Errorf("%s", data)
	}
}

func TestParityCurlDataAndBinaryFileInputsMatchCurlFileSemantics(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "body.txt"), []byte("one\r\ntwo\x00\nthree"), 0o644)
	body := func(flag string) string {
		r, ok := parseCurl("curl "+flag+" @body.txt http://localhost/upper", root, root)
		if !ok || r.Body == nil {
			t.Fatalf("%s: %+v", flag, r)
		}
		return *r.Body
	}
	if got := body("--data"); got != "onetwothree" {
		t.Errorf("%q", got)
	}
	if got := body("--data-binary"); got != "one\r\ntwo\x00\nthree" {
		t.Errorf("%q", got)
	}
}

func TestParityInformationalResponsesDoNotReplaceTheFinalResponse(t *testing.T) {
	addr := phttpRaw(t, "HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 103 Early Hints\r\nLink: </app.js>\r\n\r\nHTTP/1.1 201 Created\r\nContent-Length: 2\r\n\r\nok", false)
	r, err := phttpGet(addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if r.status != 201 || string(r.body) != "ok" {
		t.Errorf("%d %q", r.status, r.body)
	}
	if _, ok := r.headers["link"]; ok {
		t.Errorf("%v", r.headers)
	}
	switching := phttpRaw(t, "HTTP/1.1 101 Switching Protocols\r\n\r\n", false)
	if r, err := phttpGet(switching, 5*time.Second); err != nil || r.status != 101 {
		t.Errorf("%+v %v", r, err)
	}
}

func TestParityResponsesParseWithLengthChunksOrClose(t *testing.T) {
	fixed, err := phttpGet(phttpRaw(t, "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: 5\r\n\r\nhelloEXTRA", false), 5*time.Second)
	if err != nil || fixed.status != 200 || string(fixed.body) != "hello" || fixed.headers["content-type"] != "text/plain" {
		t.Errorf("%+v %v", fixed, err)
	}
	chunked, err := phttpGet(phttpRaw(t, "HTTP/1.1 404 Not Found\r\nTransfer-Encoding: chunked\r\n\r\n4\r\nnot \r\n5;x=y\r\nfound\r\n0\r\n\r\n", false), 5*time.Second)
	if err != nil || chunked.status != 404 || string(chunked.body) != "not found" {
		t.Errorf("%+v %v", chunked, err)
	}
	closed, err := phttpGet(phttpRaw(t, "HTTP/1.0 500 Oops\r\n\r\nbye", false), 5*time.Second)
	if err != nil || string(closed.body) != "bye" {
		t.Errorf("%+v %v", closed, err)
	}
}

func TestParityMalformedHTTPChunksAreErrors(t *testing.T) {
	head := "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n"
	for _, bad := range []string{
		"1\r\naXX0\r\n\r\n",
		fmt.Sprintf("%x\r\n", ^uint64(0)),
		"1\r\na\r\n0\r\n",
	} {
		if r, err := phttpGet(phttpRaw(t, head+bad, false), 5*time.Second); err == nil {
			t.Errorf("%q: %+v", bad, r)
		}
	}
	trailers, err := phttpGet(phttpRaw(t, head+"1\r\na\r\n0\r\nX-Trailer: present\r\n\r\n", false), 5*time.Second)
	if err != nil || string(trailers.body) != "a" {
		t.Errorf("%+v %v", trailers, err)
	}
}

func TestParityFixedBodyRejectsMalformedLengths(t *testing.T) {
	response := func(lengths string) (*resp, error) {
		return phttpGet(phttpRaw(t, "HTTP/1.1 200 OK\r\n"+lengths+"\r\n\r\nabc trailing", false), 5*time.Second)
	}
	for _, bad := range []string{"Content-Length: invalid", "Content-Length: 3\r\nContent-Length: 4"} {
		if r, err := response(bad); err == nil {
			t.Errorf("%q: %+v", bad, r)
		}
	}
	if r, err := response("Content-Length: 3\r\nContent-Length: 3"); err != nil || string(r.body) != "abc" {
		t.Errorf("%+v %v", r, err)
	}
	// The reference also accepts `3` and `03` as one length. net/http compares the values as
	// written and refuses the response: a known difference, kept (see the parity table).
	if r, err := response("Content-Length: 3\r\nContent-Length: 03"); err == nil {
		t.Errorf("net/http now accepts equal lengths written differently: %+v", r)
	}
}

func TestParityAnInterruptedCloseDelimitedBodyIsAnError(t *testing.T) {
	// The body runs until the connection closes, and the read stops (here at the timeout)
	// before it does: no response, not the part that arrived.
	addr := phttpRaw(t, "HTTP/1.0 200 OK\r\n\r\npartial", true)
	if r, err := phttpGet(addr, 500*time.Millisecond); err == nil {
		t.Errorf("%+v", r)
	}
}

func TestParityParseCurlSupportsBinaryFilesAndMultipartForms(t *testing.T) {
	root := t.TempDir()
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0xff}
	os.WriteFile(filepath.Join(root, "photo.png"), png, 0o644)
	os.WriteFile(filepath.Join(root, "note.txt"), []byte("hello form"), 0o644)
	body := func(r *Req) []byte {
		t.Helper()
		b, has, err := r.bodyBytes()
		if err != nil || !has {
			t.Fatalf("%+v %v", r, err)
		}
		return b
	}
	contains := func(raw []byte, want string) {
		t.Helper()
		if !bytes.Contains(raw, []byte(want)) {
			t.Errorf("%q not in %q", want, raw)
		}
	}

	bin, ok := parseCurl("curl --data-binary @photo.png -H 'Content-Type: image/png' http://localhost:8080/upload", root, root)
	if !ok || bin.Method != "POST" || bin.Body != nil || bin.BodyBase64 == nil || !bytes.Equal(body(bin), png) {
		t.Fatalf("%+v", bin)
	}

	multi, ok := parseCurl("curl -F title=avatar -F 'file=@photo.png;type=image/png;filename=pic.png' -F 'note=<note.txt' http://localhost:8080/multipart", root, root)
	if !ok || multi.Method != "POST" || !strings.HasPrefix(multi.Headers["Content-Type"], "multipart/form-data; boundary=") {
		t.Fatalf("%+v", multi)
	}
	raw := body(multi)
	contains(raw, "name=\"title\"\r\n\r\navatar\r\n")
	contains(raw, "name=\"file\"; filename=\"pic.png\"\r\nContent-Type: image/png\r\n\r\n")
	contains(raw, string(png))
	contains(raw, "name=\"note\"\r\n\r\nhello form\r\n")

	// Quoted values and file names holding `;`, and --form-string kept as written.
	os.WriteFile(filepath.Join(root, "photo;final.png"), png, 0o644)
	quoted, ok := parseCurl(`curl -H 'Content-Type: multipart/mixed; charset=utf-8' -F 'colors="red; green; blue";type=text/plain' -F 'file=@"photo;final.png"' --form-string 'raw="a; b"' http://localhost:8080/quoted`, root, root)
	if !ok || !strings.HasPrefix(quoted.Headers["Content-Type"], "multipart/mixed; charset=utf-8; boundary=") {
		t.Fatalf("%+v", quoted)
	}
	qraw := body(quoted)
	contains(qraw, "name=\"colors\"\r\nContent-Type: text/plain\r\n\r\nred; green; blue\r\n")
	contains(qraw, "name=\"file\"; filename=\"photo;final.png\"\r\nContent-Type: image/png\r\n\r\n")
	contains(qraw, "name=\"raw\"\r\n\r\n\"a; b\"\r\n")

	// A `Content-Type: multipart/form-data` the line gives still gets the generated boundary.
	given, ok := parseCurl("curl -H 'Content-Type: multipart/form-data' -F a=1 http://localhost:8080/m", root, root)
	if !ok || !strings.HasPrefix(given.Headers["Content-Type"], "multipart/form-data; boundary=") {
		t.Errorf("%+v", given)
	}
	// -d with -F is refused, as curl does.
	if r, ok := parseCurl("curl -d a=1 -F b=2 http://localhost:8080/mix", root, root); ok {
		t.Errorf("%+v", r)
	}
}

func TestParityBinaryRequestBodiesRoundTripThroughInputsAndTOML(t *testing.T) {
	root := t.TempDir()
	data := []byte{0x00, 0xff, 0x80, 0xfe, 'A', 'B'}
	b64 := encodeBase64(data)
	os.WriteFile(filepath.Join(root, "blob.bin"), data, 0o644)
	os.WriteFile(filepath.Join(root, "inputs.jsonl"), []byte(
		`{"name":"b64","method":"POST","path":"/raw","body_base64":"`+b64+`"}`+"\n"+
			`{"name":"file","method":"POST","path":"/raw","body_file":"blob.bin"}`+"\n"), 0o644)
	inputs, err := readInputs(filepath.Join(root, "inputs.jsonl"), root)
	if err != nil || len(inputs) != 2 {
		t.Fatalf("%+v %v", inputs, err)
	}
	bodyOf := func(r *Req) []byte {
		t.Helper()
		b, _, err := r.bodyBytes()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, in := range inputs {
		if !bytes.Equal(bodyOf(in.req), data) {
			t.Errorf("%s: %+v", in.name, in.req)
		}
	}

	dir := filepath.Join(root, "http")
	os.MkdirAll(dir, 0o755)
	if err := writeCase(dir, "b64", inputs[0].req, 200, nil, nil, []byte("ok"), false); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSpec(dir, filepath.Join(dir, "b64.toml"))
	if err != nil || !bytes.Equal(bodyOf(loaded.req), data) {
		t.Fatalf("%+v %v", loaded, err)
	}
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte(text), 0o644)
		return p
	}
	os.WriteFile(filepath.Join(dir, "payload.bin"), data, 0o644)
	fromFile, err := loadSpec(dir, write("from-file.toml", "[request]\nmethod = \"POST\"\npath = \"/raw\"\nbody_file = \"payload.bin\"\n\n[response]\nstatus = 200\n"))
	if err != nil || !bytes.Equal(bodyOf(fromFile.req), data) {
		t.Fatalf("%+v %v", fromFile, err)
	}
	refused := func(name, text string) {
		t.Helper()
		if s, err := loadSpec(dir, write(name, text)); err == nil {
			t.Errorf("%s was read: %+v", name, s.req)
		}
	}
	refused("escape.toml", "[request]\nmethod = \"POST\"\npath = \"/raw\"\nbody_file = \"../blob.bin\"\n\n[response]\nstatus = 200\n")
	if runtime.GOOS != "windows" {
		os.Symlink(filepath.Join(root, "blob.bin"), filepath.Join(dir, "link.bin"))
		refused("symlink-escape.toml", "[request]\nmethod = \"POST\"\npath = \"/raw\"\nbody_file = \"link.bin\"\n\n[response]\nstatus = 200\n")
	}
	if _, err := decodeBase64("not!valid!b64!"); err == nil {
		t.Error("invalid base64 was read")
	}

	if got := withMultipartBoundary(`multipart/form-data; profile="a;b"; boundary=old`, "new"); got != `multipart/form-data; profile="a;b"; boundary=new` {
		t.Errorf("%s", got)
	}
	for _, line := range []string{
		`curl -F 'submit=OK;headers="X-Submit-Type: OK"' http://localhost:8080/h`,
		`curl -F 'note=hello;type=text/plain;encoder=base64' http://localhost:8080/h`,
	} {
		if r, ok := parseCurl(line, root, root); ok {
			t.Errorf("%s: %+v", line, r)
		}
	}
	typed, ok := parseCurl(`curl -F 'note=hello;type=text/plain;charset=UTF-8' http://localhost:8080/typed`, root, root)
	if !ok || !bytes.Contains(bodyOf(typed), []byte("name=\"note\"\r\nContent-Type: text/plain;charset=UTF-8\r\n\r\nhello\r\n")) {
		t.Errorf("%+v", typed)
	}
	refused("bad-type.toml", "[request]\nmethod = \"POST\"\npath = \"/raw\"\nbody = \"fallback\"\nbody_base64 = 42\n\n[response]\nstatus = 200\n")
	refused("bad-file-type.toml", "[request]\nmethod = \"POST\"\npath = \"/raw\"\nbody_file = 42\n\n[response]\nstatus = 200\n")
	os.MkdirAll(filepath.Join(dir, "subdir"), 0o755)
	refused("dir-body.toml", "[request]\nmethod = \"POST\"\npath = \"/raw\"\nbody_file = \"subdir\"\n\n[response]\nstatus = 200\n")
}

func TestParityStartEphemeralRetriesWhenAnAutoPickedPortIsSnatched(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	l := launch{ready: time.Second}
	repo := t.TempDir()
	// A fixed port that is busy fails at once.
	var inUse portInUse
	if _, err := start(nil, l, repo, port); !errors.As(err, &inUse) {
		t.Fatalf("%v", err)
	}
	// A picked port that is busy is picked again; the next is 0, which nothing can listen on,
	// so the empty command fails past the busy-port check.
	picks := 0
	_, err = startPicking(nil, l, repo, func() (int, error) {
		picks++
		if picks == 1 {
			return port, nil
		}
		return 0, nil
	})
	if err == nil || errors.As(err, &inUse) || !strings.Contains(err.Error(), "empty command") {
		t.Fatalf("%v", err)
	}
	if picks != 2 {
		t.Errorf("%d picks", picks)
	}
}

func TestParityAServerThatDoesNotListenInTimeIsStoppedWithItsChildren(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix process groups")
	}
	if _, err := exec.LookPath("ps"); err != nil {
		t.Skip("ps is not installed")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	command := []string{"sh", "-c", fmt.Sprintf("sleep 30 & echo $! > '%s'; wait", pidFile)}
	_, err := start(command, launch{ready: time.Second}, dir, 0)
	data, _ := os.ReadFile(pidFile)
	pid := strings.TrimSpace(string(data))
	out, _ := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
	stat := strings.TrimSpace(string(out))
	if stat != "" && !strings.HasPrefix(stat, "Z") {
		exec.Command("kill", "-9", pid).Run()
	}
	if err == nil || !strings.Contains(err.Error(), "did not listen") {
		t.Fatalf("%v", err)
	}
	if pid == "" {
		t.Fatal("the server's child never started")
	}
	if stat != "" && !strings.HasPrefix(stat, "Z") {
		t.Errorf("the server's child %s outlived the failed start (%s)", pid, stat)
	}
}

func TestParityAStreamingAnswerEndsAtTheTimeoutForTheWholeExchange(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		head := make([]byte, 1024)
		c.Read(head)
		c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n"))
		for begun := time.Now(); time.Since(begun) < 20*time.Second; time.Sleep(50 * time.Millisecond) {
			if _, err := c.Write([]byte("6\r\nping\n\n\r\n")); err != nil {
				return
			}
		}
	}()
	begun := time.Now()
	_, err = send(l.Addr().String(), &Req{Method: "GET", Path: "/events"}, 500*time.Millisecond)
	if err == nil {
		t.Error("an endless answer is no answer")
	}
	if took := time.Since(begun); took >= 5*time.Second {
		t.Errorf("took %v", took)
	}
}

func TestParityInferMimeReadsTheExtensionInAnyCase(t *testing.T) {
	for in, want := range map[string]string{
		"a.JPG": "image/jpeg", "dir/photo.Png": "image/png", "notes.csv": "text/plain",
		"README": "application/octet-stream", "archive.xyz": "application/octet-stream",
	} {
		if got := inferMime(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestParityEscapeParamDropsLineBreaksAndEscapesQuotesAndBackslashes(t *testing.T) {
	for in, want := range map[string]string{`a "b" c\d`: `a \"b\" c\\d`, "line1\r\nline2\n": "line1line2", "plain.txt": "plain.txt"} {
		if got := escapeParam(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestParitySplitFormSegmentsSplitsOutsideQuotes(t *testing.T) {
	for in, want := range map[string][]string{
		`form-data; name="a;b"; filename="x.txt"`: {"form-data", ` name="a;b"`, ` filename="x.txt"`},
		`name="a\";b"; x`:                         {`name="a\";b"`, " x"},
		"text/plain; charset=utf-8":               {"text/plain", " charset=utf-8"},
		`a; name="open;b`:                         {"a", ` name="open;b`},
		"":                                        {""},
	} {
		if got := splitFormSegments(in); !slices.Equal(got, want) {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestParityUnquoteFormValueUnescapesAWholeQuotedValue(t *testing.T) {
	for in, want := range map[string]string{`"a\"b"`: `a"b`, `"a\b"`: `a\b`, `"a\nb"`: `a\nb`, "x.txt": "x.txt"} {
		if got := unquoteFormValue(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	for _, kept := range []string{`"abc`, `"a"b`, `"a\`} {
		if got := unquoteFormValue(kept); got != kept {
			t.Errorf("%q: %q", kept, got)
		}
	}
}

func TestAPathThatStartsWithTwoSlashesIsSentAsAPathNotAsAnAbsoluteURL(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	lines := make(chan string, 4)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			head := make([]byte, 1024)
			n, _ := c.Read(head)
			line, _, _ := strings.Cut(string(head[:n]), "\r\n")
			lines <- line
			c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
			c.Close()
		}
	}()
	for _, path := range []string{"//%C4%B0stanbul", "//employees?x=1", "/a//b"} {
		if _, err := send(l.Addr().String(), &Req{Method: "GET", Path: path}, 2*time.Second); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if got := <-lines; got != "GET "+path+" HTTP/1.1" {
			t.Errorf("%s: sent %q", path, got)
		}
	}
	if _, err := send(l.Addr().String(), &Req{Method: "GET", Path: "//İ"}, 2*time.Second); err == nil {
		t.Error("a // path that cannot be written as it is was sent as something else")
	}
}

// Two servers that start together must not be given the same port: one would fail to bind while its
// caller talks to the other. The system may choose a port again as soon as it is closed.
func TestAPortIsGivenToOneServerOnly(t *testing.T) {
	first, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	other, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	handedOut.Delete(other)
	choices := []int{first, first, other}
	got, err := unusedPort(func() (int, error) {
		port := choices[0]
		choices = choices[1:]
		return port, nil
	})
	if err != nil || got != other {
		t.Errorf("got port %d (%v), want %d: %d belongs to a server that is starting", got, err, other, first)
	}
	// With nothing else to give, a port given before is better than none.
	if again, err := unusedPort(func() (int, error) { return first, nil }); err != nil || again != first {
		t.Errorf("%d %v", again, err)
	}
}
