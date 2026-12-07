// Package original starts the original server on a port of its own and proxies to it every
// request no unit answers. Each proxied request is one fallback: a line in the file
// GO_ANYTHING_FALLBACK_LOG names (app replay counts them) and one in the journal GO_ANYTHING_FALLBACK_JOURNAL
// names.
package original

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// repo is the repository the original runs from, set when go-anything builds the front door
// (-ldflags "-X <module>/original.repo=<path>"); else three folders above this file.
var repo string

// run is the original's command, as app record saved it.
var run = []string{"java", "-jar", "target/nonrest-0.0.1-SNAPSHOT.jar", "--server.port={port}"}

const (
	fallbackLog = "GO_ANYTHING_FALLBACK_LOG"
	journalEnv  = "GO_ANYTHING_FALLBACK_JOURNAL"
)

// Root is the original's repository.
func Root() string {
	if repo != "" {
		return repo
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "."
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

// resolve makes a word of the command that names a file in the repository an absolute path.
func resolve(word string) string {
	if strings.HasPrefix(word, "-") {
		return word
	}
	path := filepath.Join(Root(), word)
	info, err := os.Stat(path)
	looksLikePath := strings.ContainsAny(word, "/\\") || err == nil && info.Mode().IsRegular()
	if looksLikePath && err == nil {
		if abs, err := filepath.Abs(path); err == nil {
			return abs
		}
		return path
	}
	return word
}

func logFile() *os.File {
	path := os.Getenv(fallbackLog)
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil
	}
	return f
}

// ReportFallbacks tells app replay this build counts its fallbacks, even when it makes none.
func ReportFallbacks() {
	if f := logFile(); f != nil {
		f.Close()
	}
}

// environ is this process's environment without the named variables.
func environ(drop ...string) []string {
	var out []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		keep := true
		for _, d := range drop {
			if name == d {
				keep = false
			}
		}
		if keep {
			out = append(out, kv)
		}
	}
	return out
}

// ready is the request that must answer 2xx before the original is ready; "" for an open port.
const ready = ""

const readyWait = 60 * time.Second

// Original is the original server, started on a free port of its own.
type Original struct {
	base     string
	client   *http.Client
	cmd      *exec.Cmd
	done     chan struct{}
	stopOnce sync.Once
	stopping chan struct{}
}

var started atomic.Bool

// readTimeout bounds each read from the original, not the whole answer: a long answer streams
// through for as long as it keeps coming.
const readTimeout = 60 * time.Second

// idleConn is a connection to the original whose every read gives up after readTimeout.
type idleConn struct{ net.Conn }

func (c idleConn) Read(b []byte) (int, error) {
	_ = c.SetReadDeadline(time.Now().Add(readTimeout))
	return c.Conn.Read(b)
}

// freePort is a port free on both loopback addresses.
func freePort() int {
	for i := 0; i < 16; i++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			continue
		}
		port := l.Addr().(*net.TCPAddr).Port
		v6, err := net.Listen("tcp", net.JoinHostPort("::1", strconv.Itoa(port)))
		l.Close()
		if err == nil {
			v6.Close()
			return port
		}
		if !strings.Contains(err.Error(), "address already in use") {
			return port
		}
	}
	fail("no free loopback port")
	return 0
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "front door: "+format+"\n", args...)
	os.Exit(1)
}

func resolvePort(word string, port int) string {
	return resolve(strings.ReplaceAll(word, "{port}", strconv.Itoa(port)))
}

// Start starts the original and waits until it answers.
func Start() *Original {
	client := &http.Client{
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				c, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, addr)
				if err != nil {
					return nil, err
				}
				return idleConn{c}, nil
			},
			ResponseHeaderTimeout: readTimeout,
			DisableCompression:    true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	if len(run) == 0 {
		fail("the original's command is empty")
	}
	stopping := make(chan struct{})
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	var current atomic.Pointer[exec.Cmd]
	go func() {
		sig := <-signals
		close(stopping)
		// The original gets Ctrl-C, and SIGTERM only while it starts: once it serves, the open
		// requests finish before it stops.
		if cmd := current.Load(); cmd != nil && (sig == os.Interrupt || !started.Load()) {
			signalGroup(cmd, sig, false)
		}
	}()
start:
	for attempt := 1; ; attempt++ {
		port := freePort()
		args := make([]string, 0, len(run)-1+len(os.Args)-1)
		for _, w := range run[1:] {
			args = append(args, resolvePort(w, port))
		}
		args = append(args, os.Args[1:]...)
		cmd := exec.Command(resolvePort(run[0], port), args...)
		cmd.Dir = Root()
		cmd.Env = append(environ(fallbackLog, journalEnv, "PORT"), "PORT="+strconv.Itoa(port))
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		ownGroup(cmd)
		if err := cmd.Start(); err != nil {
			fail("starting the original: %v", err)
		}
		current.Store(cmd)
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		deadline := time.Now().Add(readyWait)
		for {
			up := ""
			for _, host := range []string{"127.0.0.1", "[::1]"} {
				left := min(time.Until(deadline), 5*time.Second)
				if left > 0 && answers(client, host, port, left) {
					up = host
					break
				}
			}
			select {
			case <-stopping:
				signalGroup(cmd, syscall.SIGKILL, true)
				fail("stopped before the original listened on port %d", port)
			default:
			}
			select {
			case <-done:
				// What the original started goes with it, on every way out.
				signalGroup(cmd, syscall.SIGKILL, true)
				if taken(port) && attempt < 3 {
					continue start
				}
				fail("the original exited (%v) before listening on port %d", cmd.ProcessState, port)
			default:
			}
			if up != "" {
				started.Store(true)
				return &Original{base: "http://" + up + ":" + strconv.Itoa(port), client: client, cmd: cmd, done: done, stopping: stopping}
			}
			if !time.Now().Before(deadline) {
				signalGroup(cmd, syscall.SIGKILL, true)
				fail("the original did not listen on port %d", port)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

func answers(client *http.Client, host string, port int, left time.Duration) bool {
	addr := host + ":" + strconv.Itoa(port)
	if ready == "" {
		c, err := net.DialTimeout("tcp", strings.Trim(host, "[]")+":"+strconv.Itoa(port), left)
		if c != nil {
			c.Close()
		}
		if err == nil {
			return true
		}
		if strings.HasPrefix(host, "[") {
			c, err = net.DialTimeout("tcp", addr, left)
			if c != nil {
				c.Close()
			}
			return err == nil
		}
		return false
	}
	method, path, ok := strings.Cut(ready, " ")
	if !ok {
		method, path = "GET", ready
	}
	req, err := http.NewRequest(method, "http://"+addr+path, nil)
	if err != nil {
		return false
	}
	c := *client
	c.Timeout = left
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

func taken(port int) bool {
	for _, addr := range []string{"127.0.0.1", "::1"} {
		if c, err := net.DialTimeout("tcp", net.JoinHostPort(addr, strconv.Itoa(port)), time.Second); err == nil {
			c.Close()
			return true
		}
	}
	return false
}

// Stopping is closed on Ctrl-C or SIGTERM.
func (o *Original) Stopping() <-chan struct{} { return o.stopping }

// Stop stops the original and every process it started.
func (o *Original) Stop() {
	o.stopOnce.Do(func() {
		signalGroup(o.cmd, syscall.SIGKILL, true)
		select {
		case <-o.done:
		case <-time.After(5 * time.Second):
		}
	})
}

var hop = map[string]bool{
	"host": true, "connection": true, "keep-alive": true, "proxy-connection": true,
	"proxy-authenticate": true, "proxy-authorization": true, "te": true, "trailer": true,
	"transfer-encoding": true, "upgrade": true, "content-length": true,
}

// Proxy sends the request to the original and passes its answer through. Each call is one
// fallback.
func (o *Original) Proxy(w http.ResponseWriter, r *http.Request) {
	target := r.RequestURI
	if !strings.HasPrefix(target, "/") {
		target = r.URL.RequestURI()
	}
	if f := logFile(); f != nil {
		fmt.Fprintf(f, "%s %s\n", r.Method, target)
		f.Close()
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<20+1))
	if err != nil || len(body) > 64<<20 {
		http.Error(w, "front door: request body too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}
	req, err := http.NewRequest(r.Method, o.base+target, bytes.NewReader(body))
	if err != nil {
		recordHTTP(r.Method, target, body, -1)
		http.Error(w, "front door: "+err.Error(), http.StatusBadGateway)
		return
	}
	connection := map[string]bool{}
	for _, v := range r.Header.Values("Connection") {
		for _, h := range strings.Split(v, ",") {
			connection[strings.ToLower(strings.TrimSpace(h))] = true
		}
	}
	for name, values := range r.Header {
		lower := strings.ToLower(name)
		if !hop[lower] && !connection[lower] {
			req.Header[name] = values
		}
	}
	resp, err := o.client.Do(req)
	if err != nil {
		recordHTTP(r.Method, target, body, -1)
		http.Error(w, "front door: the original did not answer: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	h := w.Header()
	for name, values := range resp.Header {
		if name != "Transfer-Encoding" && name != "Connection" {
			h[name] = values
		}
	}
	if _, ok := resp.Header["Content-Type"]; !ok {
		// net/http would guess one: the original sent none.
		h["Content-Type"] = nil
	}
	// The body is streamed through, so the journal notes the status the original announced.
	recordHTTP(r.Method, target, body, resp.StatusCode)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
