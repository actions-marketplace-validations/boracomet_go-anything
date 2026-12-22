// Package apphttp is `app record` and `app replay` for apps that are HTTP servers: start the
// original (or any build) on a port, send the recorded requests in order, and store or compare
// what it answers (rust-anything's `http.rs`). It plugs into internal/app through app.Server.
package apphttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/boracomet/go-anything/internal/effects"
	"github.com/boracomet/go-anything/internal/process"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/boracomet/go-anything/internal/app"
)

func init() { app.RegisterServer(server{}) }

type server struct{}

// Dir is the folder of a recording's HTTP cases, inside the cases folder.
const Dir = "http"

// defaultReady is how long a start waits for the port.
const defaultReady = 60 * time.Second

// skipHeaders are never compared by value; presenceHeaders among them must be there when the
// original sent them; volatileHeaders are never compared at all.
var (
	skipHeaders     = []string{"date", "host", "server", "connection", "keep-alive", "transfer-encoding", "content-length", "x-powered-by", "etag", "last-modified", "age", "via"}
	volatileHeaders = []string{"server-timing"}
	presenceHeaders = []string{"etag", "last-modified"}
	localHosts      = []string{"localhost", "127.0.0.1", "0.0.0.0", "[::1]"}
)

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// neverCompared is a header neither whose value nor whose presence is compared.
func neverCompared(name string) bool {
	return contains(volatileHeaders, name) || (contains(skipHeaders, name) && !contains(presenceHeaders, name))
}

// Config is `http` in the saved settings: the app is a server.
type Config struct {
	// Port the original always listens on; unset, every start gets a free port through PORT and
	// `{port}` in the command.
	Port *int `json:"port,omitempty"`
	// Args every start gets after its command, the original's and every build's.
	Args []string `json:"args,omitempty"`
	// Fresh are repository paths copied (from `http/files/`) into a new working directory before
	// every start.
	Fresh []string `json:"fresh,omitempty"`
	// PaceMS is how long to wait after each response before the next request.
	PaceMS *uint64 `json:"pace_ms,omitempty"`
	// ReadySecs is how long to wait for the port; unset, a minute.
	ReadySecs *uint64 `json:"ready_secs,omitempty"`
	// ReadyRequest answers 2xx once the app is ready, e.g. `GET /health`.
	ReadyRequest *string `json:"ready_request,omitempty"`
}

func loadConfig(raw json.RawMessage) (*Config, error) {
	c := &Config{}
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, c); err != nil {
			return nil, fmt.Errorf("the saved `http` settings: %w", err)
		}
	}
	return c, nil
}

func (c *Config) ready() time.Duration {
	if c.ReadySecs != nil {
		return time.Duration(*c.ReadySecs) * time.Second
	}
	return defaultReady
}

// merge applies `app record`'s server options to the saved settings.
func (c *Config) merge(o app.RecordOptions) error {
	if o.Port != nil {
		if *o.Port > 0 {
			c.Port = o.Port
		} else {
			c.Port = nil
		}
	}
	switch {
	case o.NoArgs:
		c.Args = nil
	case o.ServerArgs != nil:
		c.Args = o.ServerArgs
	}
	if o.Fresh != nil {
		c.Fresh = o.Fresh
		if len(c.Fresh) == 0 {
			c.Fresh = nil
		}
	}
	if o.PaceMS != nil {
		if *o.PaceMS > 0 {
			c.PaceMS = o.PaceMS
		} else {
			c.PaceMS = nil
		}
	}
	if o.ReadySecs != nil {
		if *o.ReadySecs > 0 {
			c.ReadySecs = o.ReadySecs
		} else {
			c.ReadySecs = nil
		}
	}
	if o.ReadyReq != "" {
		if err := checkReadyRequest(o.ReadyReq); err != nil {
			return err
		}
		r := o.ReadyReq
		c.ReadyRequest = &r
	}
	return nil
}

// checkReadyRequest refuses a `--ready` no server can answer 2xx to, before a server starts.
func checkReadyRequest(request string) error {
	method, path, ok := strings.Cut(request, " ")
	if !ok {
		method, path = "GET", request
	}
	upper := method != "" && strings.Trim(method, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
	if !upper || !strings.HasPrefix(path, "/") || strings.ContainsAny(path, " \t\r\n") {
		return fmt.Errorf("--ready takes `METHOD /path`, e.g. `GET /health`, not `%s`", request)
	}
	return nil
}

// Req is one request, as recorded and as written in an `--inputs` line.
type Req struct {
	Method     string            `json:"method"`
	Path       string            `json:"path"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       *string           `json:"body,omitempty"`
	BodyBase64 *string           `json:"body_base64,omitempty"`
}

func (r *Req) bodyBytes() ([]byte, bool, error) {
	switch {
	case r.BodyBase64 != nil:
		b, err := decodeBase64(*r.BodyBase64)
		return b, true, err
	case r.Body != nil:
		return []byte(*r.Body), true, nil
	}
	return nil, false, nil
}

// key identifies a request.
func (r *Req) key() string {
	data, _ := json.Marshal(r)
	return string(data)
}

func fromBodyBytes(b []byte) (*string, *string) {
	if isUTF8(b) {
		s := string(b)
		return &s, nil
	}
	s := encodeBase64(b)
	return nil, &s
}

// resp is what a server answered: the status, headers by lower-case name (repeats joined with
// ", "), and the body.
type resp struct {
	status  int
	headers map[string]string
	body    []byte
}

// handedOut are the ports freePort gave in this process. A port is free again between freePort and
// the server's own bind, so two servers starting together could be given the same one: the second
// fails to bind while its caller already talks to the first, which then stops under it.
var handedOut sync.Map

// freePort is a port free on IPv4 loopback and not bound on IPv6 loopback, one this process has not
// been given before while there is such a port.
func freePort() (int, error) {
	return unusedPort(func() (int, error) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, err
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port, nil
	})
}

// unusedPort is freePort with the system's choice of a free port given.
func unusedPort(choose func() (int, error)) (int, error) {
	last := 0
	for i := 0; i < 64; i++ {
		port, err := choose()
		if err != nil {
			return 0, err
		}
		if l6, err := net.Listen("tcp", fmt.Sprintf("[::1]:%d", port)); err == nil {
			l6.Close()
		} else if errors.Is(err, errAddrInUse) || strings.Contains(err.Error(), "address already in use") {
			continue
		}
		if _, given := handedOut.LoadOrStore(port, true); !given {
			return port, nil
		}
		last = port
	}
	if last != 0 {
		return last, nil
	}
	return 0, errors.New("could not find a free loopback port")
}

var errAddrInUse = errors.New("address already in use")

// listening is the first loopback address that accepts a connection on port, "" for none.
func listening(port int, wait time.Duration) string {
	for _, host := range []string{"127.0.0.1", "::1"} {
		addr := net.JoinHostPort(host, strconv.Itoa(port))
		if c, err := net.DialTimeout("tcp", addr, wait); err == nil {
			c.Close()
			return addr
		}
	}
	return ""
}

type portInUse int

func (p portInUse) Error() string { return fmt.Sprintf("port %d is already in use", int(p)) }

// launch is how a server is started: the same for the original and every build.
type launch struct {
	args         []string
	files        string // the --fresh snapshot to start from, "" for the repository itself
	pace         time.Duration
	ready        time.Duration
	readyRequest string
	effects      *effects.Config // the --effects sinks and database commands, nil for none
	// sandbox starts it in a process.Sandbox with loopback open (`app record --sandbox`).
	sandbox bool
}

// running is a started server; stop it with stop.
type running struct {
	cmd  *exec.Cmd
	addr string
	dir  string
	log  string
	done chan struct{}
	// sinks record what the server sends out; cwd is where it runs, for --db-dump.
	sinks *effects.Sinks
	cwd   string
	repo  string
	// stopOnce makes stop run once, from the caller or from an interrupt.
	stopOnce sync.Once
}

// start starts command on port and waits until it listens (and answers the ready request).
func start(command []string, l launch, repo string, port int) (*running, error) {
	if listening(port, 100*time.Millisecond) != "" {
		return nil, portInUse(port)
	}
	dir, err := app.TempDir("server")
	if err != nil {
		return nil, err
	}
	p := strconv.Itoa(port)
	words := make([]string, len(command))
	for i, w := range command {
		words[i] = app.ResolveWord(repo, strings.ReplaceAll(w, "{port}", p))
	}
	if len(words) == 0 {
		os.RemoveAll(dir)
		return nil, errors.New("empty command")
	}
	cwd := repo
	if l.files != "" {
		cwd = filepath.Join(dir, "cwd")
		if err := app.CopyTree(l.files, cwd); err != nil {
			os.RemoveAll(dir)
			return nil, err
		}
	}
	var sinks *effects.Sinks
	if l.effects != nil {
		if sinks, err = effects.Start(l.effects); err != nil {
			os.RemoveAll(dir)
			return nil, err
		}
		if err := sinks.Reset(cwd, repo); err != nil {
			sinks.Close()
			os.RemoveAll(dir)
			return nil, err
		}
	}
	closeSinks := func() {
		if sinks != nil {
			sinks.Close()
		}
	}
	args := append([]string{}, words[1:]...)
	for _, a := range l.args {
		args = append(args, strings.ReplaceAll(a, "{port}", p))
	}
	log := filepath.Join(dir, "fallback.log")
	cmd := exec.Command(words[0], args...)
	cmd.Dir = cwd
	env := os.Environ()[:0:0]
	var sinkVars map[string]bool
	if sinks != nil {
		sinkVars = sinks.Vars()
	}
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if k != app.JournalEnv && k != app.FallbackEnv && k != "PORT" && !sinkVars[k] {
			env = append(env, kv)
		}
	}
	if sinks != nil {
		env = append(env, sinks.Env()...)
	}
	cmd.Env = append(env, "PORT="+p, app.FallbackEnv+"="+log)
	if l.sandbox {
		wrapped, err := process.Sandbox{ReadOnly: repo, Scratch: dir, Loopback: true}.Wrap(cmd)
		if err != nil {
			closeSinks()
			os.RemoveAll(dir)
			return nil, err
		}
		cmd = wrapped
	}
	stdout, err := os.Create(filepath.Join(dir, "stdout"))
	if err != nil {
		closeSinks()
		os.RemoveAll(dir)
		return nil, err
	}
	defer stdout.Close()
	stderr, err := os.Create(filepath.Join(dir, "stderr"))
	if err != nil {
		closeSinks()
		os.RemoveAll(dir)
		return nil, err
	}
	defer stderr.Close()
	cmd.Stdout, cmd.Stderr = stdout, stderr
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		closeSinks()
		os.RemoveAll(dir)
		return nil, fmt.Errorf("starting `%s`: %w", strings.Join(command, " "), err)
	}
	r := &running{cmd: cmd, dir: dir, log: log, done: make(chan struct{}), sinks: sinks, cwd: cwd, repo: repo}
	go func() { cmd.Wait(); close(r.done) }()
	track(r)
	deadline := time.Now().Add(l.ready)
	fail := func(why string) error {
		r.stop()
		data, _ := os.ReadFile(filepath.Join(dir, "stderr"))
		lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
		if len(lines) > 15 {
			lines = lines[len(lines)-15:]
		}
		tail := strings.TrimSpace(strings.Join(lines, "\n"))
		os.RemoveAll(dir)
		msg := fmt.Sprintf("`%s` %s on port %d", strings.Join(command, " "), why, port)
		if tail != "" {
			msg += ":\n" + tail
		}
		return errors.New(msg)
	}
	exited := func() string {
		select {
		case <-r.done:
			return fmt.Sprintf("exited (%s) before listening", cmd.ProcessState)
		default:
			return ""
		}
	}
	for {
		if why := exited(); why != "" {
			return nil, fail(why)
		}
		if addr := listening(port, 200*time.Millisecond); addr != "" {
			if why := exited(); why != "" {
				return nil, fail(why)
			}
			r.addr = addr
			break
		}
		if time.Now().After(deadline) {
			return nil, fail(fmt.Sprintf("did not listen within %ds", int(l.ready.Seconds())))
		}
		time.Sleep(50 * time.Millisecond)
	}
	if l.readyRequest != "" {
		if err := waitReady(r.addr, l.readyRequest, deadline); err != nil {
			r.stop()
			os.RemoveAll(dir)
			return nil, err
		}
	}
	// What the server sent while starting (and the ready probe) belongs to no case.
	r.takeEffects()
	return r, nil
}

// waitReady sends request until it answers 2xx, within the deadline.
func waitReady(addr, request string, deadline time.Time) error {
	method, path, ok := strings.Cut(request, " ")
	if !ok {
		method, path = "GET", request
	}
	probe := &Req{Method: method, Path: path}
	last := "no answer"
	for {
		budget := time.Until(deadline)
		if budget <= 0 {
			return fmt.Errorf("`%s` did not answer 2xx within the wait (%s)", request, last)
		}
		r, err := send(addr, probe, min(budget, 5*time.Second))
		switch {
		case err == nil && r.status < 300:
			return nil
		case err == nil:
			last = fmt.Sprintf("status %d", r.status)
		case !strings.HasPrefix(last, "status "):
			last = err.Error()
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// fallbacks counts the lines a front door wrote to the fallback log; -1 when it wrote none.
func (r *running) fallbacks() int {
	data, err := os.ReadFile(r.log)
	if err != nil {
		return -1
	}
	return strings.Count(string(data), "\n")
}

// stop ends the server and everything in its process group: TERM, up to five seconds, KILL.
// It is safe to call more than once and from several goroutines.
func (r *running) stop() {
	r.stopOnce.Do(func() {
		pid := r.cmd.Process.Pid
		signalGroup(pid, false)
		select {
		case <-r.done:
		case <-time.After(5 * time.Second):
		}
		signalGroup(pid, true)
		<-r.done
		waitGroupGone(pid, 5*time.Second)
		if r.sinks != nil {
			r.sinks.Close()
		}
		os.RemoveAll(r.dir)
		untrack(r)
	})
}

// live are the servers started and not stopped yet. A server runs in a process group of its own
// (so stopping it reaches what it started), which also keeps the Ctrl-C a terminal sends to
// go-anything's group from reaching it: while one runs, an interrupt or a TERM stops them all
// before go-anything exits.
var live struct {
	sync.Mutex
	servers map[*running]bool
	signals chan os.Signal
}

func track(r *running) {
	live.Lock()
	defer live.Unlock()
	if live.servers == nil {
		live.servers = map[*running]bool{}
	}
	live.servers[r] = true
	if live.signals == nil {
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		live.signals = signals
		go func() {
			if sig, ok := <-signals; ok {
				interrupted(sig)
			}
		}()
	}
}

func untrack(r *running) {
	live.Lock()
	defer live.Unlock()
	delete(live.servers, r)
	if len(live.servers) == 0 && live.signals != nil {
		signal.Stop(live.signals)
		close(live.signals)
		live.signals = nil
	}
}

// interrupted stops every running server and exits as the signal asked.
func interrupted(sig os.Signal) {
	live.Lock()
	servers := make([]*running, 0, len(live.servers))
	for r := range live.servers {
		servers = append(servers, r)
	}
	live.Unlock()
	var wg sync.WaitGroup
	for _, r := range servers {
		wg.Add(1)
		go func() { defer wg.Done(); r.stop() }()
	}
	wg.Wait()
	code := 130
	if sig == syscall.SIGTERM {
		code = 143
	}
	os.Exit(code)
}

// takeEffects is what reached the sinks since the last call, with the --db-dump; nil without
// sinks.
func (r *running) takeEffects() []byte {
	if r.sinks == nil {
		return nil
	}
	return r.sinks.Take(r.cwd, r.repo)
}

// startEphemeral starts on a free port, again when another process takes it meanwhile.
func startEphemeral(command []string, l launch, repo string) (*running, error) {
	return startPicking(command, l, repo, freePort)
}

// startPicking is startEphemeral with the port picker given.
func startPicking(command []string, l launch, repo string, pick func() (int, error)) (*running, error) {
	for attempt := 0; ; attempt++ {
		port, err := pick()
		if err != nil {
			return nil, err
		}
		r, err := start(command, l, repo, port)
		var inUse portInUse
		if errors.As(err, &inUse) && attempt < 4 {
			continue
		}
		return r, err
	}
}

// answer is what one request got: a response, or why there is none.
type answer struct {
	resp     *resp
	err      error
	fellBack *bool
	effects  []byte
}

// runAll starts the server once and sends every request in order.
func runAll(command []string, l launch, repo string, fixedPort *int, reqs []*Req, timeout time.Duration) ([]answer, error) {
	var r *running
	var err error
	if fixedPort != nil {
		r, err = start(command, l, repo, *fixedPort)
	} else {
		r, err = startEphemeral(command, l, repo)
	}
	if err != nil {
		return nil, err
	}
	defer r.stop()
	out := make([]answer, 0, len(reqs))
	for _, req := range reqs {
		before := r.fallbacks()
		res, err := send(r.addr, req, timeout)
		if l.pace > 0 {
			time.Sleep(l.pace)
		}
		var fell *bool
		if after := r.fallbacks(); after >= 0 {
			v := after > max(before, 0)
			fell = &v
		}
		out = append(out, answer{res, err, fell, r.takeEffects()})
	}
	return out, nil
}

// send sends one request as written (its path byte for byte, its headers as given, no
// compression, no redirects followed, no proxy) and reads the whole answer within timeout.
func send(addr string, req *Req, timeout time.Duration) (*resp, error) {
	body, has, err := req.bodyBytes()
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(req.Method+req.Path, "\r\n") {
		return nil, errors.New("invalid CR/LF in HTTP request line")
	}
	path, query, _ := strings.Cut(req.Path, "?")
	u := &url.URL{Scheme: "http", Host: addr, Opaque: path, RawQuery: query}
	if strings.HasPrefix(path, "//") {
		// An opaque `//x` is written as the absolute form `http://x`, another request: send the
		// path as an escaped path instead, which is written as it is when it is a valid escaping.
		decoded, err := url.PathUnescape(path)
		u = &url.URL{Scheme: "http", Host: addr, Path: decoded, RawPath: path, RawQuery: query}
		if err != nil || u.EscapedPath() != path {
			return nil, fmt.Errorf("the path %q starts with // and is not a valid escaping: it cannot be sent byte for byte", path)
		}
	}
	var reader io.Reader = http.NoBody
	if has {
		reader = bytes.NewReader(body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, req.Method, u.String(), reader)
	if err != nil {
		return nil, err
	}
	r.URL = u
	r.Host = addr
	if has {
		r.ContentLength = int64(len(body))
	}
	r.Header = http.Header{"User-Agent": {""}}
	names := make([]string, 0, len(req.Headers))
	for k := range req.Headers {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		v := req.Headers[k]
		if strings.ContainsAny(k+v, "\r\n") {
			return nil, fmt.Errorf("invalid CR/LF in HTTP header `%s`", k)
		}
		switch strings.ToLower(k) {
		case "host", "connection", "content-length", "transfer-encoding":
			continue
		case "user-agent":
			r.Header["User-Agent"] = []string{v}
			continue
		}
		r.Header[k] = []string{v}
	}
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true, DisableCompression: true},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{}
	for k, vs := range res.Header {
		headers[strings.ToLower(k)] = strings.Join(vs, ", ")
	}
	if res.ContentLength >= 0 && headers["content-length"] == "" && req.Method != "HEAD" {
		headers["content-length"] = strconv.FormatInt(res.ContentLength, 10)
	}
	if len(res.TransferEncoding) > 0 {
		headers["transfer-encoding"] = strings.Join(res.TransferEncoding, ", ")
	}
	return &resp{status: res.StatusCode, headers: headers, body: data}, nil
}
