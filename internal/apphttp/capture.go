package apphttp

// One-server HTTP capture proxy, ported from rust-anything's src/app_capture.rs (MIT).
// Forward each request once. Never replay against the original to check stability,
// since even a single additional write can change its state.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/app"
)

// CaptureOptions configures `app capture`.
type CaptureOptions struct {
	Out         string
	Upstream    string
	Listen      int
	Requests    *int
	TimeoutSecs *uint64
	SaveCases   bool
	Progress    func(CaptureEvent)
	Context     context.Context
}

// CaptureOutcome summarizes a completed capture run.
type CaptureOutcome struct {
	Requests       int    `json:"requests"`
	Responses      int    `json:"responses"`
	Saved          int    `json:"saved"`
	Skipped        int    `json:"skipped"`
	UpstreamErrors int    `json:"upstream_errors"`
	Trace          string `json:"trace"`
}

// CaptureExchange is one line in trace.jsonl: only fixed labels and counts belong here.
type CaptureExchange struct {
	Index         int     `json:"index"`
	Method        string  `json:"method"`
	Status        *int    `json:"status"`
	RequestBytes  int     `json:"request_bytes"`
	ResponseBytes *int    `json:"response_bytes"`
	ElapsedMS     int64   `json:"elapsed_ms"`
	Result        string  `json:"result"`
	Case          *string `json:"case,omitempty"`
}

// CaptureEvent notifies callers when the proxy starts listening and after each exchange.
type CaptureEvent struct {
	Listening string
	Recorded  *CaptureExchange
}

func captureMethodName(method string) string {
	switch method {
	case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
		return method
	default:
		return "OTHER"
	}
}

var sensitiveMarkers = []string{
	"authorization",
	"x-auth",
	"auth-token",
	"token",
	"bearer ",
	"secret",
	"api-key",
	"api_key",
	"apikey",
	"access_key",
	"access-key",
	"password",
	"passwd",
	"session",
	"cookie",
	"csrf",
	"signature",
	"private_key",
}

// captureSensitive guards against common credential mistakes in explicitly opted-in fixtures.
// The default trace does not rely on this heuristic.
func captureSensitive(text string) bool {
	lower := strings.ToLower(percentDecode(text))
	for _, marker := range sensitiveMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func captureSkipReason(incoming *IncomingRequest, body []byte, resp *Resp) string {
	req := incoming.Req
	if captureMethodName(req.Method) == "OTHER" {
		return "unsupported_method"
	}
	isOpaqueHeader := func(k string) bool {
		return strings.EqualFold(k, "content-encoding") || strings.EqualFold(k, "upgrade")
	}
	for k := range req.Headers {
		if isOpaqueHeader(k) {
			return "opaque_payload"
		}
	}
	for k := range incoming.RemovedHeaders {
		if isOpaqueHeader(k) {
			return "opaque_payload"
		}
	}
	for k := range resp.Headers {
		if isOpaqueHeader(k) {
			return "opaque_payload"
		}
	}
	if !utf8.Valid(body) || !utf8.Valid(resp.Body) {
		return "opaque_payload"
	}
	for k, v := range req.Headers {
		if captureSensitive(k) || captureSensitive(v) {
			return "sensitive"
		}
	}
	for k, v := range incoming.RemovedHeaders {
		if captureSensitive(k) || captureSensitive(v) {
			return "sensitive"
		}
	}
	for k, v := range resp.Headers {
		if captureSensitive(k) || captureSensitive(v) {
			return "sensitive"
		}
	}
	if captureSensitive(req.Path) || captureSensitive(string(body)) || captureSensitive(string(resp.Body)) {
		return "sensitive"
	}
	for _, v := range resp.Headers {
		if app.HasWildcardText(v) {
			return "ambiguous_header"
		}
	}
	return ""
}

type captureCases struct {
	dir    string
	config *app.Config
	norm   *app.Normalizers
}

func newCaptureCases(out string, timeoutSecs uint64) (*captureCases, error) {
	dir := app.Dir(out)
	if err := os.MkdirAll(filepath.Join(dir, Dir), 0o755); err != nil {
		return nil, err
	}
	if err := os.Mkdir(filepath.Join(dir, ".pending"), 0o755); err != nil {
		return nil, err
	}
	cfg := app.NewConfig("capture")
	cfg.HTTP = json.RawMessage("{}")
	cfg.TimeoutSecs = timeoutSecs
	norm, err := app.NewNormalizers(cfg)
	if err != nil {
		return nil, err
	}
	return &captureCases{dir: dir, config: cfg, norm: norm}, nil
}

func (c *captureCases) save(index int, req *Req, resp *Resp) (string, error) {
	name := fmt.Sprintf("capture-%010d", index)
	path := filepath.Join(c.dir, Dir)
	staging := filepath.Join(c.dir, ".pending")
	if err := WriteCapture(staging, name, req, resp, c.norm); err != nil {
		return "", err
	}
	// Publish a case only after the response body is in place. An interrupted
	// capture must never silently convert a missing body into a status-only test.
	for _, ext := range []string{"body", "toml"} {
		file := name + "." + ext
		if err := os.Rename(filepath.Join(staging, file), filepath.Join(path, file)); err != nil {
			return "", err
		}
	}
	c.config.Recorded = append(c.config.Recorded, name)
	pending := filepath.Join(c.dir, "config.pending")
	data, err := json.Marshal(c.config)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(pending, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(pending, filepath.Join(c.dir, app.ConfigFile)); err != nil {
		return "", err
	}
	return name, nil
}

func forwardCapture(client net.Conn, upstream string, timeout time.Duration, index int, cases *captureCases) (*CaptureExchange, error) {
	deadline := time.Now().Add(timeout)
	client.SetWriteDeadline(deadline)
	incoming, err := ReadRequest(NewLimitedStream(client, deadline))
	if err != nil {
		client.Write([]byte("HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
		return nil, nil
	}
	req := incoming.Req
	body, _, err := req.bodyBytes()
	if err != nil {
		return nil, err
	}
	started := time.Now()
	row := &CaptureExchange{
		Index:        index,
		Method:       captureMethodName(req.Method),
		RequestBytes: len(body),
		Result:       "upstream_error",
	}
	upstreamDeadline := started.Add(timeout)
	resp, raw, err := ExchangeWith(upstream, req, timeout, func(c net.Conn) io.Reader {
		return NewLimitedStream(c, upstreamDeadline)
	})
	row.ElapsedMS = time.Since(started).Milliseconds()
	if err != nil {
		client.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
		return row, nil
	}
	client.Write(raw)
	status := resp.Status
	respLen := len(resp.Body)
	row.Status = &status
	row.ResponseBytes = &respLen
	if cases != nil {
		for k := range incoming.Req.Headers {
			if strings.EqualFold(k, "host") {
				delete(incoming.Req.Headers, k)
			}
		}
		if reason := captureSkipReason(incoming, body, resp); reason != "" {
			row.Result = reason
		} else {
			name, err := cases.save(index, incoming.Req, resp)
			if err != nil {
				return nil, err
			}
			row.Case = &name
			row.Result = "saved"
		}
	} else {
		row.Result = "metadata"
	}
	return row, nil
}

// Capture proxies HTTP/1 requests to one running loopback server, writing metadata-only lines
// to <out>/trace.jsonl and, when SaveCases is true, plaintext replay cases under <out>/go/app-cases/.
func Capture(opts CaptureOptions) (*CaptureOutcome, error) {
	if err := app.CheckTimeout(opts.TimeoutSecs); err != nil {
		return nil, err
	}
	timeoutSecs := uint64(30)
	if opts.TimeoutSecs != nil {
		timeoutSecs = *opts.TimeoutSecs
	}
	// Guard against time.Duration overflow (~292 years in ns).
	if timeoutSecs > (1<<63-1)/uint64(time.Second) {
		return nil, errors.New("--timeout is too large")
	}
	if opts.Requests != nil && *opts.Requests < 1 {
		return nil, errors.New("--requests must be at least 1")
	}
	if opts.Out == "" {
		return nil, errors.New("--out is required")
	}
	upstreamAP, err := netip.ParseAddrPort(opts.Upstream)
	if err != nil || !upstreamAP.Addr().IsLoopback() || upstreamAP.Port() == 0 {
		return nil, errors.New("--upstream must be a loopback address with a nonzero port, e.g. 127.0.0.1:3000")
	}
	if opts.Listen < 0 || opts.Listen > 65535 {
		return nil, fmt.Errorf("--listen port out of range: %d", opts.Listen)
	}
	timeout := time.Duration(timeoutSecs) * time.Second
	if timeout <= 0 {
		return nil, errors.New("--timeout is too large")
	}

	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(opts.Listen)))
	if err != nil {
		return nil, fmt.Errorf("listening on port %d: %w", opts.Listen, err)
	}
	defer listener.Close()

	listenAP, err := netip.ParseAddrPort(listener.Addr().String())
	if err == nil && listenAP == upstreamAP {
		return nil, errors.New("capture cannot forward to its own listener")
	}

	if err := os.Mkdir(opts.Out, 0o700); err != nil {
		return nil, fmt.Errorf("create a new capture directory at %s (choose an unused --out path): %w", opts.Out, err)
	}
	if err := os.WriteFile(filepath.Join(opts.Out, ".gitignore"), []byte("*\n"), 0o600); err != nil {
		return nil, err
	}
	tracePath := filepath.Join(opts.Out, "trace.jsonl")
	traceFile, err := os.OpenFile(tracePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer traceFile.Close()

	var cases *captureCases
	if opts.SaveCases {
		cases, err = newCaptureCases(opts.Out, timeoutSecs)
		if err != nil {
			return nil, err
		}
	}

	outcome := &CaptureOutcome{Trace: tracePath}
	if opts.Progress != nil {
		opts.Progress(CaptureEvent{Listening: listener.Addr().String()})
	}
	if opts.Context != nil {
		stop := context.AfterFunc(opts.Context, func() { listener.Close() })
		defer stop()
	}

	for {
		client, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				break
			}
			continue
		}
		row, err := forwardCapture(client, upstreamAP.String(), timeout, outcome.Requests+1, cases)
		client.Close()
		if err != nil {
			return nil, err
		}
		if row == nil {
			continue
		}
		line, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		if _, err := traceFile.Write(append(line, '\n')); err != nil {
			return nil, err
		}
		outcome.Requests++
		if row.Status != nil {
			outcome.Responses++
		} else {
			outcome.UpstreamErrors++
		}
		if row.Result == "saved" {
			outcome.Saved++
		} else if opts.SaveCases && row.Status != nil {
			outcome.Skipped++
		}
		if opts.Progress != nil {
			opts.Progress(CaptureEvent{Recorded: row})
		}
		if opts.Requests != nil && outcome.Requests >= *opts.Requests {
			break
		}
	}
	return outcome, nil
}
