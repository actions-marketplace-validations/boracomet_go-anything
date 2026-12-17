// Package appshadow is `app shadow` (rust-anything's app_shadow.rs): a proxy in front of a
// server and a build. Every request is answered by the original; the build gets the same request
// afterwards and its answer is compared. The build's outbound HTTP and mail go to local sinks and
// its files to a fresh copy, so no side effect happens twice. Mismatches are logged as shapes,
// never values.
package appshadow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/apphttp"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/effects"
	"github.com/boracomet/go-anything/internal/mismatch"
)

const (
	// Dir is the shadow's folder inside the cases folder.
	Dir = "shadow"
	// MismatchesFile is the log of mismatches, one JSON shape per line.
	MismatchesFile = "mismatches.jsonl"
	// InputsFile holds the kept requests (`--keep`), in `app record --inputs` format.
	InputsFile = "inputs.jsonl"
)

// Event is what a running shadow reports as it goes: Listening once, then one Mismatch per
// request the build answered differently.
type Event struct {
	// Listening is the address the proxy accepts requests at; "" for a mismatch.
	Listening string
	Mismatch  *app.Failure
}

// Options are `app shadow`'s flags.
type Options struct {
	Repo string
	// Build is the command line of the build to compare.
	Build string
	// Listen is the port the proxy listens on; a free one when 0.
	Listen int
	// Upstream is `HOST:PORT` of an original that is already running; the saved command starts
	// one when "".
	Upstream string
	// PathPrefix compares only this path and its subpaths (raw path, excluding query).
	PathPrefix string
	// SampleEvery compares every Nth eligible request, starting with N. Never samples writes.
	SampleEvery *int
	// Requests stops after this many requests; nil runs until stopped.
	Requests    *int
	TimeoutSecs *uint64
	// Keep appends each mismatching request to `shadow/inputs.jsonl`.
	Keep     bool
	Progress func(Event)
	// Context ends the shadow (Ctrl-C) as if the last request was served; nil for none.
	Context context.Context
}

// Outcome is what a shadow found.
type Outcome struct {
	Requests int `json:"requests"`
	// Eligible is requests in the selected route and method scope, before sampling.
	Eligible int `json:"eligible"`
	// Selected is eligible requests selected for comparison, including failures before either side answered.
	Selected int `json:"selected"`
	// Compared is pairs of responses actually compared.
	Compared       int `json:"compared"`
	Matched        int `json:"matched"`
	OriginalErrors int `json:"original_errors"`
	BuildErrors    int `json:"build_errors"`
	// Mismatches are one per mismatching request, as shapes: the path is hashed and no value is
	// kept.
	Mismatches []app.Failure `json:"mismatches"`
	// Groups are the distinct differences among the mismatches, most requests first.
	Groups []app.Group `json:"groups,omitempty"`
	Log    string      `json:"log"`
	// Inputs are the kept requests (`--keep`), in `app record --inputs` format; "" without.
	Inputs string `json:"inputs,omitempty"`
}

// hash is FNV-1a, 64 bits, as hex.
func hash(text string) string {
	h := fnv.New64a()
	h.Write([]byte(text))
	return fmt.Sprintf("%016x", h.Sum64())
}

// sinksFor are the effects the build runs with: the saved ones, with both sinks on and no
// database commands, which would reach the original's database.
func sinksFor(saved *effects.Config) *effects.Config {
	config := &effects.Config{}
	if saved != nil {
		c := *saved
		config = &c
	}
	if !config.SMTP {
		config.SMTPParts = true
	}
	config.HTTP = true
	config.SMTP = true
	config.DBReset = nil
	config.DBDump = nil
	return config
}

// shape is a problem as its shape: where the answers part, with no value kept.
func shape(field string, at mismatch.At) app.Problem {
	at.Context = nil
	p := app.NewProblem(field, "", at)
	p.Detail = p.At.Shape() + "\n"
	return p
}

// compare is what differs between the original's answer and the build's, as shapes: status
// codes, header names, where the body first differs and its size.
func compare(norm *app.Normalizers, noisy map[string]bool, original, build *Resp) []app.Problem {
	var problems []app.Problem
	if original.Status != build.Status {
		problems = append(problems, shape("status", mismatch.At{Kind: fmt.Sprintf("%d→%d", original.Status, build.Status)}))
	}
	names := make([]string, 0, len(original.Headers))
	for k := range original.Headers {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if apphttp.IsSkippedHeader(k) {
			continue
		}
		var at mismatch.At
		actual, ok := build.Headers[k]
		switch {
		case !ok:
			at = mismatch.At{Kind: "missing key"}
		case noisy[k]:
			continue
		default:
			e, a := norm.Apply(original.Headers[k]), norm.Apply(actual)
			if app.LineMatches(e, a) {
				continue
			}
			literal, _, _ := strings.Cut(e, "[..]")
			at = mismatch.TextAt("text", literal, a)
		}
		problems = append(problems, shape("header "+k, at))
	}
	if app.Compare(norm, original.Body, build.Body, false, false) != "" {
		problems = append(problems, shape("body", app.Locate(norm, original.Body, build.Body, false, false)))
	}
	return problems
}

func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("opening %s: %w", path, err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

func upstreamAddr(text string) (string, error) {
	host, port, err := net.SplitHostPort(text)
	if err != nil {
		return "", fmt.Errorf("--upstream `%s`: give HOST:PORT: %w", text, err)
	}
	addrs, err := net.LookupHost(host)
	if err != nil {
		return "", fmt.Errorf("--upstream `%s`: give HOST:PORT: %w", text, err)
	}
	if len(addrs) == 0 {
		return "", fmt.Errorf("--upstream `%s`: no address", text)
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return "", fmt.Errorf("--upstream `%s`: give HOST:PORT: invalid port", text)
	}
	return net.JoinHostPort(addrs[0], port), nil
}

// sweepTempDirs removes the `app.TempDir(tag)` folders whose process is gone.
func sweepTempDirs(tag string) {
	if runtime.GOOS == "windows" {
		return
	}
	prefix := fmt.Sprintf("%s-app-%s-", core.Name, tag)
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		rest, ok := strings.CutPrefix(e.Name(), prefix)
		if !ok {
			continue
		}
		first, _, _ := strings.Cut(rest, "-")
		pid, err := strconv.Atoi(first)
		if err != nil || pid == os.Getpid() {
			continue
		}
		err = exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "pid=").Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.RemoveAll(filepath.Join(os.TempDir(), e.Name()))
		}
	}
}

// eligible reports whether req is in the route and method scope before sampling.
// Sampling applies to read methods only and matches whole path segments on the raw target,
// so /v1 does not select /v10 or a query containing /v1.
func eligible(req *apphttp.Req, prefix string, sampling bool) bool {
	if !sampling {
		return true
	}
	switch req.Method {
	case "GET", "HEAD", "OPTIONS":
	default:
		return false
	}
	if prefix == "" {
		return true
	}
	path, _, _ := strings.Cut(req.Path, "?")
	p := strings.TrimRight(prefix, "/")
	suffix, ok := strings.CutPrefix(path, p)
	return ok && (suffix == "" || strings.HasPrefix(suffix, "/"))
}

// Shadow runs the proxy until it has served opts.Requests requests (or its context ends).
func Shadow(opts Options) (*Outcome, error) {
	sampling := opts.PathPrefix != "" || opts.SampleEvery != nil
	every := 1
	if opts.SampleEvery != nil {
		every = *opts.SampleEvery
	}
	if every < 1 {
		return nil, errors.New("--sample-every must be at least 1")
	}
	if opts.PathPrefix != "" {
		if !strings.HasPrefix(opts.PathPrefix, "/") ||
			strings.ContainsAny(opts.PathPrefix, "?#") ||
			strings.IndexFunc(opts.PathPrefix, unicode.IsSpace) >= 0 {
			return nil, errors.New("--path-prefix must be a path beginning with / without query or fragment")
		}
	}
	if err := app.CheckTimeout(opts.TimeoutSecs); err != nil {
		return nil, err
	}
	if opts.Requests != nil && *opts.Requests < 1 {
		return nil, errors.New("--requests must be at least 1")
	}
	repo, err := filepath.Abs(opts.Repo)
	if err == nil {
		repo, err = filepath.EvalSymlinks(repo)
	}
	if err != nil {
		return nil, fmt.Errorf("no folder %s: %w", opts.Repo, err)
	}
	dir := app.Dir(repo)
	config, err := app.LoadConfig(repo)
	if err != nil {
		return nil, err
	}
	if config == nil {
		return nil, fmt.Errorf("no %s in %s: record the server first (`%s app record --http`)", app.ConfigFile, dir, core.Name)
	}
	if !config.IsServer() {
		return nil, fmt.Errorf("the recording in %s is a CLI's: `app shadow` covers servers only", dir)
	}
	httpConfig, err := apphttp.LoadConfig(config.HTTP)
	if err != nil {
		return nil, err
	}
	command, err := app.ShellSplit(opts.Build)
	if err != nil {
		return nil, err
	}
	if len(command) == 0 {
		return nil, errors.New("the build command is empty")
	}
	norm, err := app.NewNormalizers(config)
	if err != nil {
		return nil, err
	}
	secs := config.TimeoutSecs
	if opts.TimeoutSecs != nil {
		secs = *opts.TimeoutSecs
	}
	if secs < 1 {
		return nil, fmt.Errorf("--timeout must be at least 1 second (saved timeout_secs in %s is 0)", app.ConfigFile)
	}
	timeout := time.Duration(secs) * time.Second
	noisy := apphttp.NoisyHeaders(repo)
	readyRequest := ""
	if httpConfig.ReadyRequest != nil {
		readyRequest = *httpConfig.ReadyRequest
	}

	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(opts.Listen)))
	if err != nil {
		return nil, fmt.Errorf("listening on port %d: %w", opts.Listen, err)
	}
	defer listener.Close()
	var upstream string
	if opts.Upstream != "" {
		if upstream, err = upstreamAddr(opts.Upstream); err != nil {
			return nil, err
		}
	} else {
		original, err := apphttp.Start(config.Run, apphttp.Launch{Args: httpConfig.Args, Ready: httpConfig.Ready(), ReadyRequest: readyRequest}, repo, httpConfig.Port)
		if err != nil {
			return nil, fmt.Errorf("starting the original (--upstream uses one that is already running): %w", err)
		}
		defer original.Stop()
		upstream = original.Addr()
	}
	sweepTempDirs("shadow")
	scratch, err := app.TempDir("shadow")
	if err != nil {
		return nil, err
	}
	// The shadow's own folder, removed when the shadow ends.
	defer os.RemoveAll(scratch)
	snapshot, err := app.TakeSnapshot(repo, httpConfig.Fresh, filepath.Join(scratch, "files"))
	if err != nil {
		return nil, err
	}
	launch := apphttp.Launch{Args: httpConfig.Args, Files: snapshot.Path(), Ready: httpConfig.Ready(), ReadyRequest: readyRequest, Effects: sinksFor(config.Effects)}
	build, err := apphttp.Start(command, launch, repo, nil)
	if err != nil {
		return nil, fmt.Errorf("starting the build: %w", err)
	}
	defer build.Stop()

	shadowDir := filepath.Join(dir, Dir)
	if err := os.MkdirAll(shadowDir, 0o755); err != nil {
		return nil, fmt.Errorf("creating %s: %w", shadowDir, err)
	}
	outcome := &Outcome{Mismatches: []app.Failure{}, Log: filepath.Join(shadowDir, MismatchesFile)}
	if opts.Keep {
		outcome.Inputs = filepath.Join(shadowDir, InputsFile)
	}
	if opts.Progress != nil {
		opts.Progress(Event{Listening: listener.Addr().String()})
	}
	if opts.Context != nil {
		stop := context.AfterFunc(opts.Context, func() { listener.Close() })
		defer stop()
	}
	report := func(failure app.Failure, req *apphttp.Req) error {
		if err := record(outcome, failure, req); err != nil {
			return err
		}
		if opts.Progress != nil {
			opts.Progress(Event{Mismatch: &failure})
		}
		outcome.Mismatches = append(outcome.Mismatches, failure)
		return nil
	}
	for {
		client, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				break
			}
			continue
		}
		client.SetReadDeadline(time.Now().Add(timeout))
		req, err := readRequest(client)
		if err != nil {
			client.SetWriteDeadline(time.Now().Add(timeout))
			client.Write([]byte("HTTP/1.1 400 Bad Request\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
			client.Close()
			continue
		}
		outcome.Requests++
		selected := false
		if eligible(req, opts.PathPrefix, sampling) {
			outcome.Eligible++
			selected = outcome.Eligible%every == 0
		}
		if selected {
			outcome.Selected++
		}
		answer, raw, err := exchange(upstream, req, timeout)
		client.SetWriteDeadline(time.Now().Add(timeout))
		if err != nil {
			client.Write([]byte("HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"))
			client.Close()
			outcome.OriginalErrors++
			if err := report(mismatchOf(req, []app.Problem{unsent()}), req); err != nil {
				return nil, err
			}
		} else if !selected {
			client.Write(raw)
			client.Close()
		} else {
			client.Write(raw)
			client.Close()
			var problems []app.Problem
			if built, _, err := exchange(build.Addr(), req, timeout); err == nil {
				outcome.Compared++
				problems = compare(norm, noisy, answer, built)
			} else {
				outcome.BuildErrors++
				problems = []app.Problem{shape("response", mismatch.At{Kind: "no response"})}
			}
			build.DrainEffects()
			if len(problems) == 0 {
				outcome.Matched++
			} else if err := report(mismatchOf(req, problems), req); err != nil {
				return nil, err
			}
		}
		if opts.Requests != nil && outcome.Requests >= *opts.Requests {
			break
		}
	}
	outcome.Groups = app.ReplayGroups(outcome.Mismatches)
	return outcome, nil
}

// unsent is a request the original did not answer, so the build was not sent it either.
func unsent() app.Problem {
	p := shape("original", mismatch.At{Kind: "no response"})
	p.Detail = "original (no response): the build was not sent this request, so its later answers can start from another state\n"
	return p
}

func mismatchOf(req *apphttp.Req, problems []app.Problem) app.Failure {
	path := hash(req.Path)
	if problems == nil {
		problems = []app.Problem{}
	}
	return app.Failure{Case: req.Method + " " + path, Args: []string{req.Method, path}, Problems: problems}
}

// isCredential is a header the kept inputs leave out: the host (the replay sets its own) and
// everything that names who made the request. The inputs file is meant to be committed or
// handed to an agent.
func isCredential(name string) bool {
	name = strings.ToLower(name)
	switch name {
	case "host", "authorization", "proxy-authorization", "cookie", "set-cookie":
		return true
	}
	for _, word := range []string{"token", "secret", "api-key", "apikey", "session", "csrf", "password"} {
		if strings.Contains(name, word) {
			return true
		}
	}
	return false
}

// record appends the mismatch's shape to the log and, with --keep, the request to the inputs.
func record(outcome *Outcome, failure app.Failure, req *apphttp.Req) error {
	line, err := json.Marshal(failure)
	if err != nil {
		return err
	}
	if err := appendLine(outcome.Log, string(line)); err != nil {
		return err
	}
	if outcome.Inputs != "" {
		kept := *req
		kept.Headers = map[string]string{}
		for k, v := range req.Headers {
			if !isCredential(k) {
				kept.Headers[k] = v
			}
		}
		if len(kept.Headers) == 0 {
			kept.Headers = nil
		}
		line, err := json.Marshal(kept)
		if err != nil {
			return err
		}
		return appendLine(outcome.Inputs, string(line))
	}
	return nil
}
