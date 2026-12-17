package apphttp

// Offline SDK conformance scenarios for HTTP clients, ported from rust-anything's
// src/client_check.rs (MIT). Both original and candidate clients must independently
// satisfy each oracle.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// ClientCheckSuite names an offline client conformance suite.
type ClientCheckSuite string

const (
	SuiteSSE         ClientCheckSuite = "sse"
	SuiteRetry       ClientCheckSuite = "retry"
	SuiteCancel      ClientCheckSuite = "cancel"
	SuiteSchema      ClientCheckSuite = "schema"
	SuiteCredentials ClientCheckSuite = "credentials"
	SuiteMemory      ClientCheckSuite = "memory"
	SuiteTransport   ClientCheckSuite = "transport"
)

// ClientCheckSuites lists all valid suite names.
var ClientCheckSuites = []ClientCheckSuite{
	SuiteSSE,
	SuiteRetry,
	SuiteCancel,
	SuiteSchema,
	SuiteCredentials,
	SuiteMemory,
	SuiteTransport,
}

// ParseClientCheckSuite validates a suite name.
func ParseClientCheckSuite(s string) (ClientCheckSuite, error) {
	suite := ClientCheckSuite(strings.ToLower(strings.TrimSpace(s)))
	for _, valid := range ClientCheckSuites {
		if suite == valid {
			return suite, nil
		}
	}
	return "", fmt.Errorf("unknown client-check suite %q (choose sse, retry, cancel, schema, credentials, memory, or transport)", s)
}

type clientCase struct {
	input  jsonv.Value
	expect jsonv.Value
}

func mustJSONV(v any) jsonv.Value {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	val, err := jsonv.ParseUnique(data)
	if err != nil {
		panic(err)
	}
	return val
}

func clientCheckCases(suite ClientCheckSuite) []clientCase {
	var cases []clientCase
	add := func(input, expect any) {
		cases = append(cases, clientCase{input: mustJSONV(input), expect: mustJSONV(expect)})
	}
	switch suite {
	case SuiteSSE:
		// All byte boundaries, including UTF-8, CRLF, comments and an unterminated event.
		specs := []struct {
			wire   string
			events [][]string
		}{
			{
				wire:   "\uFEFF: ping\r\nevent: delta\r\ndata: 🦀\r\ndata: two\r\n\r\ndata: lost",
				events: [][]string{{"delta", "🦀\ntwo"}},
			},
			{
				wire:   "data: a\r\rdata:\n\ndata:  b\n\n",
				events: [][]string{{"message", "a"}, {"message", ""}, {"message", " b"}},
			},
		}
		for _, sp := range specs {
			for split := 1; split < len(sp.wire); split++ {
				add(
					map[string]any{"wire": sp.wire, "split": split},
					map[string]any{"events": sp.events},
				)
			}
		}
	case SuiteRetry:
		intPtr := func(n int) *int { return &n }
		specs := []struct {
			statuses []int
			after    *int
			at       []int
		}{
			{[]int{429, 503, 200}, intPtr(2), []int{0, 2000, 2200}},
			{[]int{503, 503, 503, 200}, nil, []int{0, 100, 300}},
			{[]int{400, 200}, nil, []int{0}},
			{[]int{429, 200}, intPtr(5), []int{0}},
		}
		for _, sp := range specs {
			add(
				map[string]any{
					"statuses":      sp.statuses,
					"retry_after_s": sp.after,
					"deadline_ms":   3000,
					"max_attempts":  3,
					"base_ms":       100,
				},
				map[string]any{
					"status":      sp.statuses[len(sp.at)-1],
					"attempts_ms": sp.at,
				},
			)
		}
	case SuiteCancel:
		specs := []struct {
			cancel, limit, attempts, stop int
			reason                        string
		}{
			{0, 500, 0, 0, "cancel"},
			{50, 500, 1, 50, "cancel"},
			{150, 500, 1, 150, "cancel"},
			{250, 500, 2, 250, "cancel"},
			{600, 240, 2, 240, "timeout"},
			{200, 200, 1, 200, "cancel"},
		}
		for _, sp := range specs {
			add(
				map[string]any{
					"cancel_ms":       sp.cancel,
					"deadline_ms":     sp.limit,
					"first_503_ms":    100,
					"backoff_ms":      100,
					"late_success_ms": 700,
				},
				map[string]any{
					"attempts":   sp.attempts,
					"stop_ms":    sp.stop,
					"reason":     sp.reason,
					"live_tasks": 0,
					"commits":    0,
				},
			)
		}
	case SuiteSchema:
		validDocs := []any{
			map[string]any{"id": "1", "mode": "new", "future": map[string]any{"items": []any{nil, 42}}},
			map[string]any{"id": "2", "note": nil},
			map[string]any{"id": "3", "note": "", "future": false},
		}
		for _, doc := range validDocs {
			add(map[string]any{"document": doc}, map[string]any{"forwarded": doc})
		}
		invalidDocs := []any{
			map[string]any{"id": nil},
			map[string]any{"note": "missing"},
			map[string]any{"id": 3},
		}
		for _, doc := range invalidDocs {
			add(map[string]any{"document": doc}, map[string]any{"error": "invalid_id"})
		}
	case SuiteCredentials:
		specs := []struct {
			target   string
			expected []any
		}{
			{"https://a.invalid/next", []any{"A", "A"}},
			{"https://b.invalid/next", []any{"A", nil}},
			{"https://a.invalid:8443/next", []any{"A", nil}},
			{"http://a.invalid/next", []any{"A"}},
		}
		for _, sp := range specs {
			add(
				map[string]any{
					"origin":      "https://a.invalid/start",
					"redirect":    sp.target,
					"credential":  "A",
					"next_client": "B",
				},
				map[string]any{
					"markers":        sp.expected,
					"next_client":    "B",
					"logged_markers": []any{},
				},
			)
		}
	case SuiteMemory:
		for _, chunks := range []int{64, 1024, 8192} {
			add(
				map[string]any{"chunks": chunks, "chunk_bytes": 4096, "budget_bytes": 262144},
				map[string]any{"bytes": chunks * 4096, "outstanding": 0},
			)
		}
	case SuiteTransport:
		for _, osName := range []string{"linux", "macos", "windows"} {
			wires := []struct {
				wire   string
				expect any
			}{
				{
					"HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\nX-ID: abc\r\n\r\n2\r\nok\r\n0\r\n\r\n",
					map[string]any{"status": 200, "body": "ok", "id": "abc"},
				},
				{
					"HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\nok",
					map[string]any{"error": "incomplete"},
				},
				{
					"HTTP/1.1 429 Slow\r\nContent-Length: 0\r\nx-id: xyz\r\n\r\n",
					map[string]any{"status": 429, "body": "", "id": "xyz"},
				},
			}
			for _, w := range wires {
				add(map[string]any{"os": osName, "wire": w.wire}, w.expect)
			}
		}
	}
	return cases
}

func clientCheckPlan(cases []clientCase) jsonv.Value {
	items := make([]jsonv.Value, len(cases))
	for i, c := range cases {
		items[i] = jsonv.ObjectValue(
			jsonv.Member{Key: "case", Value: mustJSONV(i + 1)},
			jsonv.Member{Key: "input", Value: c.input},
		)
	}
	return jsonv.ArrayValue(items...)
}

const maxEvidenceBytes = 1024 * 1024

func readClientEvidence(path string) (jsonv.Value, error) {
	f, err := os.Open(path)
	if err != nil {
		return jsonv.Value{}, err
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, maxEvidenceBytes+1))
	if err != nil {
		return jsonv.Value{}, err
	}
	if len(buf) > maxEvidenceBytes {
		return jsonv.Value{}, errors.New("evidence exceeds 1 MiB")
	}
	v, err := jsonv.ParseUnique(buf)
	if err != nil {
		return jsonv.Value{}, errors.New("invalid evidence JSON")
	}
	return v, nil
}

// jsonvEqual compares two JSON values structurally (order-independent object keys, exact types).
func jsonvEqual(a, b jsonv.Value) bool {
	if a.Kind() != b.Kind() {
		return false
	}
	switch a.Kind() {
	case jsonv.Null:
		return true
	case jsonv.Bool:
		return a.Bool() == b.Bool()
	case jsonv.String:
		return a.Str() == b.Str()
	case jsonv.Number:
		ai, aok := a.Int()
		bi, bok := b.Int()
		if aok && bok {
			return ai == bi
		}
		af, aokF := a.Float()
		bf, bokF := b.Float()
		return aokF && bokF && af == bf
	case jsonv.Array:
		ai, bi := a.Items(), b.Items()
		if len(ai) != len(bi) {
			return false
		}
		for i := range ai {
			if !jsonvEqual(ai[i], bi[i]) {
				return false
			}
		}
		return true
	case jsonv.Object:
		am, bm := a.Members(), b.Members()
		if len(am) != len(bm) {
			return false
		}
		for _, m := range am {
			other, ok := b.Get(m.Key)
			if !ok || !jsonvEqual(m.Value, other) {
				return false
			}
		}
		return true
	}
	return false
}

func validateClientEvidence(cases []clientCase, evidence jsonv.Value) ([]int, error) {
	if evidence.Kind() != jsonv.Array {
		return nil, errors.New("expected an array of observations")
	}
	rows := evidence.Items()
	if len(rows) != len(cases) {
		return nil, errors.New("incomplete or extra observations")
	}
	failed := []int{}
	for idx, c := range cases {
		n := idx + 1
		row := rows[idx]
		if row.Kind() != jsonv.Object || len(row.Members()) != 3 {
			return nil, fmt.Errorf("missing, reordered or changed case %d", n)
		}
		caseVal, okCase := row.Get("case")
		inputVal, okInput := row.Get("input")
		observed, okObs := row.Get("observed")
		gotN, okInt := caseVal.Int()
		if !okCase || !okInput || !okObs || !okInt || gotN != int64(n) || !jsonvEqual(inputVal, c.input) {
			return nil, fmt.Errorf("missing, reordered or changed case %d", n)
		}
		valid := true
		if budgetVal, hasBudget := c.input.Get("budget_bytes"); hasBudget {
			limit, okLimit := budgetVal.Int()
			if !okLimit || observed.Kind() != jsonv.Object {
				valid = false
			} else {
				peakVal, hasPeak := observed.Get("peak_bytes")
				peak, okPeak := peakVal.Int()
				if !hasPeak || !okPeak || peak < 4096 || peak > limit {
					valid = false
				} else {
					trimmed := make([]jsonv.Member, 0, len(observed.Members())-1)
					for _, m := range observed.Members() {
						if m.Key != "peak_bytes" {
							trimmed = append(trimmed, m)
						}
					}
					observed = jsonv.ObjectValue(trimmed...)
				}
			}
		}
		if !valid || !jsonvEqual(observed, c.expect) {
			failed = append(failed, n)
		}
	}
	return failed, nil
}

// ClientCheckReport is the JSON verdict returned when both original and candidate captures are checked.
type ClientCheckReport struct {
	Cases           int   `json:"cases"`
	OriginalFailed  []int `json:"original_failed"`
	CandidateFailed []int `json:"candidate_failed"`
	Passed          bool  `json:"passed"`
}

func canonicalPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real, nil
	}
	return abs, nil
}

// ClientCheck emits the offline plan when both original and candidate are empty, or validates
// both captures against the suite's oracle when both are provided.
// Returns raw JSON bytes (array for plan, object for comparison) and whether the check passed.
func ClientCheck(suite ClientCheckSuite, original, candidate string) ([]byte, bool, error) {
	cases := clientCheckCases(suite)
	switch {
	case original == "" && candidate == "":
		p := clientCheckPlan(cases)
		return p.Append(nil), true, nil
	case original != "" && candidate != "":
		ca, err := canonicalPath(original)
		if err != nil {
			return nil, false, err
		}
		cb, err := canonicalPath(candidate)
		if err != nil {
			return nil, false, err
		}
		if ca == cb {
			return nil, false, errors.New("provide separate captures")
		}
		evA, err := readClientEvidence(original)
		if err != nil {
			return nil, false, err
		}
		evB, err := readClientEvidence(candidate)
		if err != nil {
			return nil, false, err
		}
		left, err := validateClientEvidence(cases, evA)
		if err != nil {
			return nil, false, err
		}
		right, err := validateClientEvidence(cases, evB)
		if err != nil {
			return nil, false, err
		}
		pass := len(left) == 0 && len(right) == 0
		rep := ClientCheckReport{
			Cases:           len(cases),
			OriginalFailed:  left,
			CandidateFailed: right,
			Passed:          pass,
		}
		data, err := json.Marshal(rep)
		return data, pass, err
	default:
		return nil, false, errors.New("supply both --original and --candidate, or neither to print a plan")
	}
}

func currentTransportOS() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

// LocalTransport probes the built-in HTTP/1 client against the three loopback transport fixtures
// for the current operating system and returns their JSON array of observations.
func LocalTransport() ([]byte, error) {
	curOS := currentTransportOS()
	timeout := 5 * time.Second
	var rows []jsonv.Value
	for idx, c := range clientCheckCases(SuiteTransport) {
		osVal, _ := c.input.Get("os")
		if osVal.Str() != curOS {
			continue
		}
		wireVal, ok := c.input.Get("wire")
		if !ok || wireVal.Kind() != jsonv.String {
			return nil, errors.New("missing wire")
		}
		wire := wireVal.Str()
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		addr := ln.Addr().String()
		srvErr := make(chan error, 1)
		go func() {
			defer ln.Close()
			conn, err := ln.Accept()
			if err != nil {
				srvErr <- err
				return
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(timeout))
			if _, err := ReadRequest(conn); err != nil {
				srvErr <- err
				return
			}
			_, err = conn.Write([]byte(wire))
			srvErr <- err
		}()
		req := &Req{Method: "GET", Path: "/"}
		resp, _, exErr := ExchangeWith(addr, req, timeout, nil)
		if exErr != nil {
			// Unblock accept if client failed before connecting.
			if c2, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
				c2.Close()
			}
		}
		if err := <-srvErr; err != nil {
			return nil, fmt.Errorf("fixture server failed: %w", err)
		}
		var observed jsonv.Value
		switch {
		case exErr == nil:
			var idVal any
			if id, ok := resp.Headers["x-id"]; ok {
				idVal = id
			}
			observed = mustJSONV(map[string]any{
				"status": resp.Status,
				"id":     idVal,
				"body":   string(resp.Body),
			})
		case errors.Is(exErr, io.ErrUnexpectedEOF):
			observed = mustJSONV(map[string]any{"error": "incomplete"})
		default:
			return nil, exErr
		}
		if !jsonvEqual(observed, c.expect) {
			return nil, fmt.Errorf("local transport differs in case %d", idx+1)
		}
		rows = append(rows, jsonv.ObjectValue(
			jsonv.Member{Key: "case", Value: mustJSONV(idx + 1)},
			jsonv.Member{Key: "input", Value: c.input},
			jsonv.Member{Key: "observed", Value: observed},
		))
	}
	if len(rows) != 3 {
		return nil, errors.New("unsupported platform")
	}
	return jsonv.ArrayValue(rows...).Append(nil), nil
}
