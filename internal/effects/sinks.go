package effects

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	ioTimeout = 5 * time.Second
	// settle is how long Take waits for connections still being served.
	settle = 2 * time.Second
	// shellTimeout bounds `--db-reset` and `--db-dump` (rust-anything: process::QUICK).
	shellTimeout = 60 * time.Second
	maxBody      = 16 * 1024 * 1024
)

func isUTF8(b []byte) bool { return utf8.Valid(b) }

// Sinks are the running stand-ins of one case (or one server start).
type Sinks struct {
	config Config
	mu     sync.Mutex
	events []string
	active atomic.Int64
	http   net.Listener
	smtp   net.Listener
	wg     sync.WaitGroup
}

// Start starts the sinks config asks for, on loopback ports.
func Start(config *Config) (*Sinks, error) {
	if config.HTTP {
		for _, r := range config.HTTPResponses {
			if r.Status < 200 || r.Status > 599 {
				return nil, fmt.Errorf("saved effect response `%s %s` has invalid HTTP status %d (expected 200-599)", r.Method, r.Path, r.Status)
			}
		}
	}
	s := &Sinks{config: *config}
	if config.HTTP {
		l, err := s.listen(func(c net.Conn) { s.serveHTTP(c) })
		if err != nil {
			return nil, err
		}
		s.http = l
	}
	if config.SMTP {
		raw := !config.SMTPParts
		l, err := s.listen(func(c net.Conn) { s.serveSMTP(c, raw) })
		if err != nil {
			s.Close()
			return nil, err
		}
		s.smtp = l
	}
	return s, nil
}

func (s *Sinks) listen(handle func(net.Conn)) (net.Listener, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("starting an effect sink: %w", err)
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		for {
			c, err := l.Accept()
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				time.Sleep(5 * time.Millisecond)
				continue
			}
			s.active.Add(1)
			go func() {
				defer s.active.Add(-1)
				defer c.Close()
				handle(c)
			}()
		}
	}()
	return l, nil
}

// Close stops the sinks.
func (s *Sinks) Close() {
	for _, l := range []net.Listener{s.http, s.smtp} {
		if l != nil {
			l.Close()
		}
	}
	s.wg.Wait()
}

func port(l net.Listener) string { return strconv.Itoa(l.Addr().(*net.TCPAddr).Port) }

// Env is what the app's environment gets: the proxy variables at the HTTP sink, the SMTP
// variables at the SMTP sink, and each `--effect-env` variable.
func (s *Sinks) Env() []string {
	var out []string
	if s.http != nil {
		url := "http://127.0.0.1:" + port(s.http)
		// HTTPS goes through the same proxy variables: a client that honours them sends a CONNECT,
		// which is recorded and refused, instead of reaching the real host. An inherited NO_PROXY
		// would send the hosts it names straight there.
		for _, v := range []string{HTTPSinkEnv, "HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"} {
			out = append(out, v+"="+url)
		}
		out = append(out, "NO_PROXY=", "no_proxy=")
	}
	if s.smtp != nil {
		out = append(out, "SMTP_HOST=127.0.0.1", "SMTP_PORT="+port(s.smtp), SMTPSinkEnv+"=smtp://127.0.0.1:"+port(s.smtp))
	}
	for _, v := range sortedKeys(s.config.Env) {
		var value string
		switch kind := s.config.Env[v]; {
		case kind == "http-url" && s.http != nil:
			value = "http://127.0.0.1:" + port(s.http)
		case kind == "smtp-host" && s.smtp != nil:
			value = "127.0.0.1"
		case kind == "smtp-port" && s.smtp != nil:
			value = port(s.smtp)
		case kind == "smtp-url" && s.smtp != nil:
			value = "smtp://127.0.0.1:" + port(s.smtp)
		default:
			continue
		}
		out = append(out, v+"="+value)
	}
	return out
}

// Vars are Env's names, for a caller that drops inherited values before adding Env.
func (s *Sinks) Vars() map[string]bool {
	out := map[string]bool{}
	for _, kv := range s.Env() {
		k, _, _ := strings.Cut(kv, "=")
		out[k] = true
	}
	return out
}

// Reset runs `--db-reset` in cwd, the folder the case or server runs in.
func (s *Sinks) Reset(cwd, repo string) error {
	if s.config.DBReset == nil {
		return nil
	}
	cmd := *s.config.DBReset
	out, err := s.shell(cmd, cwd, repo)
	if err != nil {
		return fmt.Errorf("--db-reset `%s` failed (%v): %s", cmd, err, strings.TrimSpace(string(out.stderr)))
	}
	return nil
}

// Take collects what reached the sinks since the last Take, and runs `--db-dump` in cwd.
func (s *Sinks) Take(cwd, repo string) []byte {
	text := s.Events()
	if s.config.DBDump != nil {
		text += DumpHeader + s.Dump(cwd, repo)
	}
	return []byte(text)
}

// DumpHeader is the line a `--db-dump` starts with in a case's effects.
const DumpHeader = "db\n"

// Dump runs `--db-dump` in cwd and returns what it printed; a failure is its last line. It is
// "" without a command.
func (s *Sinks) Dump(cwd, repo string) string {
	if s.config.DBDump == nil {
		return ""
	}
	out, err := s.shell(*s.config.DBDump, cwd, repo)
	text := dumpText(out.stdout)
	if err != nil {
		// On a line of its own: DumpFailure finds it by its start.
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += fmt.Sprintf("(db dump failed: %v)\n", err)
	}
	return text
}

// Events is what reached the sinks since the last call.
func (s *Sinks) Events() string {
	deadline := time.Now().Add(settle)
	for s.active.Load() > 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	s.mu.Lock()
	text := strings.Join(s.events, "")
	s.events = nil
	s.mu.Unlock()
	return text
}

// dumpText is a `--db-dump` output as it goes into the effects: `\r\n` becomes `\n`, so a
// recording made on Windows replays elsewhere.
func dumpText(stdout []byte) string {
	return strings.ReplaceAll(strings.ToValidUTF8(string(stdout), "�"), "\r\n", "\n")
}

type shellOut struct{ stdout, stderr []byte }

// maxShellOutput is what a database command may print: 64 MiB.
var maxShellOutput = 64 << 20

// cappedOutput keeps up to maxShellOutput bytes and then refuses more, which ends the command.
// Its buffer is a field: embedded, its ReadFrom would take the output past Write.
type cappedOutput struct {
	kept bytes.Buffer
	over bool
}

func (c *cappedOutput) Write(p []byte) (int, error) {
	if c.kept.Len()+len(p) > maxShellOutput {
		c.over = true
		return 0, errors.New("too much output")
	}
	return c.kept.Write(p)
}

func (s *Sinks) shell(command, cwd, repo string) (shellOut, error) {
	command = withRepoScripts(command, repo)
	ctx, cancel := context.WithTimeout(context.Background(), shellTimeout)
	defer cancel()
	cmd := shellCommand(ctx, command)
	cmd.Dir = cwd
	cmd.Env = append(environ(s.Vars()), s.Env()...)
	var stdout, stderr cappedOutput
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	out := shellOut{stdout.kept.Bytes(), stderr.kept.Bytes()}
	if stdout.over || stderr.over {
		// Half of a dump is not the state to match, and its text would be kept with every case.
		return shellOut{stderr: stderr.kept.Bytes()}, fmt.Errorf("it printed more than %d MiB", maxShellOutput>>20)
	}
	if ctx.Err() != nil {
		return out, fmt.Errorf("timed out after %s", shellTimeout)
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return out, fmt.Errorf("%s", exit.ProcessState)
		}
		return out, err
	}
	return out, nil
}

func (s *Sinks) push(event string) {
	s.mu.Lock()
	s.events = append(s.events, event)
	s.mu.Unlock()
}

func bodyText(body []byte) string {
	if utf8.Valid(body) {
		return string(body)
	}
	if len(body) == 1 {
		return "(1 byte)"
	}
	return fmt.Sprintf("(%d bytes)", len(body))
}

func (s *Sinks) serveHTTP(c net.Conn) {
	c.SetReadDeadline(time.Now().Add(ioTimeout))
	r := bufio.NewReader(c)
	line, err := r.ReadString('\n')
	if line == "" && err != nil {
		return
	}
	fields := strings.Fields(line)
	method, target := "", ""
	if len(fields) > 0 {
		method = fields[0]
	}
	if len(fields) > 1 {
		target = fields[1]
	}
	var headers [][2]string
	for {
		h, err := r.ReadString('\n')
		h = strings.TrimRight(h, "\r\n")
		if h == "" {
			break
		}
		if k, v, ok := strings.Cut(h, ":"); ok {
			headers = append(headers, [2]string{strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)})
		}
		if err != nil {
			break
		}
	}
	header := func(name string) (string, bool) {
		for _, h := range headers {
			if h[0] == name {
				return h[1], true
			}
		}
		return "", false
	}
	c.SetWriteDeadline(time.Now().Add(ioTimeout))
	if strings.EqualFold(method, "CONNECT") {
		s.push(fmt.Sprintf("https CONNECT %s\n", target))
		io.WriteString(c, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		return
	}
	var body []byte
	if te, _ := header("transfer-encoding"); strings.EqualFold(te, "chunked") {
		for {
			size, err := r.ReadString('\n')
			if size == "" && err != nil {
				break
			}
			hex, _, _ := strings.Cut(strings.TrimSpace(size), ";")
			n, err := strconv.ParseUint(hex, 16, 63)
			if err != nil || n == 0 || len(body)+int(n) > maxBody {
				break
			}
			chunk := make([]byte, n+2)
			if _, err := io.ReadFull(r, chunk); err != nil {
				break
			}
			body = append(body, chunk[:n]...)
		}
	} else if cl, ok := header("content-length"); ok {
		if n, err := strconv.ParseUint(cl, 10, 63); err == nil {
			capped := min(int(n), maxBody)
			buf := make([]byte, capped)
			if _, err := io.ReadFull(r, buf); err == nil {
				body = buf
			}
		}
	}
	var matched *ResponseRule
	for i := range s.config.HTTPResponses {
		if s.config.HTTPResponses[i].matches(method, target) {
			matched = &s.config.HTTPResponses[i]
			break
		}
	}
	url := target
	if _, ok := stripScheme(target); !ok {
		host, _ := header("host")
		url = "http://" + host + target
	}
	p := port(s.http)
	url = strings.ReplaceAll(url, "127.0.0.1:"+p, "sink")
	url = strings.ReplaceAll(url, "localhost:"+p, "sink")
	event := fmt.Sprintf("http %s %s\n", method, url)
	if ct, ok := header("content-type"); ok {
		event += "content-type: " + ct + "\n"
	}
	if len(body) > 0 {
		event += "\n" + bodyText(body)
		if !strings.HasSuffix(event, "\n") {
			event += "\n"
		}
	}
	s.push(event)
	switch {
	case matched != nil:
		c.Write(matched.response(method))
	case method == "HEAD":
		io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\n\r\n")
	default:
		io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}")
	}
}

func stripScheme(target string) (string, bool) {
	lower := strings.ToLower(target)
	switch {
	case strings.HasPrefix(lower, "http://"):
		return target[7:], true
	case strings.HasPrefix(lower, "https://"):
		return target[8:], true
	}
	return target, false
}

func requestPath(target string) string {
	if rest, ok := stripScheme(target); ok {
		i := strings.IndexAny(rest, "/?")
		switch {
		case i < 0:
			return "/"
		case rest[i] == '/':
			return rest[i:]
		default:
			return "/" + rest[i:]
		}
	}
	if strings.HasPrefix(target, "?") {
		return "/" + target
	}
	return target
}

func (r *ResponseRule) matches(method, target string) bool {
	if r.Method != "*" && r.Method != method {
		return false
	}
	p := requestPath(target)
	if !strings.Contains(r.Path, "?") {
		p, _, _ = strings.Cut(p, "?")
	}
	return globMatch(r.Path, p)
}

func globMatch(pattern, text string) bool {
	p, t := pattern, text
	pi, ti, star, matchTI := 0, 0, -1, 0
	for ti < len(t) {
		switch {
		case pi < len(p) && p[pi] == '*':
			star, matchTI = pi, ti
			pi++
		case pi < len(p) && p[pi] == t[ti]:
			pi++
			ti++
		case star >= 0:
			pi = star + 1
			matchTI++
			ti = matchTI
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

func statusReason(status int) string {
	reasons := map[int]string{200: "OK", 201: "Created", 202: "Accepted", 204: "No Content", 301: "Moved Permanently",
		302: "Found", 304: "Not Modified", 400: "Bad Request", 401: "Unauthorized", 403: "Forbidden", 404: "Not Found",
		405: "Method Not Allowed", 409: "Conflict", 410: "Gone", 422: "Unprocessable Entity", 429: "Too Many Requests",
		500: "Internal Server Error", 502: "Bad Gateway", 503: "Service Unavailable", 504: "Gateway Timeout"}
	if r, ok := reasons[status]; ok {
		return r
	}
	return "Status"
}

func (r *ResponseRule) response(method string) []byte {
	body := []byte(r.Body)
	if r.BodyBase64 {
		body, _ = base64.StdEncoding.DecodeString(r.Body)
	}
	head := fmt.Sprintf("HTTP/1.1 %d %s\r\n", r.Status, statusReason(r.Status))
	noBody := r.Status == 204 || r.Status == 205 || r.Status == 304
	if !noBody && r.ContentType != nil {
		head += "Content-Type: " + *r.ContentType + "\r\n"
	}
	if noBody || method == "HEAD" {
		return []byte(head + "Connection: close\r\n\r\n")
	}
	head += fmt.Sprintf("Content-Length: %d\r\nConnection: close\r\n\r\n", len(body))
	return append([]byte(head), body...)
}

func (s *Sinks) serveSMTP(c net.Conn, raw bool) {
	r := bufio.NewReader(c)
	say := func(line string) bool {
		c.SetWriteDeadline(time.Now().Add(ioTimeout))
		_, err := io.WriteString(c, line+"\r\n")
		return err == nil
	}
	read := func() (string, bool) {
		c.SetReadDeadline(time.Now().Add(ioTimeout))
		l, err := r.ReadString('\n')
		if l == "" && err != nil {
			return "", false
		}
		return l, true
	}
	if !say("220 go-anything ESMTP") {
		return
	}
	from, to := "", []string{}
	for {
		line, ok := read()
		if !ok {
			return
		}
		cmd := strings.TrimRight(line, "\r\n \t")
		upper := strings.ToUpper(cmd)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			ok = say("250-go-anything") && say("250 AUTH PLAIN LOGIN")
		case strings.HasPrefix(upper, "HELO"):
			ok = say("250 go-anything")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			from = strings.TrimSpace(cmd[10:])
			ok = say("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			to = append(to, strings.TrimSpace(cmd[8:]))
			ok = say("250 OK")
		case upper == "DATA":
			if !say("354 End data with <CR><LF>.<CR><LF>") {
				return
			}
			var data strings.Builder
			for {
				l, ok := read()
				if !ok {
					return
				}
				t := strings.TrimRight(l, "\r\n")
				if t == "." {
					break
				}
				if strings.HasPrefix(t, "..") {
					t = t[1:]
				}
				data.WriteString(t)
				data.WriteByte('\n')
			}
			body := data.String()
			if !raw {
				body = FormatEmail(body)
			}
			s.push(fmt.Sprintf("smtp from %s to %s\n%s", from, strings.Join(to, ", "), body))
			from, to = "", nil
			ok = say("250 OK queued")
		case strings.HasPrefix(upper, "AUTH"):
			ok = say("235 Authentication succeeded")
		case upper == "RSET":
			from, to = "", nil
			ok = say("250 OK")
		case upper == "QUIT":
			say("221 Bye")
			return
		case strings.HasPrefix(upper, "STARTTLS"):
			ok = say("454 TLS not available")
		default:
			ok = say("250 OK")
		}
		if !ok {
			return
		}
	}
}
