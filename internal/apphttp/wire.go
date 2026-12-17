package apphttp

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/app"
)

// DefaultCaptureLimit bounds buffered HTTP/1 messages read during capture.
const DefaultCaptureLimit = 16 * 1024 * 1024

// Resp is what a server answered: status, lower-case headers (repeats joined with ", "), and body.
type Resp struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

// IncomingRequest is a parsed client request plus headers removed by Connection nomination,
// kept so capture can still inspect them for credentials or upgrades before saving a fixture.
type IncomingRequest struct {
	Req            *Req
	RemovedHeaders map[string]string
}

// ReadWriteDeadliner is a connection whose read deadline can be tightened per read.
type ReadWriteDeadliner interface {
	io.ReadWriter
	SetReadDeadline(t time.Time) error
}

// LimitedStream caps total bytes read and tightens the read deadline before each read.
// Reaching the byte limit always returns an error, never a clean EOF.
type LimitedStream struct {
	rw        io.ReadWriter
	setDL     func(time.Time) error
	remaining int
	deadline  time.Time
}

// NewLimitedStream wraps rw with a DefaultCaptureLimit byte cap and deadline.
func NewLimitedStream(rw io.ReadWriter, deadline time.Time) *LimitedStream {
	var setDL func(time.Time) error
	if d, ok := rw.(interface{ SetReadDeadline(time.Time) error }); ok {
		setDL = d.SetReadDeadline
	}
	return &LimitedStream{
		rw:        rw,
		setDL:     setDL,
		remaining: DefaultCaptureLimit,
		deadline:  deadline,
	}
}

// ErrCaptureLimitExceeded is returned when an HTTP/1 message exceeds the capture byte limit.
var ErrCaptureLimitExceeded = errors.New("HTTP message exceeds capture limit")

// ErrCaptureTimeout is returned when a read exceeds the per-exchange deadline.
var ErrCaptureTimeout = errors.New("i/o timeout")

func (l *LimitedStream) Read(p []byte) (int, error) {
	if l.remaining <= 0 {
		return 0, ErrCaptureLimitExceeded
	}
	if !l.deadline.IsZero() {
		if !time.Now().Before(l.deadline) {
			return 0, ErrCaptureTimeout
		}
		if l.setDL != nil {
			if err := l.setDL(l.deadline); err != nil {
				return 0, err
			}
		}
	}
	if len(p) > l.remaining {
		p = p[:l.remaining]
	}
	n, err := l.rw.Read(p)
	l.remaining -= n
	return n, err
}

func (l *LimitedStream) Write(p []byte) (int, error) {
	return l.rw.Write(p)
}

func splitAuthority(rest string) (host, path string) {
	cut := strings.IndexAny(rest, "/?")
	if cut < 0 {
		cut = len(rest)
	}
	host, target := rest[:cut], rest[cut:]
	if strings.HasPrefix(target, "/") {
		return host, target
	}
	return host, "/" + target
}

func validRequestTarget(method, path string) bool {
	return strings.HasPrefix(path, "/") || (method == "OPTIONS" && path == "*")
}

// ReadRequest reads one HTTP/1 request from rw: head up to 1 MiB, then body framed by chunked
// transfer-encoding or Content-Length. Responds 100 Continue when Expect: 100-continue is sent.
// Ported from rust-anything's http::read_request.
func ReadRequest(rw io.ReadWriter) (*IncomingRequest, error) {
	var buf []byte
	chunk := make([]byte, 8192)
	headerEnd := -1
	for {
		if i := bytes.Index(buf, []byte("\r\n\r\n")); i >= 0 {
			headerEnd = i
			break
		}
		if len(buf) >= 1<<20 {
			return nil, errors.New("the request head is too large")
		}
		n, err := rw.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, errors.New("the connection closed before a full request")
			}
			return nil, err
		}
		return nil, errors.New("the connection closed before a full request")
	}

	head := string(buf[:headerEnd])
	rest := buf[headerEnd+4:]
	lines := strings.Split(head, "\r\n")
	requestLine := ""
	if len(lines) > 0 {
		requestLine = lines[0]
	}
	parts := strings.Fields(requestLine)
	if len(parts) < 3 {
		return nil, fmt.Errorf("not an HTTP request: `%s`", requestLine)
	}
	method, target := parts[0], parts[1]
	path := target
	if !strings.HasPrefix(target, "/") {
		if _, after, ok := strings.Cut(target, "://"); ok {
			_, path = splitAuthority(after)
		}
	}
	if !validRequestTarget(method, path) {
		return nil, fmt.Errorf("not an HTTP request: `%s`", requestLine)
	}

	type fieldEntry struct {
		name  string
		value string
	}
	fields := map[string]*fieldEntry{}
	framing := map[string]string{}
	var contentLengths []string
	nominated := map[string]bool{}
	for _, line := range lines[1:] {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		lower := strings.ToLower(k)
		switch lower {
		case "connection":
			for _, name := range strings.Split(v, ",") {
				if n := strings.ToLower(strings.TrimSpace(name)); n != "" {
					nominated[n] = true
				}
			}
		case "keep-alive":
			continue
		case "content-length":
			contentLengths = append(contentLengths, v)
		case "transfer-encoding", "expect":
			framing[lower] = v
		default:
			if lower == "host" {
				if _, exists := fields[lower]; exists {
					return nil, errors.New("multiple Host headers")
				}
			}
			sep := ", "
			if lower == "cookie" {
				sep = "; "
			}
			if existing, ok := fields[lower]; ok {
				existing.value += sep + v
			} else {
				fields[lower] = &fieldEntry{name: k, value: v}
			}
		}
	}

	headers := map[string]string{}
	removed := map[string]string{}
	for lower, entry := range fields {
		if nominated[lower] {
			removed[lower] = entry.value
		} else {
			headers[entry.name] = entry.value
		}
	}

	if strings.EqualFold(framing["expect"], "100-continue") {
		if _, err := rw.Write([]byte("HTTP/1.1 100 Continue\r\n\r\n")); err != nil {
			return nil, err
		}
	}

	bodyReader := io.MultiReader(bytes.NewReader(rest), rw)
	var body []byte
	hasBody := false
	if te, ok := framing["transfer-encoding"]; ok && strings.Contains(strings.ToLower(te), "chunked") {
		data, err := io.ReadAll(httputil.NewChunkedReader(bodyReader))
		if err != nil {
			return nil, err
		}
		body, hasBody = data, true
	} else if len(contentLengths) > 0 {
		parseCL := func(val string) (uint64, error) {
			val = strings.TrimSpace(val)
			if val == "" {
				return 0, errors.New("invalid Content-Length")
			}
			for i := 0; i < len(val); i++ {
				if val[i] < '0' || val[i] > '9' {
					return 0, errors.New("invalid Content-Length")
				}
			}
			n, err := strconv.ParseUint(val, 10, 63)
			if err != nil {
				return 0, fmt.Errorf("invalid Content-Length: %w", err)
			}
			return n, nil
		}
		var want uint64
		first := true
		for _, cl := range contentLengths {
			for _, part := range strings.Split(cl, ",") {
				n, err := parseCL(part)
				if err != nil {
					return nil, err
				}
				if first {
					want = n
					first = false
				} else if n != want {
					return nil, errors.New("conflicting Content-Length headers")
				}
			}
		}
		if want > DefaultCaptureLimit {
			return nil, ErrCaptureLimitExceeded
		}
		body = make([]byte, want)
		if _, err := io.ReadFull(bodyReader, body); err != nil {
			return nil, err
		}
		hasBody = true
	}

	req := &Req{Method: method, Path: path}
	if len(headers) > 0 {
		req.Headers = headers
	}
	if hasBody {
		req.Body, req.BodyBase64 = fromBodyBytes(body)
	}
	return &IncomingRequest{Req: req, RemovedHeaders: removed}, nil
}

// ExchangeWith sends req to addr over raw HTTP/1.1 (Connection: close, path byte for byte,
// keeping the client's Host), wraps the connection for response reading via wrap (if non-nil),
// and returns the parsed response alongside the raw wire bytes received.
// Ported from rust-anything's http::exchange_with.
func ExchangeWith(addr string, req *Req, timeout time.Duration, wrap func(net.Conn) io.Reader) (*Resp, []byte, error) {
	host := addr
	for k, v := range req.Headers {
		if strings.EqualFold(k, "host") {
			host = v
		}
	}
	body, has, err := req.bodyBytes()
	if err != nil {
		return nil, nil, err
	}
	if strings.ContainsAny(req.Method+req.Path+host, "\r\n") {
		return nil, nil, errors.New("invalid CR/LF in HTTP request line or Host header")
	}
	var head strings.Builder
	fmt.Fprintf(&head, "%s %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n", req.Method, req.Path, host)
	names := make([]string, 0, len(req.Headers))
	for k := range req.Headers {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		v := req.Headers[k]
		if strings.ContainsAny(k+v, "\r\n") {
			return nil, nil, fmt.Errorf("invalid CR/LF in HTTP header `%s`", k)
		}
		switch strings.ToLower(k) {
		case "host", "connection", "content-length", "transfer-encoding":
			continue
		}
		fmt.Fprintf(&head, "%s: %s\r\n", k, v)
	}
	if has || req.Method == "POST" || req.Method == "PUT" || req.Method == "PATCH" {
		fmt.Fprintf(&head, "Content-Length: %d\r\n", len(body))
	}
	head.WriteString("\r\n")

	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, nil, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(append([]byte(head.String()), body...)); err != nil {
		return nil, nil, err
	}

	var src io.Reader = conn
	if wrap != nil {
		src = wrap(conn)
	}
	var seen bytes.Buffer
	reader := bufio.NewReader(io.TeeReader(src, &seen))
	var res *http.Response
	for {
		res, err = http.ReadResponse(reader, &http.Request{Method: req.Method})
		if err != nil {
			return nil, nil, err
		}
		if res.StatusCode >= 200 || res.StatusCode == http.StatusSwitchingProtocols {
			break
		}
	}
	data, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		return nil, nil, err
	}
	headers := map[string]string{}
	for k, vs := range res.Header {
		headers[strings.ToLower(k)] = strings.Join(vs, ", ")
	}
	if len(res.TransferEncoding) > 0 {
		headers["transfer-encoding"] = strings.Join(res.TransferEncoding, ", ")
	}
	return &Resp{Status: res.StatusCode, Headers: headers, Body: data}, seen.Bytes(), nil
}

// WriteCapture writes one live-captured request/response pair in `app replay` format.
// A live capture has one observation, so wildcards are never invented from the body.
func WriteCapture(dir, name string, req *Req, resp *Resp, norm *app.Normalizers) error {
	headers, _, optional := settleHeaders(norm, resp.Headers, resp.Headers)
	binary := !utf8.Valid(resp.Body) || app.HasWildcardText(string(resp.Body))
	return writeCase(dir, name, req, resp.Status, headers, optional, resp.Body, binary)
}
