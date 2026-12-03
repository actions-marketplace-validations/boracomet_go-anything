package appshadow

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

	"github.com/boracomet/go-anything/internal/apphttp"
)

// Resp is what a server answered: the status, headers by lower-case name (repeats joined with
// ", "), and the body.
type Resp struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

// exchange sends req to addr as `app replay` does (Connection: close, its path byte for byte),
// keeping the client's Host, and returns the parsed response with the bytes it came in, so the
// proxy can relay them unchanged (rust-anything's http::exchange).
func exchange(addr string, req *apphttp.Req, timeout time.Duration) (*Resp, []byte, error) {
	host := addr
	for k, v := range req.Headers {
		if strings.EqualFold(k, "host") {
			host = v
		}
	}
	body, has, err := req.BodyBytes()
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
	var seen bytes.Buffer
	reader := bufio.NewReader(io.TeeReader(conn, &seen))
	var res *http.Response
	for {
		res, err = http.ReadResponse(reader, &http.Request{Method: req.Method})
		if err != nil {
			return nil, nil, err
		}
		// An interim answer (100 Continue) comes before the real one.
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

// hopHeaders belong to a client's connection, not to its request.
var hopHeaders = []string{"connection", "keep-alive", "transfer-encoding", "content-length", "expect"}

// readRequest reads one request from a client: the head, then a body framed by Content-Length
// or chunked. A client waiting on `Expect: 100-continue` is told to go on (rust-anything's
// http::read_request).
func readRequest(conn net.Conn) (*apphttp.Req, error) {
	reader := bufio.NewReader(conn)
	var lines []string
	size := 0
	for {
		line, err := reader.ReadString('\n')
		size += len(line)
		if size >= 1<<20 {
			return nil, errors.New("the request head is too large")
		}
		if err != nil {
			return nil, errors.New("the connection closed before a full request")
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line == "" && len(lines) > 0 {
			break
		}
		lines = append(lines, line)
	}
	parts := strings.Fields(lines[0])
	if len(parts) < 3 {
		return nil, fmt.Errorf("not an HTTP request: `%s`", lines[0])
	}
	method, target := parts[0], parts[1]
	path := target
	if _, rest, ok := strings.Cut(target, "://"); ok {
		path = "/"
		if i := strings.Index(rest, "/"); i >= 0 {
			path = rest[i:]
		}
	}
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("not an HTTP request: `%s`", lines[0])
	}
	headers := map[string]string{}
	framing := map[string]string{}
	for _, line := range lines[1:] {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		lower := strings.ToLower(k)
		hop := false
		for _, h := range hopHeaders {
			hop = hop || h == lower
		}
		if hop {
			framing[lower] = v
		} else {
			headers[k] = v
		}
	}
	if strings.EqualFold(framing["expect"], "100-continue") {
		if _, err := conn.Write([]byte("HTTP/1.1 100 Continue\r\n\r\n")); err != nil {
			return nil, err
		}
	}
	var body []byte
	has := false
	if te, ok := framing["transfer-encoding"]; ok && strings.Contains(strings.ToLower(te), "chunked") {
		data, err := io.ReadAll(httputil.NewChunkedReader(reader))
		if err != nil {
			return nil, err
		}
		body, has = data, true
	} else if cl, ok := framing["content-length"]; ok {
		n, err := strconv.ParseUint(cl, 10, 63)
		if err != nil {
			return nil, fmt.Errorf("invalid Content-Length: %w", err)
		}
		body = make([]byte, n)
		if _, err := io.ReadFull(reader, body); err != nil {
			return nil, err
		}
		has = true
	}
	req := &apphttp.Req{Method: method, Path: path}
	if len(headers) > 0 {
		req.Headers = headers
	}
	if has {
		req.Body, req.BodyBase64 = apphttp.ReqBody(body)
	}
	return req, nil
}
