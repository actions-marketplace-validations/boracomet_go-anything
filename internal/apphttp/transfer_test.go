package apphttp

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// rust-anything #2761: a response whose Transfer-Encoding is anything but `chunked` is refused.
// net/http refuses it already, for `app record --http` and `app replay` (send) and for the
// proxies (ExchangeWith), so nothing is added here; this test keeps it so.
func TestAResponseInAnotherTransferCodingIsRefused(t *testing.T) {
	const body = "5\r\nhello\r\n0\r\n\r\n"
	for coding, fine := range map[string]bool{
		"Transfer-Encoding: chunked":                                 true,
		"Transfer-Encoding: Chunked":                                 true,
		"Transfer-Encoding: notchunked":                              false,
		"Transfer-Encoding: gzip":                                    false,
		"Transfer-Encoding: gzip, chunked":                           false,
		"Transfer-Encoding: chunked, gzip":                           false,
		"Transfer-Encoding: chunked, chunked":                        false,
		"Transfer-Encoding: chunked;level=1":                         false,
		"Transfer-Encoding: identity":                                false,
		"Transfer-Encoding: gzip\r\nTransfer-Encoding: chunked":      false,
		"Transfer-Encoding: notchunked\r\nContent-Length: 15":        false,
		"Transfer-Encoding: chunked\r\nTransfer-Encoding: \"other\"": false,
	} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				http.ReadRequest(bufio.NewReader(c))
				io.WriteString(c, "HTTP/1.1 200 OK\r\n"+coding+"\r\n\r\n"+body)
				c.Close()
			}
		}()
		req := &Req{Method: "GET", Path: "/"}
		read := map[string]func() ([]byte, error){
			"app record": func() ([]byte, error) {
				r, err := send(l.Addr().String(), req, 5*time.Second)
				if err != nil {
					return nil, err
				}
				return r.body, nil
			},
			"the proxies": func() ([]byte, error) {
				r, _, err := ExchangeWith(l.Addr().String(), req, 5*time.Second, nil)
				if err != nil {
					return nil, err
				}
				return r.Body, nil
			},
		}
		for who, ask := range read {
			got, err := ask()
			switch {
			case fine && (err != nil || string(got) != "hello"):
				t.Errorf("%s, %s: %q, %v", who, coding, got, err)
			case !fine && (err == nil || !strings.Contains(err.Error(), "transfer encoding")):
				t.Errorf("%s, %s: not refused: %q, %v", who, coding, got, err)
			}
		}
		l.Close()
	}
}
