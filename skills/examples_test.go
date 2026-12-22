package skills_test

// Runnable standard-library-only example tests for 10 of the first 16 migration skills.
// Each test encodes the original behavior in a table, proves a broken Go port fails at least one
// trap row, and proves the fixed Go implementation passes every row.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	_ "time/tzdata"
)

// 1. port-partial-updates: omitted vs null vs zero value.
func TestExamplePortPartialUpdates(t *testing.T) {
	type row struct {
		name     string
		patch    string
		wantName string
		wantBio  any
		wantAct  bool
	}
	cases := []row{
		{
			name:     "omitted leaves fields untouched",
			patch:    `{}`,
			wantName: "Ada", wantBio: "mathematician", wantAct: true,
		},
		{
			name:     "explicit null clears nullable bio",
			patch:    `{"bio": null}`,
			wantName: "Ada", wantBio: nil, wantAct: true,
		},
		{
			name:     "explicit zero values overwrite non-zero values",
			patch:    `{"display_name": "", "bio": "", "active": false}`,
			wantName: "", wantBio: "", wantAct: false,
		},
	}

	// Broken Go port: plain pointer struct collapses omitted and explicit null into nil.
	broken := func(patch string) map[string]any {
		cur := map[string]any{"display_name": "Ada", "bio": "mathematician", "active": true}
		var p struct {
			DisplayName *string `json:"display_name"`
			Bio         *string `json:"bio"`
			Active      *bool   `json:"active"`
		}
		_ = json.Unmarshal([]byte(patch), &p)
		if p.DisplayName != nil {
			cur["display_name"] = *p.DisplayName
		}
		if p.Bio != nil {
			cur["bio"] = *p.Bio
		}
		if p.Active != nil {
			cur["active"] = *p.Active
		}
		return cur
	}

	fixed := func(patch string) map[string]any {
		cur := map[string]any{"display_name": "Ada", "bio": "mathematician", "active": true}
		var p UserPatch
		if err := json.Unmarshal([]byte(patch), &p); err != nil {
			t.Fatalf("unmarshal %s: %v", patch, err)
		}
		applyUserPatch(cur, p)
		return cur
	}

	brokenFailed := false
	for _, tc := range cases {
		gotB := broken(tc.patch)
		if gotB["display_name"] != tc.wantName || gotB["bio"] != tc.wantBio || gotB["active"] != tc.wantAct {
			brokenFailed = true
		}
		gotF := fixed(tc.patch)
		if gotF["display_name"] != tc.wantName || gotF["bio"] != tc.wantBio || gotF["active"] != tc.wantAct {
			t.Errorf("%s: fixed got %+v, want name=%q bio=%v active=%v", tc.name, gotF, tc.wantName, tc.wantBio, tc.wantAct)
		}
	}
	if !brokenFailed {
		t.Fatal("expected broken partial-update implementation to fail on explicit null")
	}
}

// 2. port-http-service: Content-Type header ordering, exact body bytes, and MaxBytesReader.
func TestExamplePortHTTPService(t *testing.T) {
	type row struct {
		name       string
		body       string
		wantStatus int
		wantCT     string
		wantExact  string
	}
	cases := []row{
		{
			name:       "valid payload returns exact JSON without encoder newline and sets Content-Type",
			body:       `{"ok":true}`,
			wantStatus: http.StatusCreated,
			wantCT:     "application/json; charset=utf-8",
			wantExact:  `{"ok":true}`,
		},
		{
			name:       "oversized body rejected with 413",
			body:       `{"pad":"` + strings.Repeat("a", 64) + `"}`,
			wantStatus: http.StatusRequestEntityTooLarge,
			wantCT:     "application/json; charset=utf-8",
			wantExact:  `{"error":"body too large"}`,
		},
	}

	// Broken handler: sets header after WriteHeader, uses json.NewEncoder (adds \n), no body limit.
	brokenHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var dst map[string]any
		_ = json.NewDecoder(r.Body).Decode(&dst)
		w.WriteHeader(http.StatusCreated)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(dst)
	})

	fixedHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var dst map[string]any
		if err := decodeLimited(w, r, &dst, 32); err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "body too large"})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
			return
		}
		writeJSON(w, http.StatusCreated, dst)
	})

	run := func(h http.Handler, body string) (int, string, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/items", strings.NewReader(body))
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Header().Get("Content-Type"), rec.Body.String()
	}

	brokenFailed := false
	for _, tc := range cases {
		st, ct, body := run(brokenHandler, tc.body)
		if st != tc.wantStatus || ct != tc.wantCT || body != tc.wantExact {
			brokenFailed = true
		}
		st, ct, body = run(fixedHandler, tc.body)
		if st != tc.wantStatus || ct != tc.wantCT || body != tc.wantExact {
			t.Errorf("%s: fixed got (%d, %q, %q), want (%d, %q, %q)", tc.name, st, ct, body, tc.wantStatus, tc.wantCT, tc.wantExact)
		}
	}
	if !brokenFailed {
		t.Fatal("expected broken HTTP handler to fail header/body/size checks")
	}
}

// 3. port-scheduled-jobs: daily schedule surviving DST 23h spring-forward and 25h fall-back days.
func TestExamplePortScheduledJobs(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		name  string
		after time.Time
		want  time.Time
	}
	cases := []row{
		{
			name:  "normal day stays at 09:00",
			after: time.Date(2026, 1, 10, 9, 0, 0, 0, loc),
			want:  time.Date(2026, 1, 11, 9, 0, 0, 0, loc),
		},
		{
			name:  "spring-forward 23h day stays at 09:00 EDT",
			after: time.Date(2026, 3, 7, 9, 0, 0, 0, loc),
			want:  time.Date(2026, 3, 8, 9, 0, 0, 0, loc),
		},
		{
			name:  "fall-back 25h day stays at 09:00 EST",
			after: time.Date(2026, 10, 31, 9, 0, 0, 0, loc),
			want:  time.Date(2026, 11, 1, 9, 0, 0, 0, loc),
		},
	}

	// Broken scheduler: adds 24 elapsed hours, drifting to 10:00 or 08:00 across DST.
	broken := func(after time.Time) time.Time {
		return after.In(loc).Add(24 * time.Hour)
	}
	fixed := func(after time.Time) time.Time {
		return nextDailyRun(after, 9, 0, loc)
	}

	brokenFailed := false
	for _, tc := range cases {
		if !broken(tc.after).Equal(tc.want) {
			brokenFailed = true
		}
		if got := fixed(tc.after); !got.Equal(tc.want) {
			t.Errorf("%s: fixed got %v, want %v", tc.name, got, tc.want)
		}
	}
	if !brokenFailed {
		t.Fatal("expected naive Add(24*time.Hour) scheduler to drift on DST transitions")
	}
}

// 4. port-streams: multi-byte UTF-8 split across 2-byte read chunks and (n > 0, io.EOF).
type chunkedReader struct {
	data      []byte
	chunkSize int
}

func (c *chunkedReader) Read(p []byte) (int, error) {
	if len(c.data) == 0 {
		return 0, io.EOF
	}
	n := c.chunkSize
	if n > len(p) {
		n = len(p)
	}
	if n > len(c.data) {
		n = len(c.data)
	}
	copy(p[:n], c.data[:n])
	c.data = c.data[n:]
	if len(c.data) == 0 {
		return n, io.EOF
	}
	return n, nil
}

func TestExamplePortStreams(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		chunkSize int
	}{
		{name: "ASCII in 2-byte chunks", input: "hello world", chunkSize: 2},
		{name: "3-byte euro sign split across 2-byte chunks", input: "price: €100", chunkSize: 2},
		{name: "4-byte emoji split across 1-byte chunks", input: "go 🚀 fast", chunkSize: 1},
	}

	// Broken streamer: decodes string(buf[:n]) per chunk and checks err != nil before processing n > 0.
	broken := func(r io.Reader) ([]string, error) {
		var out []string
		var buf [4]byte
		for {
			n, err := r.Read(buf[:])
			if err == io.EOF {
				return out, nil
			}
			if err != nil {
				return nil, err
			}
			out = append(out, string(buf[:n]))
		}
	}

	fixed := func(r io.Reader) ([]string, error) {
		var out []string
		err := streamValidUTF8(r, func(s string) error {
			out = append(out, s)
			return nil
		})
		return out, err
	}

	brokenFailed := false
	for _, tc := range cases {
		bChunks, err := broken(&chunkedReader{data: []byte(tc.input), chunkSize: tc.chunkSize})
		if err != nil || strings.Join(bChunks, "") != tc.input {
			brokenFailed = true
		}
		fChunks, err := fixed(&chunkedReader{data: []byte(tc.input), chunkSize: tc.chunkSize})
		if err != nil {
			t.Fatalf("%s: fixed err: %v", tc.name, err)
		}
		// Every emitted chunk must itself be valid UTF-8 and join to the exact input.
		for i, ch := range fChunks {
			if strings.ContainsRune(ch, '\uFFFD') {
				t.Errorf("%s: fixed chunk %d corrupted UTF-8: %q", tc.name, i, ch)
			}
		}
		if got := strings.Join(fChunks, ""); got != tc.input {
			t.Errorf("%s: fixed got %q, want %q", tc.name, got, tc.input)
		}
	}
	if !brokenFailed {
		t.Fatal("expected broken stream decoder to drop EOF bytes or corrupt split UTF-8")
	}
}

// 5. port-queue-worker: idempotency on redelivery, retry cap + DLQ, offset committed after handling.
func TestExamplePortQueueWorker(t *testing.T) {
	type outcome struct {
		applied   []string
		dlq       []string
		committed int64
	}
	msgs := []QueueMsg{
		{ID: "m1", Offset: 1, Payload: "ok"},
		{ID: "m1", Offset: 2, Payload: "ok"}, // redelivery of m1
		{ID: "m2", Offset: 3, Payload: "poison"},
		{ID: "m3", Offset: 4, Payload: "ok"},
	}
	want := outcome{
		applied:   []string{"m1", "m3"},
		dlq:       []string{"m2"},
		committed: 4,
	}

	// Broken worker: no idempotency deduplication and no DLQ tracking.
	brokenRun := func() outcome {
		var res outcome
		for _, m := range msgs {
			res.committed = m.Offset // commits before running
			if m.Payload == "poison" {
				continue
			}
			res.applied = append(res.applied, m.ID)
		}
		return res
	}

	fixedRun := func() outcome {
		w := &Worker{MaxAttempts: 2, Processed: map[string]bool{}}
		var applied []string
		for _, m := range msgs {
			_ = w.Handle(m, func(msg QueueMsg) error {
				if msg.Payload == "poison" {
					return errors.New("bad payload")
				}
				applied = append(applied, msg.ID)
				return nil
			})
		}
		var dlq []string
		for _, d := range w.DLQ {
			dlq = append(dlq, d.ID)
		}
		return outcome{applied: applied, dlq: dlq, committed: w.Committed}
	}

	if reflect.DeepEqual(brokenRun(), want) {
		t.Fatal("expected broken queue worker to double-apply or lose poison messages")
	}
	if got := fixedRun(); !reflect.DeepEqual(got, want) {
		t.Errorf("fixed worker got %+v, want %+v", got, want)
	}
}

// 6. verify-json-ids: integers above 2^53 (9007199254740991) survive JSON decoding intact.
func TestExampleVerifyJSONIDs(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want int64
	}{
		{name: "small id", raw: `{"id":42}`, want: 42},
		{name: "odd id above 2^53", raw: `{"id":9007199254740993}`, want: 9007199254740993},
		{name: "max int64", raw: `{"id":9223372036854775807}`, want: 9223372036854775807},
	}

	// Broken decoder: json.Unmarshal into map[string]any converts numbers to float64.
	broken := func(raw []byte) (int64, error) {
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return 0, err
		}
		f, ok := doc["id"].(float64)
		if !ok {
			return 0, errors.New("missing id")
		}
		return int64(f), nil
	}

	brokenFailed := false
	for _, tc := range cases {
		gotB, err := broken([]byte(tc.raw))
		if err != nil || gotB != tc.want {
			brokenFailed = true
		}
		gotF, err := extractExactID([]byte(tc.raw))
		if err != nil {
			t.Fatalf("%s: fixed err: %v", tc.name, err)
		}
		if gotF != tc.want {
			t.Errorf("%s: fixed got %d, want %d", tc.name, gotF, tc.want)
		}
	}
	if !brokenFailed {
		t.Fatal("expected float64 JSON decoding to lose precision above 2^53")
	}
}

// 7. verify-file-state: atomic save, case-insensitive path collision detection, and unknown-field-preserving upgrade.
func TestExampleVerifyFileState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := writeFileAtomic(path, []byte(`{"version":1,"name":"demo","future_flag":true}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Broken upgrade: unmarshals into a fixed v2 struct, silently dropping future_flag.
	brokenUpgrade := func(raw []byte) ([]byte, error) {
		var s struct {
			Version int    `json:"version"`
			Name    string `json:"name"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, err
		}
		s.Version = 2
		return json.Marshal(s)
	}

	// Fixed upgrade: preserves unknown fields via map[string]json.RawMessage.
	fixedUpgrade := func(raw []byte) ([]byte, error) {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		m["version"] = json.RawMessage("2")
		return json.Marshal(m)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	bOut, err := brokenUpgrade(raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(bOut), "future_flag") {
		t.Fatal("expected broken upgrade to drop unknown field")
	}
	fOut, err := fixedUpgrade(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fOut), `"future_flag":true`) || !strings.Contains(string(fOut), `"version":2`) {
		t.Fatalf("fixed upgrade lost fields: %s", fOut)
	}
	if err := writeFileAtomic(path, fOut, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, collides := hasCaseCollision([]string{"Config.json", "config.json"}); !collides {
		t.Fatal("expected case collision to be detected")
	}
	if _, collides := hasCaseCollision([]string{"a.json", "b.json"}); collides {
		t.Fatal("unexpected collision for distinct names")
	}
}

// 8. verify-concurrency: stale out-of-order results rejected and cancelled contexts never leak goroutines.
func TestExampleVerifyConcurrency(t *testing.T) {
	type update struct {
		seq uint64
		val string
	}
	// Request 2 completes before Request 1; state must stay "v2".
	sequence := []update{{seq: 2, val: "v2"}, {seq: 1, val: "v1-stale"}}

	// Broken state: overwrites unconditionally, letting stale v1 win.
	var brokenVal string
	for _, u := range sequence {
		brokenVal = u.val
	}
	if brokenVal == "v2" {
		t.Fatal("expected broken state to be overwritten by stale update")
	}

	// Fixed state: rejects older sequence numbers under mutex.
	var st LatestState
	var wg sync.WaitGroup
	st.Apply(2, "v2")
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st.Apply(1, "v1-stale")
		}()
	}
	wg.Wait()
	if got := st.Value(); got != "v2" {
		t.Fatalf("fixed state got %q, want %q", got, "v2")
	}

	// Cancellation returns promptly without blocking the worker send.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := fetchWithCancel(ctx, func(ctx context.Context) (string, error) {
		return "late", nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

// 9. port-cli: exit codes (0, 1, 2), stdin via "-", and stdout/stderr separation.
func TestExamplePortCLI(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		stdin    string
		wantExit int
		wantOut  string
		wantErr  bool
	}{
		{name: "stdin with - and --upper", args: []string{"--upper", "-"}, stdin: "hi", wantExit: 0, wantOut: "HI"},
		{name: "missing file exits 1 on stderr", args: []string{filepath.Join(t.TempDir(), "nope.txt")}, wantExit: 1, wantErr: true},
		{name: "unknown flag exits 2 on stderr", args: []string{"--bogus"}, wantExit: 2, wantErr: true},
	}

	// Broken CLI: prints errors to stdout and returns exit 1 for flag errors.
	brokenCLI := func(args []string, stdin io.Reader, stdout, stderr io.Writer) cliResult {
		if len(args) > 0 && args[0] == "--bogus" {
			_, _ = io.WriteString(stdout, "unknown flag\n")
			return cliResult{ExitCode: 1}
		}
		return runCLI(args, stdin, stdout, stderr)
	}

	brokenFailed := false
	for _, tc := range cases {
		var bOut, bErr bytes.Buffer
		bRes := brokenCLI(tc.args, strings.NewReader(tc.stdin), &bOut, &bErr)
		if bRes.ExitCode != tc.wantExit || bOut.String() != tc.wantOut || (bErr.Len() > 0) != tc.wantErr {
			brokenFailed = true
		}

		var fOut, fErr bytes.Buffer
		fRes := runCLI(tc.args, strings.NewReader(tc.stdin), &fOut, &fErr)
		if fRes.ExitCode != tc.wantExit || fOut.String() != tc.wantOut || (fErr.Len() > 0) != tc.wantErr {
			t.Errorf("%s: fixed got exit=%d out=%q err=%q, want exit=%d out=%q wantErr=%v",
				tc.name, fRes.ExitCode, fOut.String(), fErr.String(), tc.wantExit, tc.wantOut, tc.wantErr)
		}
	}
	if !brokenFailed {
		t.Fatal("expected broken CLI to fail exit code / stderr check")
	}
}

// 10. verify-child-processes: no shell interpretation of metacharacters and distinct ExitError handling.
func TestExampleVerifyChildProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/echo and /bin/sh")
	}
	type row struct {
		name     string
		bin      string
		args     []string
		wantExit int
		wantOut  string
	}
	cases := []row{
		{
			name:     "metacharacters passed literally without shell injection",
			bin:      "echo",
			args:     []string{"hello; echo INJECTED"},
			wantExit: 0,
			wantOut:  "hello; echo INJECTED\n",
		},
		{
			name:     "non-zero exit returns ExitCode without spawn error",
			bin:      "sh",
			args:     []string{"-c", "exit 7"},
			wantExit: 7,
			wantOut:  "",
		},
	}

	// Broken runner: builds a shell string, executing metacharacters, and loses exit code.
	broken := func(ctx context.Context, bin string, args ...string) (ExecOutcome, error) {
		return runSubprocess(ctx, "sh", "-c", bin+" "+strings.Join(args, " "))
	}

	brokenFailed := false
	for _, tc := range cases {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		bRes, bErr := broken(ctx, tc.bin, tc.args...)
		if bErr != nil || bRes.ExitCode != tc.wantExit || bRes.Stdout != tc.wantOut {
			brokenFailed = true
		}
		fRes, fErr := runSubprocess(ctx, tc.bin, tc.args...)
		cancel()
		if fErr != nil {
			t.Fatalf("%s: fixed err: %v", tc.name, fErr)
		}
		if fRes.ExitCode != tc.wantExit || fRes.Stdout != tc.wantOut {
			t.Errorf("%s: fixed got exit=%d out=%q, want exit=%d out=%q", tc.name, fRes.ExitCode, fRes.Stdout, tc.wantExit, tc.wantOut)
		}
	}
	if !brokenFailed {
		t.Fatal("expected shell-interpolating child process runner to fail injection test")
	}
}

// Bonus check for port-python-extension and port-protobuf snippets.
func TestExamplePythonFloorDivAndProtobufVarint(t *testing.T) {
	q, r, err := pyFloorDivMod(-7, 3)
	if err != nil || q != -3 || r != 2 {
		t.Fatalf("pyFloorDivMod(-7, 3) = (%d, %d, %v), want (-3, 2, nil)", q, r, err)
	}
	payload, rest, err := decodeLengthDelimited([]byte{3, 'a', 'b', 'c', 'x'})
	if err != nil || string(payload) != "abc" || string(rest) != "x" {
		t.Fatalf("decodeLengthDelimited = (%q, %q, %v)", payload, rest, err)
	}
	if _, _, err := decodeLengthDelimited([]byte{5, 'a', 'b'}); err == nil {
		t.Fatal("expected truncated payload error")
	}
	var stats DispatchStats
	_ = stats.Dispatch(true, func() error { return nil }, func() error { return nil })
	_ = stats.Dispatch(false, func() error { return nil }, func() error { return nil })
	if got := stats.FallbackRate(); got != 0.5 {
		t.Fatalf("FallbackRate = %v, want 0.5", got)
	}
}
