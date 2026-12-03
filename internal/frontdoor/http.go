package frontdoor

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
)

var methods = []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS"}

// Route is a wired route: `METHOD /path/{param}`, `/path` for any method, or `*` for everything
// else. Paths take the reference's (axum's) syntax: `{name}` is one segment, `{*rest}` the rest
// of the path, `{{` and `}}` are literal braces.
type Route struct {
	Method string // "" for any method
	Path   string
}

// ParseRoute reads a route as `wire --route` takes it.
func ParseRoute(text string) (Route, error) {
	text = strings.TrimSpace(text)
	if text == "*" {
		return Route{Path: "*"}, nil
	}
	method, path := "", text
	if m, p, ok := strings.Cut(text, " "); ok {
		method, path = strings.ToUpper(strings.TrimSpace(m)), strings.TrimSpace(p)
	}
	if method != "" && !contains(methods, method) {
		return Route{}, fmt.Errorf("route `%s`: the method must be one of %s", text, strings.Join(methods, ", "))
	}
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, " ?") {
		return Route{}, fmt.Errorf("route `%s`: give `METHOD /path` (/users/{id}, /files/{*rest}), `/path` for any method, or `*`", text)
	}
	return Route{Method: method, Path: path}, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Key is the route as written in the state.
func (r Route) Key() string {
	if r.Method == "" {
		return r.Path
	}
	return r.Method + " " + r.Path
}

func (r Route) hasParams() bool { return paramAt(r.Path) >= 0 }

// paramAt is where the first parameter of a segment starts, skipping `{{`; -1 for none.
func paramAt(seg string) int {
	for at := 0; at < len(seg); {
		i := strings.IndexByte(seg[at:], '{')
		if i < 0 {
			return -1
		}
		i += at
		if strings.HasPrefix(seg[i:], "{{") {
			at = i + 2
			continue
		}
		return i
	}
	return -1
}

// paramClash is the segments of a and b, at the same place after an equal start, that cannot
// be routed together: a parameter and a catch-all, or the first parameters named differently
// in two paths of the same shape.
func paramClash(a, b string) (string, string, bool) {
	as, bs := strings.Split(a, "/"), strings.Split(b, "/")
	var renamed [2]string
	found := false
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, y := as[i], bs[i]
		if x == y {
			continue
		}
		xi, yi := paramAt(x), paramAt(y)
		if xi < 0 || yi < 0 || x[:xi] != y[:yi] {
			return "", "", false
		}
		if strings.HasPrefix(x[xi:], "{*") != strings.HasPrefix(y[yi:], "{*") {
			return x, y, true
		}
		if !found {
			renamed, found = [2]string{x, y}, true
		}
	}
	if found && len(as) == len(bs) {
		return renamed[0], renamed[1], true
	}
	return "", "", false
}

// checkRoutes refuses routes another unit already answers, and a path both for any method and
// for one.
func checkRoutes(s *State, unit string, routes []string) ([]Route, error) {
	var parsed []Route
	for _, text := range routes {
		r, err := ParseRoute(text)
		if err != nil {
			return nil, err
		}
		parsed = append(parsed, r)
	}
	type owned struct {
		owner string
		r     Route
	}
	var all []owned
	for _, u := range s.Units {
		if u.Name == unit {
			continue
		}
		for _, text := range u.Routes {
			if r, err := ParseRoute(text); err == nil {
				all = append(all, owned{u.Name, r})
			}
		}
	}
	for _, r := range parsed {
		for _, o := range all {
			if mine, theirs, clash := paramClash(r.Path, o.r.Path); clash {
				return nil, fmt.Errorf("`%s` has `%s` where `%s`, already wired to %s, has `%s`: two names or kinds of parameter at one place in a path cannot be routed apart, so name it `%s` too", r.Key(), mine, o.r.Key(), o.owner, theirs, theirs)
			}
			if o.r.Path == r.Path && (o.r.Method == r.Method || o.r.Method == "" || r.Method == "") {
				return nil, fmt.Errorf("`%s` overlaps `%s`, already wired to %s", r.Key(), o.r.Key(), o.owner)
			}
		}
		all = append(all, owned{unit, r})
	}
	return parsed, nil
}

// recordedRoutes are the requests of the recorded server cases, as `METHOD /path`, once each.
func recordedRoutes(repo string) ([]string, error) {
	dir := filepath.Join(app.Dir(repo), "http")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("no cases in %s: run `%s app record --http` first", dir, core.Name)
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".toml") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	seen := map[string]bool{}
	var out []string
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		var doc struct {
			Request struct {
				Method string `toml:"method"`
				Path   string `toml:"path"`
			} `toml:"request"`
		}
		if err := toml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", filepath.Join(dir, name), err)
		}
		method := doc.Request.Method
		if method == "" {
			method = "GET"
		}
		path, _, _ := strings.Cut(doc.Request.Path, "?")
		if path == "" {
			path = "/"
		}
		route := method + " " + path
		if !seen[route] {
			seen[route] = true
			out = append(out, route)
		}
	}
	return out, nil
}

const httpMainGo = `// The front door of a server: Go owns the server and the original answers every request no
// unit answers yet. Generated by ` + "`" + core.Name + " app front-door`" + `; yours from then on.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"MODULE/original"
	"MODULE/units"
)

func main() {
	original.ReportFallbacks()
	orig := original.Start()
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		orig.Stop()
		fmt.Fprintf(os.Stderr, "front door: binding port %s: %v\n", port, err)
		os.Exit(1)
	}
	server := &http.Server{Handler: units.Router(orig)}
	go func() { _ = server.Serve(listener) }()
	// Ctrl-C or SIGTERM: stop taking requests, give the open ones ten seconds, stop the original.
	<-orig.Stopping()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	_ = server.Shutdown(ctx)
	cancel()
	orig.Stop()
}
`

// httpOriginalGo is `original/original.go` for a server. inRoot: the original runs in the
// repository, as recorded; otherwise in the front door's own working directory (where replay
// copies the fresh files).
func httpOriginalGo(run []string, inRoot bool, readySecs uint64, readyRequest string) string {
	cwd := ""
	if inRoot {
		cwd = "\t\tcmd.Dir = Root()\n"
	}
	return `// Package original starts the original server on a port of its own and proxies to it every
// request no unit answers. Each proxied request is one fallback: a line in the file
// ` + app.FallbackEnv + ` names (app replay counts them) and one in the journal ` + app.JournalEnv + `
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

` + rootGo(run) + `
// ready is the request that must answer 2xx before the original is ready; "" for an open port.
const ready = ` + fmt.Sprintf("%q", readyRequest) + `

const readyWait = ` + fmt.Sprint(readySecs) + ` * time.Second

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
			Proxy:                 nil,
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
` + cwd + `		cmd.Env = append(environ(fallbackLog, journalEnv, "PORT"), "PORT="+strconv.Itoa(port))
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
`
}

const procUnixGo = `//go:build unix

package original

import (
	"os"
	"os/exec"
	"syscall"
)

// ownGroup starts the original as the leader of a process group of its own, so stopping it
// stops what it started too (` + "`npm start`, `sh -c`" + `).
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// signalGroup sends sig to the original's process group.
func signalGroup(cmd *exec.Cmd, sig os.Signal, kill bool) {
	if cmd.Process == nil {
		return
	}
	s, ok := sig.(syscall.Signal)
	if !ok || kill {
		s = syscall.SIGKILL
	}
	_ = syscall.Kill(-cmd.Process.Pid, s)
	if kill {
		_ = cmd.Process.Kill()
	}
}
`

const procOtherGo = `//go:build !unix

package original

import (
	"os"
	"os/exec"
	"strconv"
)

func ownGroup(*exec.Cmd) {}

// signalGroup stops the original and the processes it started.
func signalGroup(cmd *exec.Cmd, _ os.Signal, kill bool) {
	if cmd.Process == nil || !kill {
		return
	}
	_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	_ = cmd.Process.Kill()
}
`

// httpUnitsGo is `units/units.go` for a server: the wired routes in front of the original.
func httpUnitsGo(module string, s *State) string {
	type handler struct {
		pkg, sw string
		r       Route
	}
	var handlers []handler
	for _, u := range s.Units {
		for _, text := range u.Routes {
			if r, err := ParseRoute(text); err == nil {
				handlers = append(handlers, handler{ident(u.Name), strings.TrimPrefix(u.Switch, KillSwitchPrefix), r})
			}
		}
	}
	var b strings.Builder
	b.WriteString("// Package units hands requests to the wired units. Generated by `" + core.Name + " app wire` from\n// " + StateFile + "; it is rewritten on every wire.\npackage units\n\n")
	if len(handlers) == 0 {
		b.WriteString("import (\n\t\"net/http\"\n\n\t\"" + module + "/original\"\n)\n\n// Router sends every request to the original.\nfunc Router(orig *original.Original) http.Handler { return http.HandlerFunc(orig.Proxy) }\n")
		return b.String()
	}
	// Literal paths before parameters, parameters before catch-alls, `*` last; within one path,
	// a route for one method before a route for any.
	order := make([]int, len(handlers))
	for i := range order {
		order[i] = i
	}
	rank := func(r Route) int {
		switch {
		case r.Path == "*":
			return 3
		case strings.Contains(r.Path, "{*"):
			return 2
		case r.hasParams():
			return 1
		}
		return 0
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, c := handlers[order[i]].r, handlers[order[j]].r
		if rank(a) != rank(c) {
			return rank(a) < rank(c)
		}
		return a.Method != "" && c.Method == ""
	})
	b.WriteString("import (\n\t\"net/http\"\n\t\"net/url\"\n\t\"os\"\n\t\"strings\"\n\n\t\"" + module + "/original\"\n")
	var pkgs []string
	for _, h := range handlers {
		if !contains(pkgs, h.pkg) {
			pkgs = append(pkgs, h.pkg)
		}
	}
	sort.Strings(pkgs)
	for _, p := range pkgs {
		fmt.Fprintf(&b, "\t%q\n", module+"/units/"+p)
	}
	b.WriteString(")\n\n// sentToOriginal: `" + KillSwitchPrefix + "<NAME>=original` sends that unit back to the original.\n")
	b.WriteString("func sentToOriginal(unit string) bool { return os.Getenv(\"" + KillSwitchPrefix + "\"+unit) == \"original\" }\n\n")
	b.WriteString("type route struct {\n\tmethod, path, key, unit string\n\thandle       func(route string, params map[string]string, w http.ResponseWriter, r *http.Request)\n}\n\n")
	b.WriteString("var routes = []route{\n")
	for _, i := range order {
		h := handlers[i]
		fmt.Fprintf(&b, "\t{%q, %q, %q, %q, %s.Handle},\n", h.r.Method, h.r.Path, h.r.Key(), h.sw, h.pkg)
	}
	b.WriteString("}\n\n")
	b.WriteString(routerGo)
	return b.String()
}

// routerGo matches a request to the first wired route that takes it; the original answers the
// rest. Path parameters are read from the escaped path and unescaped here, so the unit gets every
// request the original would, even one whose escapes are not UTF-8.
const routerGo = `// Router answers the wired routes and sends every other request to the original.
func Router(orig *original.Original) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, rt := range routes {
			if rt.method != "" && rt.method != r.Method && !(rt.method == "GET" && r.Method == "HEAD" && !hasRoute("HEAD", rt.path)) {
				continue
			}
			params, ok := map[string]string{}, rt.path == "*"
			if !ok {
				params, ok = pathParams(rt.path, r.URL.EscapedPath())
			}
			if !ok {
				continue
			}
			if sentToOriginal(rt.unit) {
				break
			}
			rt.handle(rt.key, params, w, r)
			return
		}
		orig.Proxy(w, r)
	})
}

func hasRoute(method, path string) bool {
	for _, rt := range routes {
		if rt.method == method && rt.path == path {
			return true
		}
	}
	return false
}

// pathParams matches an escaped request path against a route path: ` + "`{name}`" + ` takes the rest
// of a segment after its literal start, ` + "`{*name}`" + ` the rest of the path, ` + "`{{`" + ` and ` + "`}}`" + ` are braces.
func pathParams(pattern, path string) (map[string]string, bool) {
	params := map[string]string{}
	pats, segs := strings.Split(pattern, "/"), strings.Split(path, "/")
	for i, pat := range pats {
		at := paramStart(pat)
		if at < 0 {
			if i >= len(segs) || literal(pat) != segs[i] {
				return nil, false
			}
			continue
		}
		prefix, name := literal(pat[:at]), strings.TrimSuffix(pat[at+1:], "}")
		if rest, ok := strings.CutPrefix(name, "*"); ok {
			if i >= len(segs) {
				return nil, false
			}
			tail := strings.Join(segs[i:], "/")
			if !strings.HasPrefix(tail, prefix) || len(tail) == len(prefix) {
				return nil, false
			}
			params[rest] = unescape(tail[len(prefix):])
			return params, true
		}
		if i >= len(segs) || !strings.HasPrefix(segs[i], prefix) || len(segs[i]) == len(prefix) {
			return nil, false
		}
		params[name] = unescape(segs[i][len(prefix):])
	}
	return params, len(pats) == len(segs)
}

func paramStart(seg string) int {
	for at := 0; at < len(seg); {
		i := strings.IndexByte(seg[at:], '{')
		if i < 0 {
			return -1
		}
		i += at
		if strings.HasPrefix(seg[i:], "{{") {
			at = i + 2
			continue
		}
		return i
	}
	return -1
}

func literal(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "{{", "{"), "}}", "}") }

func unescape(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}
`

// httpGlueGo is the stub `wire` writes once in `units/<unit>/<unit>.go` for a server.
func httpGlueGo(unitModule, pkg string) string {
	return `// Package ` + pkg + ` is the glue from the front door to ` + "`" + unitModule + "`" + `: read the request, call
// ` + unitModule + `/port, answer what the original answers (status, headers that matter, body).
package ` + pkg + `

import (
	"fmt"
	"net/http"
)

// Handle answers a request; route is the route as wired (` + "`GET /users/{id}`, or `*`" + `), params its
// path parameters.
func Handle(route string, params map[string]string, w http.ResponseWriter, r *http.Request) {
	panic(fmt.Sprintf("go-anything: glue for ` + "`%s`" + ` %v %s: call ` + unitModule + `/port", route, params, r.URL))
}
`
}
