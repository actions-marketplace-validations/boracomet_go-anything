package effects

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// rust-anything's effects.rs tests of the sink's framing: what is over a limit or broken is
// answered with 431, 413 or 400, and never recorded as a request that arrived.

func httpSink(t *testing.T) (*Sinks, string) {
	t.Helper()
	config, err := FromArgs([]string{"http"}, []string{"HOOK=http-url"}, nil, ".", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := Start(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	for _, kv := range s.Env() {
		if v, ok := strings.CutPrefix(kv, "HOOK=http://"); ok {
			return s, v
		}
	}
	t.Fatal("no HOOK")
	return nil, ""
}

// sendRaw writes the bytes, says that nothing follows, and returns the status line.
func sendRaw(t *testing.T, addr, request string) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	io.WriteString(c, request) // the sink may answer before it has read all of it
	c.(*net.TCPConn).CloseWrite()
	reply, _ := io.ReadAll(c)
	line, _, _ := strings.Cut(string(reply), "\r\n")
	return line
}

func takenIs(t *testing.T, s *Sinks, what, want string) {
	t.Helper()
	if got := string(s.Take(".", ".")); got != want {
		t.Errorf("%s: recorded %.200q, want %.200q", what, got, want)
	}
}

const sinkPost = "POST http://sink/x HTTP/1.1\r\nHost: sink\r\n"

func TestAHeadOverTheLimitIsRefusedInsteadOfBuffered(t *testing.T) {
	s, addr := httpSink(t)
	fields := strings.Repeat("X: y\r\n", maxHead/6+20)
	for what, request := range map[string]string{
		"a request line that never ends": "GET http://sink/" + strings.Repeat("a", maxHead+1024),
		"a header line that never ends":  "GET http://sink/x HTTP/1.1\r\nX-Long: " + strings.Repeat("a", maxHead+1024),
		"many short headers":             "GET http://sink/x HTTP/1.1\r\n" + fields + "\r\n",
	} {
		if got := sendRaw(t, addr, request); got != "HTTP/1.1 "+headTooLarge {
			t.Errorf("%s: %q", what, got)
		}
		takenIs(t, s, what, "")
	}
	// One just inside the limit is read, and the sink still serves the next client.
	inside := "GET http://sink/ok HTTP/1.1\r\n"
	inside += strings.Repeat("X: y\r\n", (maxHead-len(inside)-2)/6) + "\r\n"
	if got := sendRaw(t, addr, inside); got != "HTTP/1.1 200 OK" {
		t.Errorf("inside the limit: %q", got)
	}
	takenIs(t, s, "inside the limit", "http GET http://sink/ok\n")
}

func TestABodyWithBrokenFramingIsRefusedAndNotRecorded(t *testing.T) {
	s, addr := httpSink(t)
	chunked := sinkPost + "Transfer-Encoding: chunked\r\n\r\n"
	for what, request := range map[string]string{
		"a size line that never ends":           chunked + "5;" + strings.Repeat("a", maxHead+1024),
		"trailers over the limit":               chunked + "0\r\n" + strings.Repeat("X: y\r\n", maxHead/6+50) + "\r\n",
		"a trailer section that does not end":   chunked + "0\r\nX",
		"no empty line after the last chunk":    chunked + "1\r\na\r\n0\r\n",
		"a size that is not a number":           chunked + "zz\r\n",
		"an empty size":                         chunked + "\r\n",
		"a signed size":                         chunked + "+0\r\n",
		"a form feed after the size":            chunked + "4\f;ext=1\r\nabcd\r\n0\r\n\r\n",
		"data that does not end with CRLF":      chunked + "1\r\naXX0\r\n\r\n",
		"data shorter than its size":            chunked + "5\r\nab",
		"a chunk over the body limit":           chunked + "1000001\r\n",
		"a second chunk of 2^63-1 bytes":        chunked + "1\r\na\r\n7fffffffffffffff\r\n", // this was a panic
		"a size that does not fit":              chunked + "fffffffffffffffff\r\n",
		"a content-length that is not a number": sinkPost + "Content-Length: 1x\r\n\r\na",
		"a signed content-length":               sinkPost + "Content-Length: +1\r\n\r\na",
		"a body shorter than its length":        sinkPost + "Content-Length: 5\r\n\r\nab",
	} {
		if got := sendRaw(t, addr, request); got != "HTTP/1.1 "+badRequest {
			t.Errorf("%s: %q", what, got)
		}
		takenIs(t, s, what, "")
	}
	if got := sendRaw(t, addr, sinkPost+"Content-Length: 16777217\r\n\r\n"); got != "HTTP/1.1 "+bodyTooLarge {
		t.Errorf("a length over the body limit: %q", got)
	}
	takenIs(t, s, "a length over the body limit", "")
}

func TestABodyWithinTheLimitsIsRecordedWhole(t *testing.T) {
	s, addr := httpSink(t)
	chunked := sinkPost + "Transfer-Encoding: chunked\r\n\r\n"
	const many = 40_000
	for what, c := range map[string][2]string{
		"trailers":                       {chunked + "0\r\nX-Trailer: v\r\n\r\n", ""},
		"a trailer that is not UTF-8":    {chunked + "1\r\na\r\n0\r\nX-Note: \xe9\r\n\r\n", "\na\n"},
		"an extension":                   {chunked + "4 \t;ext=1\r\nabcd\r\n0\r\n\r\n", "\nabcd\n"},
		"many small chunks":              {chunked + strings.Repeat("1\r\na\r\n", many) + "0\r\n\r\n", "\n" + strings.Repeat("a", many) + "\n"},
		"a chunk of the whole limit":     {chunked + "1000000\r\n" + strings.Repeat("a", maxBody) + "\r\n0\r\n\r\n", "\n" + strings.Repeat("a", maxBody) + "\n"},
		"a content-length and more data": {sinkPost + "Content-Length: 2\r\n\r\nabc", "\nab\n"},
	} {
		if got := sendRaw(t, addr, c[0]); got != "HTTP/1.1 200 OK" {
			t.Errorf("%s: %q", what, got)
		}
		takenIs(t, s, what, "http POST http://sink/x\n"+c[1])
	}
}
