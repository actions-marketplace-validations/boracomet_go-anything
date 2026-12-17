package appshadow

// Replay sampled original requests through an isolated, line-oriented adapter, checking
// requests before disclosing recorded dependency replies.
// Ported from rust-anything's src/shadow_replay.rs (MIT).

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/process"
)

const (
	// ReplayLimit is the maximum bytes per JSONL frame including the trailing newline.
	ReplayLimit = 1 << 20
	// ReplayMaxEvents is the maximum number of events in one trace.
	ReplayMaxEvents = 1024
)

// Trace is one completed sampled request with its ordered dependency events and final output.
type Trace struct {
	Input  string       `json:"input"`
	Events []TraceEvent `json:"events"`
	Output string       `json:"output"`
}

// TraceEvent is either a dependency Call (Call, Request, Reply) or an intermediate Check (Check, Value).
type TraceEvent struct {
	IsCheck bool
	// Call fields (when !IsCheck)
	Call    string
	Request string
	Reply   string
	// Check fields (when IsCheck)
	Check string
	Value string
}

// MarshalJSON encodes TraceEvent as an untagged object matching rust-anything's wire format.
func (e TraceEvent) MarshalJSON() ([]byte, error) {
	if e.IsCheck {
		return json.Marshal(struct {
			Check string `json:"check"`
			Value string `json:"value"`
		}{Check: e.Check, Value: e.Value})
	}
	return json.Marshal(struct {
		Call    string `json:"call"`
		Request string `json:"request"`
		Reply   string `json:"reply"`
	}{Call: e.Call, Request: e.Request, Reply: e.Reply})
}

func decodeTraceFromValue(v jsonv.Value) (Trace, error) {
	if v.Kind() != jsonv.Object {
		return Trace{}, errors.New("trace must be a JSON object")
	}
	members := v.Members()
	if len(members) != 3 {
		return Trace{}, errors.New("trace must have input, events, and output")
	}
	inputVal, okIn := v.Get("input")
	eventsVal, okEv := v.Get("events")
	outputVal, okOut := v.Get("output")
	if !okIn || !okEv || !okOut ||
		inputVal.Kind() != jsonv.String ||
		eventsVal.Kind() != jsonv.Array ||
		outputVal.Kind() != jsonv.String {
		return Trace{}, errors.New("invalid trace fields")
	}
	items := eventsVal.Items()
	events := make([]TraceEvent, 0, len(items))
	for _, item := range items {
		if item.Kind() != jsonv.Object {
			return Trace{}, errors.New("event must be an object")
		}
		ms := item.Members()
		switch len(ms) {
		case 3:
			callV, ok1 := item.Get("call")
			reqV, ok2 := item.Get("request")
			repV, ok3 := item.Get("reply")
			if !ok1 || !ok2 || !ok3 ||
				callV.Kind() != jsonv.String ||
				reqV.Kind() != jsonv.String ||
				repV.Kind() != jsonv.String {
				return Trace{}, errors.New("invalid call event")
			}
			events = append(events, TraceEvent{
				Call:    callV.Str(),
				Request: reqV.Str(),
				Reply:   repV.Str(),
			})
		case 2:
			chkV, ok1 := item.Get("check")
			valV, ok2 := item.Get("value")
			if !ok1 || !ok2 ||
				chkV.Kind() != jsonv.String ||
				valV.Kind() != jsonv.String {
				return Trace{}, errors.New("invalid check event")
			}
			events = append(events, TraceEvent{
				IsCheck: true,
				Check:   chkV.Str(),
				Value:   valV.Str(),
			})
		default:
			return Trace{}, errors.New("invalid event fields")
		}
	}
	return Trace{
		Input:  inputVal.Str(),
		Events: events,
		Output: outputVal.Str(),
	}, nil
}

// Validate checks that the trace has at least one dependency call, fits within ReplayMaxEvents,
// and has non-blank names for every event.
func (t *Trace) Validate() error {
	if len(t.Events) > ReplayMaxEvents {
		return errors.New("expected a dependency call")
	}
	hasCall := false
	for _, ev := range t.Events {
		name := ev.Call
		if ev.IsCheck {
			name = ev.Check
		} else {
			hasCall = true
		}
		if strings.TrimSpace(name) == "" {
			return errors.New("missing event name")
		}
	}
	if !hasCall {
		return errors.New("expected a dependency call")
	}
	return nil
}

// WriteLine validates and serializes the trace as one newline-terminated JSON line under ReplayLimit.
func (t *Trace) WriteLine(w io.Writer) error {
	if err := t.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	if len(data) >= ReplayLimit {
		return errors.New("trace too large")
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
}

// ReplayFailure describes the first divergence or process error encountered during shadow replay.
type ReplayFailure struct {
	Case               int    `json:"case"`
	Step               int    `json:"step"`
	Reason             string `json:"reason"`
	FirstDifferentByte *int   `json:"first_different_byte,omitempty"`
}

// ReplayReport is the machine-readable JSON output of `app shadow-replay`.
type ReplayReport struct {
	Cases       int             `json:"cases"`
	Matched     int             `json:"matched"`
	RepliesSent int             `json:"replies_sent"`
	Failures    []ReplayFailure `json:"failures"`
}

func readReplayLine(r *bufio.Reader) ([]byte, error) {
	var out []byte
	for len(out) < ReplayLimit {
		b, err := r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				if len(out) == 0 {
					return nil, nil
				}
				return nil, errors.New("missing trailing newline")
			}
			return nil, err
		}
		out = append(out, b)
		if b == '\n' {
			return out, nil
		}
	}
	return nil, errors.New("line exceeds limit")
}

type replaySession struct {
	caseNum  int
	step     int
	progress *atomic.Int64
}

func (s *replaySession) fail(reason string) *ReplayFailure {
	return &ReplayFailure{Case: s.caseNum, Step: s.step, Reason: reason}
}

func (s *replaySession) compare(name, expected string, got jsonv.Value, ok bool) *ReplayFailure {
	if !ok || got.Kind() != jsonv.String {
		return s.fail("protocol")
	}
	actual := got.Str()
	if expected == actual {
		return nil
	}
	diff := 0
	for diff < len(expected) && diff < len(actual) && expected[diff] == actual[diff] {
		diff++
	}
	f := s.fail(name)
	f.FirstDifferentByte = &diff
	return f
}

func writeFrame(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if _, err := w.Write(data); err != nil {
		return err
	}
	if flusher, ok := w.(interface{ Flush() error }); ok {
		return flusher.Flush()
	}
	return nil
}

func (s *replaySession) dialog(trace *Trace, input io.WriteCloser, output *bufio.Reader) *ReplayFailure {
	if err := writeFrame(input, map[string]string{"input": trace.Input}); err != nil {
		return s.fail("input")
	}
	for step := 0; step <= len(trace.Events); step++ {
		s.step = step + 1
		raw, err := readReplayLine(output)
		if err != nil {
			return s.fail("invalid frame")
		}
		if raw == nil {
			return s.fail("missing frame")
		}
		val, err := jsonv.ParseUnique(raw)
		if err != nil {
			return s.fail("invalid frame")
		}
		if val.Kind() != jsonv.Object {
			return s.fail("protocol")
		}
		wantFields := 1
		if step < len(trace.Events) {
			wantFields = 2
		}
		if len(val.Members()) != wantFields {
			return s.fail("unexpected fields")
		}
		if step < len(trace.Events) {
			ev := trace.Events[step]
			if !ev.IsCheck {
				cv, okC := val.Get("call")
				if f := s.compare("call", ev.Call, cv, okC); f != nil {
					return f
				}
				rv, okR := val.Get("request")
				if f := s.compare("request", ev.Request, rv, okR); f != nil {
					return f
				}
				if err := writeFrame(input, map[string]string{"reply": ev.Reply}); err != nil {
					return s.fail("reply")
				}
				s.progress.Add(1)
			} else {
				kv, okK := val.Get("check")
				if f := s.compare("checkpoint", ev.Check, kv, okK); f != nil {
					return f
				}
				vv, okV := val.Get("value")
				if f := s.compare("value", ev.Value, vv, okV); f != nil {
					return f
				}
			}
		} else {
			ov, okO := val.Get("output")
			if f := s.compare("output", trace.Output, ov, okO); f != nil {
				return f
			}
		}
	}
	_ = input.Close()
	if _, err := output.Peek(1); !errors.Is(err, io.EOF) {
		return s.fail("extra output")
	}
	return nil
}

func makeAdapterCmd(args []string, scratch string, isolated bool) (*exec.Cmd, error) {
	cmd := exec.Command(args[0], args[1:]...)
	env := make([]string, 0, 3)
	for _, key := range []string{"PATH", "SystemRoot", "WINDIR"} {
		if val, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+val)
		}
	}
	cmd.Env = env
	if !isolated {
		var err error
		cmd, err = process.Sandbox{
			ReadOnly: ".",
			Scratch:  scratch,
			Loopback: false,
		}.Wrap(cmd)
		if err != nil {
			return nil, err
		}
	}
	setReplayGroup(cmd)
	return cmd, nil
}

func runReplayCase(caseNum int, trace *Trace, args []string, scratch string, isolated bool, timeout time.Duration) (int, *ReplayFailure) {
	progress := &atomic.Int64{}
	state := &replaySession{caseNum: caseNum, step: 0, progress: progress}
	cmd, err := makeAdapterCmd(args, scratch, isolated)
	if err != nil {
		return 0, state.fail("launch")
	}
	cmd.Stderr = nil
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return 0, state.fail("launch")
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, state.fail("launch")
	}
	if err := cmd.Start(); err != nil {
		return 0, state.fail("launch")
	}

	type dialogResult struct {
		count int
		fail  *ReplayFailure
	}
	ch := make(chan dialogResult, 1)
	start := time.Now()
	go func() {
		f := state.dialog(trace, stdin, bufio.NewReader(stdout))
		ch <- dialogResult{count: int(progress.Load()), fail: f}
	}()

	procFail := func(reason string) *ReplayFailure {
		return &ReplayFailure{Case: caseNum, Step: 0, Reason: reason}
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case res := <-ch:
		if res.fail != nil {
			_ = stdin.Close()
			_ = stdout.Close()
			killReplayGroup(cmd)
			_ = cmd.Wait()
			return res.count, res.fail
		}
		waitCh := make(chan error, 1)
		go func() { waitCh <- cmd.Wait() }()
		left := timeout - time.Since(start)
		if left <= 0 {
			killReplayGroup(cmd)
			<-waitCh
			return res.count, procFail("timeout")
		}
		waitTimer := time.NewTimer(left)
		defer waitTimer.Stop()
		select {
		case err := <-waitCh:
			if err != nil {
				return res.count, procFail("exit")
			}
			return res.count, nil
		case <-waitTimer.C:
			killReplayGroup(cmd)
			<-waitCh
			return res.count, procFail("timeout")
		}
	case <-timer.C:
		sent := int(progress.Load())
		_ = stdin.Close()
		_ = stdout.Close()
		killReplayGroup(cmd)
		_ = cmd.Wait()
		return sent, procFail("timeout")
	}
}

// ShadowReplayOptions configures `app shadow-replay`.
type ShadowReplayOptions struct {
	Build              string
	Timeout            time.Duration
	ExternallyIsolated bool
	Expected           *int
}

// ShadowReplay consumes newline-terminated JSONL traces from r one at a time, running the adapter
// command per case and stopping on the first divergence or error.
func ShadowReplay(r io.Reader, opts ShadowReplayOptions) (*ReplayReport, error) {
	args, err := app.ShellSplit(opts.Build)
	if err != nil {
		return nil, err
	}
	if len(args) == 0 || opts.Timeout <= 0 || (opts.Expected != nil && *opts.Expected == 0) {
		return nil, errors.New("expected a command, positive timeout and positive case count")
	}
	scratch, err := app.TempDir("dependency-replay")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)

	// Verify sandbox availability up front when isolation is enabled.
	if !opts.ExternallyIsolated {
		if _, err := makeAdapterCmd(args, scratch, false); err != nil {
			return nil, err
		}
	}

	br := bufio.NewReader(r)
	report := &ReplayReport{Failures: []ReplayFailure{}}
	for {
		raw, err := readReplayLine(br)
		if err != nil {
			return nil, fmt.Errorf("trace must be newline-terminated and at most 1 MiB: %w", err)
		}
		if raw == nil {
			break
		}
		report.Cases++
		if opts.Expected != nil && report.Cases > *opts.Expected {
			return nil, errors.New("extra trace")
		}
		val, err := jsonv.ParseUnique(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid trace at case %d", report.Cases)
		}
		trace, err := decodeTraceFromValue(val)
		if err != nil {
			return nil, fmt.Errorf("invalid trace at case %d", report.Cases)
		}
		if err := trace.Validate(); err != nil {
			return nil, err
		}
		sent, fail := runReplayCase(report.Cases, &trace, args, scratch, opts.ExternallyIsolated, opts.Timeout)
		report.RepliesSent += sent
		if fail != nil {
			report.Failures = append(report.Failures, *fail)
			return report, nil
		}
		report.Matched++
	}
	if report.Cases == 0 || (opts.Expected != nil && report.Cases != *opts.Expected) {
		return nil, errors.New("empty or incomplete trace set")
	}
	return report, nil
}

// TraceCapture records one approved, sanitized request on the producer side without blocking the
// live response or publishing partial traces on overflow.
type TraceCapture struct {
	input     string
	events    []TraceEvent
	remaining int
	overflow  bool
}

// NewTraceCapture starts a capture for one request input within ReplayLimit.
func NewTraceCapture(input string) *TraceCapture {
	if len(input) > ReplayLimit {
		return &TraceCapture{input: input, overflow: true}
	}
	return &TraceCapture{input: input, remaining: ReplayLimit - len(input)}
}

func (c *TraceCapture) reserve(fields ...string) bool {
	if c.overflow || len(c.events) >= ReplayMaxEvents {
		c.overflow = true
		return false
	}
	for _, f := range fields {
		if len(f) > c.remaining {
			c.overflow = true
			return false
		}
		c.remaining -= len(f)
	}
	return true
}

// Check records an intermediate checkpoint value.
func (c *TraceCapture) Check(check, value string) {
	if !c.reserve(check, value) {
		return
	}
	c.events = append(c.events, TraceEvent{IsCheck: true, Check: check, Value: value})
}

// Call runs the real dependency exactly once and records its request and reply.
func (c *TraceCapture) Call(name, request string, once func() string) string {
	reply := once()
	c.RecordReply(name, request, reply)
	return reply
}

// RecordReply records a dependency call whose reply was already obtained.
func (c *TraceCapture) RecordReply(name, request, reply string) {
	if !c.reserve(name, request, reply) {
		return
	}
	c.events = append(c.events, TraceEvent{Call: name, Request: request, Reply: reply})
}

// Submit serializes the trace and tries a non-blocking send to queue.
func (c *TraceCapture) Submit(output string, queue chan<- []byte) error {
	if c.overflow || len(output) > c.remaining {
		return errors.New("capture exceeds budget")
	}
	var buf strings.Builder
	trace := Trace{Input: c.input, Events: c.events, Output: output}
	if err := trace.WriteLine(&buf); err != nil {
		return err
	}
	select {
	case queue <- []byte(buf.String()):
		return nil
	default:
		return errors.New("capture queue full or disconnected")
	}
}
