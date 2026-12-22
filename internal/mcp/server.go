// Package mcp is the MCP server behind `go-anything mcp`: every step as a tool, for any agent.
//
// It speaks newline-delimited JSON-RPC 2.0 over stdio, as the MCP stdio transport specifies. The
// protocol surface is small (initialize, tools/list, tools/call, prompts/list, prompts/get,
// ping, progress and cancellation, plus the resources and the skills extension that serve the
// workflow skill), so it is written on the standard library, as rust-anything's server is written
// on serde_json: an SDK would bring a dependency for what is a few hundred lines, and the Go
// version this repository supports is the oldest a dependency may not outrun.
//
// Each tools/call runs on its own goroutine, so ping and notifications/cancelled are answered
// while a long call runs; one mutex lets only one goroutine write a line at a time. A cancelled
// call has the process it started killed, and the end of input waits a little for cancelled calls
// to stop.
//
// A tool is the command line command run as a child process of this executable (see tools.go):
// the two doors cannot disagree about what a step does, and a call is cancelled by killing a
// process group instead of asking every package to watch a context.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/shadow"
)

// ProtocolVersion is the newest MCP version this server speaks.
const ProtocolVersion = "2025-06-18"

var supportedProtocolVersions = []string{ProtocolVersion, "2025-03-26", "2024-11-05"}

// EnvCommandTimeout is the number of seconds after which the server stops a tool call; unset, a
// call may run an hour (a selftest takes minutes). The server reads it once, when it starts.
const EnvCommandTimeout = "GO_ANYTHING_COMMAND_TIMEOUT"

// DefaultTimeout is how long a tool call may run when EnvCommandTimeout is not set.
const DefaultTimeout = time.Hour

// cancelledGrace is how long the server, at the end of its input, waits for cancelled calls to
// stop before it exits.
const cancelledGrace = 5 * time.Second

// Config is what the server needs from the program around it.
type Config struct {
	// Exe is the go-anything executable a tool runs. Default: this program.
	Exe string
	// Version is the tool's version, for `initialize`.
	Version string
	// HasCommand says whether a command exists in this build. A tool is offered only when its
	// command does, so adding a command adds its tool by one entry in package spec and a
	// command that is later removed takes its tool with it. Nil means every command exists.
	HasCommand func(path []string) bool
	// AllowLoosening lets a call go past a check with `force` or `accept_*`; without it such a
	// call is refused with the code owner_decision_required (`mcp --allow-loosening`).
	AllowLoosening bool
	// Timeout stops a call that runs longer than this; zero means no limit.
	Timeout time.Duration
}

// Server answers MCP requests.
type Server struct {
	cfg Config

	out   io.Writer
	outMu sync.Mutex

	running   map[string]*call
	active    int        // the calls that run, a cancelled one until it stopped
	runningMu sync.Mutex // guards running and active
}

// call is one tools/call in flight.
type call struct {
	cancel    context.CancelFunc
	cancelled bool // guarded by Server.runningMu
	done      chan struct{}
}

// New makes a server.
func New(cfg Config) *Server {
	return &Server{cfg: cfg, running: map[string]*call{}}
}

// request is one JSON-RPC message from the client.
type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

// hasID reports whether the message is a request (it has an id) and not a notification.
func (r *request) hasID() bool { return len(r.ID) > 0 }

// Serve reads requests from in until it ends and writes the answers to out. It returns when every
// call has been answered or cancelled.
func (s *Server) Serve(in io.Reader, out io.Writer) error {
	s.out = out
	reader := bufio.NewReaderSize(in, 1<<20)
	var workers sync.WaitGroup
	var calls []*call
	for {
		line, refused, readErr := readRequest(reader)
		if errors.Is(refused, errTooLarge) {
			s.write(errorResponse(nil, -32600, refused.Error()))
		} else if refused != nil {
			s.write(errorResponse(nil, -32700, refused.Error()))
		} else if text := bytes.TrimSpace(line); len(text) > 0 {
			s.dispatch(text, &workers, &calls)
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return readErr
			}
			break
		}
	}
	// Calls the client did not cancel are waited for: their answers are still owed. Cancelled
	// ones get a few seconds to die, then their process group is killed again.
	s.finish(calls, &workers)
	return nil
}

func (s *Server) finish(calls []*call, workers *sync.WaitGroup) {
	allDone := make(chan struct{})
	go func() { workers.Wait(); close(allDone) }()
	var live []*call
	s.runningMu.Lock()
	for _, c := range calls {
		if !c.cancelled {
			live = append(live, c)
		}
	}
	s.runningMu.Unlock()
	for _, c := range live {
		<-c.done
	}
	select {
	case <-allDone:
	case <-time.After(cancelledGrace):
		s.runningMu.Lock()
		for _, c := range calls {
			c.cancel()
		}
		s.runningMu.Unlock()
		<-allDone
	}
}

// dispatch handles one line.
func (s *Server) dispatch(line []byte, workers *sync.WaitGroup, calls *[]*call) {
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		s.write(errorResponse(json.RawMessage("null"), -32700, "parse error: "+err.Error()))
		return
	}
	switch {
	case req.Method == "tools/call" && req.hasID():
		if refused := s.tooManyCalls(&req); refused != nil {
			s.write(refused)
			return
		}
		c := s.startCall(&req, workers)
		*calls = append(*calls, c)
	case req.Method == "notifications/cancelled":
		var params struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(req.Params, &params) == nil {
			s.cancel(string(compact(params.RequestID)))
		}
	default:
		if resp := s.handle(&req); resp != nil {
			s.write(resp)
		}
	}
}

// compact is the raw JSON of an id with no insignificant whitespace, so `1` and ` 1` are one key.
func compact(raw json.RawMessage) json.RawMessage {
	var buf bytes.Buffer
	if json.Compact(&buf, raw) != nil {
		return raw
	}
	return buf.Bytes()
}

func (s *Server) cancel(key string) {
	s.runningMu.Lock()
	c := s.running[key]
	if c != nil {
		c.cancelled = true
	}
	s.runningMu.Unlock()
	if c != nil {
		c.cancel()
	}
}

// startCall runs one tools/call on its own goroutine. A cancelled request gets no response and
// no further progress; the check and the send happen under the running lock, so a cancellation
// lands either before the response (nothing is sent) or after it (the request is already gone).
func (s *Server) startCall(req *request, workers *sync.WaitGroup) *call {
	key := string(compact(req.ID))
	ctx, cancel := context.WithCancel(context.Background())
	c := &call{cancel: cancel, done: make(chan struct{})}
	s.runningMu.Lock()
	s.running[key] = c
	s.active++
	s.runningMu.Unlock()
	workers.Add(1)
	go func() {
		defer workers.Done()
		defer close(c.done)
		defer cancel()
		token := progressToken(req.Params)
		name := toolName(req.Params)
		if token != nil {
			s.write(progress(token, 0, "running "+name))
		}
		resp := s.handleSafely(ctx, req, name)
		s.runningMu.Lock()
		s.active--
		if s.running[key] == c {
			delete(s.running, key)
		}
		cancelled := c.cancelled
		s.runningMu.Unlock()
		if cancelled {
			return
		}
		if token != nil {
			done := "finished"
			if resp == nil || resultIsError(resp) {
				done = "failed"
			}
			s.write(progress(token, 1, name+" "+done))
		}
		if resp != nil {
			s.write(resp)
		}
	}()
	return c
}

// handleSafely turns a panic in a tool into an error response instead of ending the server.
func (s *Server) handleSafely(ctx context.Context, req *request, name string) (resp map[string]any) {
	defer func() {
		if r := recover(); r != nil {
			resp = errorResponse(req.ID, -32603, fmt.Sprintf("tool `%s` panicked: %v", name, r))
		}
	}()
	return s.handleContext(ctx, req)
}

func toolName(params json.RawMessage) string {
	var p struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(params, &p)
	return p.Name
}

// progressToken is params._meta.progressToken when it is a string or an integer, as the spec
// requires.
func progressToken(params json.RawMessage) json.RawMessage {
	var p struct {
		Meta struct {
			Token json.RawMessage `json:"progressToken"`
		} `json:"_meta"`
	}
	if json.Unmarshal(params, &p) != nil || len(p.Meta.Token) == 0 {
		return nil
	}
	// `null` unmarshals into a string without an error: only a quoted token is a string.
	var asString string
	if token := compact(p.Meta.Token); len(token) > 0 && token[0] == '"' && json.Unmarshal(token, &asString) == nil {
		return p.Meta.Token
	}
	var asInt int64
	if json.Unmarshal(p.Meta.Token, &asInt) == nil && string(compact(p.Meta.Token)) == fmt.Sprint(asInt) {
		return p.Meta.Token
	}
	return nil
}

func progress(token json.RawMessage, done int, message string) map[string]any {
	return map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/progress",
		"params": map[string]any{
			"progressToken": token, "progress": done, "total": 1, "message": message,
		},
	}
}

func resultIsError(resp map[string]any) bool {
	result, ok := resp["result"].(map[string]any)
	if !ok {
		return true
	}
	isErr, _ := result["isError"].(bool)
	return isErr
}

func errorResponse(id json.RawMessage, code int, message string) map[string]any {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return map[string]any{
		"jsonrpc": "2.0", "id": id,
		"error": map[string]any{"code": code, "message": message},
	}
}

func resultResponse(id json.RawMessage, result any) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "result": result}
}

// write sends one message as one line. A write that fails (the client went away) is dropped: the
// end of input follows.
func (s *Server) write(message any) {
	data, err := json.Marshal(message)
	if err != nil {
		data, _ = json.Marshal(errorResponse(nil, -32603, "the answer cannot be written: "+err.Error()))
	}
	data = append(data, '\n')
	s.outMu.Lock()
	defer s.outMu.Unlock()
	_, _ = s.out.Write(data)
}

// Handle is the response to one JSON-RPC message, nil for a notification. It runs a tools/call to
// the end on the calling goroutine: Serve is what answers while a call runs.
func (s *Server) Handle(req json.RawMessage) map[string]any {
	var r request
	if err := json.Unmarshal(req, &r); err != nil {
		return errorResponse(nil, -32700, "parse error: "+err.Error())
	}
	return s.handleContext(context.Background(), &r)
}

func (s *Server) handle(req *request) map[string]any {
	return s.handleContext(context.Background(), req)
}

// The stateless revision 2026-07-28 (upstream #1247): a request carries its protocol version in
// `_meta` and is served without `initialize`.
const (
	statelessProtocolVersion = "2026-07-28"
	metaVersionKey           = "io.modelcontextprotocol/protocolVersion"
	metaCapabilitiesKey      = "io.modelcontextprotocol/clientCapabilities"
	metaServerInfoKey        = "io.modelcontextprotocol/serverInfo"
)

func supportedVersions() []string {
	return append([]string{statelessProtocolVersion}, supportedProtocolVersions...)
}

// statelessRefusal is the error for a stateless request whose `_meta` lacks a field the revision
// requires (-32602) or names a version this server does not speak (-32022, with the versions it does).
func statelessRefusal(id json.RawMessage, meta map[string]json.RawMessage) map[string]any {
	var version string
	if json.Unmarshal(meta[metaVersionKey], &version) != nil || version == "" {
		return errorResponse(id, -32602, "`params._meta` has no `"+metaVersionKey+"` string")
	}
	if c := strings.TrimSpace(string(meta[metaCapabilitiesKey])); !strings.HasPrefix(c, "{") {
		return errorResponse(id, -32602, "`params._meta` has no `"+metaCapabilitiesKey+"` object")
	}
	supported := supportedVersions()
	for _, v := range supported {
		if v == version {
			return nil
		}
	}
	return map[string]any{
		"jsonrpc": "2.0", "id": id,
		"error": map[string]any{
			"code": -32022, "message": "Unsupported protocol version",
			"data": map[string]any{"supported": supported, "requested": version},
		},
	}
}

func (s *Server) handleContext(ctx context.Context, req *request) map[string]any {
	if !req.hasID() {
		return nil
	}
	var params struct {
		Meta map[string]json.RawMessage `json:"_meta"`
	}
	_ = json.Unmarshal(req.Params, &params)
	_, hasVersion := params.Meta[metaVersionKey]
	stateless := req.Method != "initialize" && (req.Method == "server/discover" || hasVersion)
	if !stateless {
		return s.dispatchRequest(ctx, req, false)
	}
	if refusal := statelessRefusal(req.ID, params.Meta); refusal != nil {
		return refusal
	}
	resp := s.dispatchRequest(ctx, req, true)
	result, ok := resp["result"].(map[string]any)
	if !ok {
		if resp["result"] == nil {
			return resp
		}
		data, err := json.Marshal(resp["result"])
		if err != nil || json.Unmarshal(data, &result) != nil {
			return resp
		}
	}
	switch req.Method {
	case "tools/list", "prompts/list", "resources/list", "resources/read":
		result = fresh(result)
	}
	result["resultType"] = "complete"
	meta, _ := result["_meta"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
	}
	meta[metaServerInfoKey] = map[string]any{"name": core.Name, "version": s.cfg.Version}
	result["_meta"] = meta
	resp["result"] = result
	return resp
}

func (s *Server) dispatchRequest(ctx context.Context, req *request, stateless bool) map[string]any {
	var params map[string]json.RawMessage
	_ = json.Unmarshal(req.Params, &params)
	switch req.Method {
	case "server/discover":
		return resultResponse(req.ID, fresh(map[string]any{
			"supportedVersions": supportedVersions(),
			"capabilities":      s.capabilities(),
			"instructions":      instructions(),
		}))
	case "initialize":
		return resultResponse(req.ID, s.initialize(params))
	case "ping":
		return resultResponse(req.ID, map[string]any{})
	case "tools/list":
		return resultResponse(req.ID, map[string]any{"tools": s.tools()})
	case "tools/call":
		var name string
		_ = json.Unmarshal(params["name"], &name)
		return resultResponse(req.ID, s.callTool(ctx, name, params["arguments"]))
	case "prompts/list":
		return resultResponse(req.ID, promptList())
	case "prompts/get":
		var name string
		_ = json.Unmarshal(params["name"], &name)
		prompt, err := promptGet(name, params["arguments"])
		if err != nil {
			return errorResponse(req.ID, -32602, err.Error())
		}
		return resultResponse(req.ID, prompt)
	case "skills/list":
		return resultResponse(req.ID, fresh(map[string]any{"skills": []any{skillEntry()}}))
	case "skills/get":
		var uri string
		_ = json.Unmarshal(params["uri"], &uri)
		if uri != skillRoot+"SKILL.md" {
			return errorResponse(req.ID, -32602, fmt.Sprintf("no skill at `%s`", uri))
		}
		return resultResponse(req.ID, fresh(map[string]any{"skill": skillEntry()}))
	case "resources/list":
		return resultResponse(req.ID, map[string]any{"resources": resourceList()})
	case "resources/read":
		var uri string
		_ = json.Unmarshal(params["uri"], &uri)
		contents, ok := resourceRead(uri)
		if !ok {
			code := -32002
			if stateless {
				code = -32602
			}
			return errorResponse(req.ID, code, fmt.Sprintf("resource not found: `%s`", uri))
		}
		return resultResponse(req.ID, fresh(contents))
	}
	return errorResponse(req.ID, -32601, fmt.Sprintf("unknown method `%s`", req.Method))
}

func (s *Server) capabilities() map[string]any {
	return map[string]any{
		"tools":      map[string]any{},
		"prompts":    map[string]any{},
		"resources":  map[string]any{},
		"extensions": map[string]any{"io.modelcontextprotocol/skills": map[string]any{}},
	}
}

func (s *Server) initialize(params map[string]json.RawMessage) map[string]any {
	version := ProtocolVersion
	var asked string
	if json.Unmarshal(params["protocolVersion"], &asked) == nil {
		for _, v := range supportedProtocolVersions {
			if v == asked {
				version = v
			}
		}
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    s.capabilities(),
		"serverInfo":      map[string]any{"name": core.Name, "version": s.cfg.Version},
		"instructions":    instructions(),
	}
}

// instructions name every language the binary can record (a driver in the harness), not only
// Python and TS/JS, and the languages `shadow` refuses, as rust-anything's `initialize` does.
func instructions() string {
	recorded := core.InOrder(harness.Drivers.Languages())
	var noShadow []core.Lang
	for _, l := range recorded {
		if !shadow.Shadowers.Has(l) {
			noShadow = append(noShadow, l)
		}
	}
	step := "shadow"
	if len(noShadow) > 0 {
		step = "shadow (skip for " + core.LangList(noShadow) + ")"
	}
	return "Port " + orList(recorded) + " apps to Go, one verified piece at a time. Loop per unit: " +
		"analyze -> bridge -> record -> (port port/port.go) -> build -> diff -> " + step + " -> gate. Never mark a " +
		"port done before gate passes. `owner_decision_required` means only the user may do that: ask them. Read go/RULES.md (`rules`) before porting; when the user corrects " +
		"behavior, add it with `rules`."
}

// orList is languages as "A, B or C".
func orList(langs []core.Lang) string {
	names := make([]string, len(langs))
	for i, l := range langs {
		names[i] = l.DisplayName()
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}
