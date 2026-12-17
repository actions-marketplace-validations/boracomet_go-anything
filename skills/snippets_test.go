package skills_test

// Every Go code snippet shown in skills/*/SKILL.md is included verbatim below so `go test ./skills`
// and `go vet ./skills` compile-check all of them against the standard library. TestEverySkillGoSnippetIsCompiled
// verifies that no Go fenced block in any SKILL.md drifts from this file.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

// --- port-http-service ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func decodeLimited(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}

func newHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

// --- port-partial-updates ---

type PatchField[T any] struct {
	Present bool
	Null    bool
	Value   T
}

func (p *PatchField[T]) UnmarshalJSON(data []byte) error {
	p.Present = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		p.Null = true
		var zero T
		p.Value = zero
		return nil
	}
	p.Null = false
	return json.Unmarshal(data, &p.Value)
}

type UserPatch struct {
	DisplayName PatchField[string] `json:"display_name"`
	Bio         PatchField[string] `json:"bio"`
	Active      PatchField[bool]   `json:"active"`
}

func applyUserPatch(cur map[string]any, p UserPatch) {
	if p.DisplayName.Present && !p.DisplayName.Null {
		cur["display_name"] = p.DisplayName.Value
	}
	if p.Bio.Present {
		if p.Bio.Null {
			cur["bio"] = nil
		} else {
			cur["bio"] = p.Bio.Value
		}
	}
	if p.Active.Present && !p.Active.Null {
		cur["active"] = p.Active.Value
	}
}

// --- port-database-layer ---

type Account struct {
	ID       int64
	Nickname *string
}

func findAccount(ctx context.Context, db *sql.DB, id int64) (*Account, error) {
	var a Account
	var nick sql.NullString
	err := db.QueryRowContext(ctx, "SELECT id, nickname FROM accounts WHERE id = ?", id).Scan(&a.ID, &nick)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if nick.Valid {
		a.Nickname = &nick.String
	}
	return &a, nil
}

func withTx(ctx context.Context, db *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// --- port-cli ---

type cliResult struct {
	ExitCode int
}

func runCLI(args []string, stdin io.Reader, stdout, stderr io.Writer) cliResult {
	fs := flag.NewFlagSet("tool", flag.ContinueOnError)
	fs.SetOutput(stderr)
	upper := fs.Bool("upper", false, "uppercase input")
	if err := fs.Parse(args); err != nil {
		return cliResult{ExitCode: 2}
	}
	src := stdin
	if fs.NArg() > 0 && fs.Arg(0) != "-" {
		f, err := os.Open(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(stderr, "open %s: %v\n", fs.Arg(0), err)
			return cliResult{ExitCode: 1}
		}
		defer f.Close()
		src = f
	}
	data, err := io.ReadAll(src)
	if err != nil {
		fmt.Fprintf(stderr, "read: %v\n", err)
		return cliResult{ExitCode: 1}
	}
	if *upper {
		data = bytes.ToUpper(data)
	}
	if _, err := stdout.Write(data); err != nil {
		fmt.Fprintf(stderr, "write: %v\n", err)
		return cliResult{ExitCode: 1}
	}
	return cliResult{ExitCode: 0}
}

// --- port-python-extension ---

func pyFloorDivMod(a, b int64) (q, r int64, err error) {
	if b == 0 {
		return 0, 0, errors.New("ZeroDivisionError: integer division or modulo by zero")
	}
	q = a / b
	r = a % b
	if r != 0 && (r < 0) != (b < 0) {
		q--
		r += b
	}
	return q, r, nil
}

func scoreBatch(items []string, fn func(string) float64) []float64 {
	out := make([]float64, len(items))
	for i, s := range items {
		out[i] = fn(s)
	}
	return out
}

// --- port-protobuf ---

type EventProtoJSON struct {
	EventID   int64  `json:"eventId,string"`
	UserID    uint64 `json:"userId,string,omitempty"`
	Retryable bool   `json:"retryable,omitempty"`
}

func decodeLengthDelimited(buf []byte) (payload, rest []byte, err error) {
	length, n := binary.Uvarint(buf)
	if n == 0 {
		return nil, nil, errors.New("truncated length varint")
	}
	if n < 0 {
		return nil, nil, errors.New("varint overflow")
	}
	rem := buf[n:]
	if length > uint64(len(rem)) {
		return nil, nil, errors.New("truncated message payload")
	}
	return rem[:length], rem[length:], nil
}

// --- port-scheduled-jobs ---

func nextDailyRun(after time.Time, hour, minute int, loc *time.Location) time.Time {
	local := after.In(loc)
	y, m, d := local.Date()
	cand := time.Date(y, m, d, hour, minute, 0, 0, loc)
	if !cand.After(local) {
		// Next calendar day at the same local wall clock, surviving 23h/25h DST days.
		cand = time.Date(y, m, d+1, hour, minute, 0, 0, loc)
	}
	return cand
}

func runPeriodic(ctx context.Context, interval time.Duration, job func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			job(ctx)
		}
	}
}

// --- port-streams ---

func streamValidUTF8(r io.Reader, emit func(string) error) error {
	var buf [4096]byte
	var carry []byte
	for {
		n, err := r.Read(buf[:])
		if n > 0 {
			chunk := append(carry, buf[:n]...)
			cut := len(chunk)
			// Back up over a trailing incomplete UTF-8 sequence (at most 3 bytes).
			for i := 1; i <= 3 && i <= len(chunk); i++ {
				tail := chunk[len(chunk)-i:]
				if utf8.RuneStart(tail[0]) {
					if !utf8.FullRune(tail) {
						cut = len(chunk) - i
					}
					break
				}
			}
			if cut > 0 {
				if emitErr := emit(string(chunk[:cut])); emitErr != nil {
					return emitErr
				}
			}
			carry = append(carry[:0], chunk[cut:]...)
		}
		if err == io.EOF {
			if len(carry) > 0 {
				return emit(string(carry))
			}
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// --- port-queue-worker ---

type QueueMsg struct {
	ID      string
	Offset  int64
	Payload string
}

type Worker struct {
	MaxAttempts int
	Processed   map[string]bool
	DLQ         []QueueMsg
	Committed   int64
}

func (w *Worker) Handle(msg QueueMsg, run func(QueueMsg) error) error {
	if w.Processed[msg.ID] {
		w.Committed = msg.Offset
		return nil
	}
	var lastErr error
	for attempt := 1; attempt <= w.MaxAttempts; attempt++ {
		if err := run(msg); err == nil {
			w.Processed[msg.ID] = true
			w.Committed = msg.Offset
			return nil
		} else {
			lastErr = err
		}
	}
	w.DLQ = append(w.DLQ, msg)
	w.Committed = msg.Offset
	return lastErr
}

// --- verify-json-ids ---

func extractExactID(raw []byte) (int64, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return 0, err
	}
	num, ok := doc["id"].(json.Number)
	if !ok {
		return 0, errors.New("missing numeric id")
	}
	return num.Int64()
}

type RecordRef struct {
	ID       int64       `json:"id"`
	StringID int64       `json:"string_id,string"`
	Raw      json.Number `json:"raw_id,omitempty"`
}

// --- verify-fallback ---

type DispatchStats struct {
	PortCalls     atomic.Int64
	FallbackCalls atomic.Int64
}

func (s *DispatchStats) Dispatch(usePort bool, portFn, origFn func() error) error {
	if usePort {
		s.PortCalls.Add(1)
		return portFn()
	}
	s.FallbackCalls.Add(1)
	return origFn()
}

func (s *DispatchStats) FallbackRate() float64 {
	p := s.PortCalls.Load()
	f := s.FallbackCalls.Load()
	if p+f == 0 {
		return 0
	}
	return float64(f) / float64(p+f)
}

// --- verify-benchmarks ---

var benchSink int

func runAllocBench(b *testing.B, input string, parse func(string) int) {
	b.ReportAllocs()
	var total int
	for b.Loop() {
		total += parse(input)
	}
	benchSink = total
}

// --- verify-child-processes ---

type ExecOutcome struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

func runSubprocess(ctx context.Context, bin string, args ...string) (ExecOutcome, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = 2 * time.Second
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	res := ExecOutcome{Stdout: outBuf.String(), Stderr: errBuf.String()}
	if err == nil {
		return res, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	return res, err
}

// --- verify-file-state ---

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func hasCaseCollision(names []string) (string, bool) {
	seen := make(map[string]string, len(names))
	for _, n := range names {
		key := strings.ToLower(filepath.Clean(n))
		if prev, ok := seen[key]; ok && prev != n {
			return prev + " vs " + n, true
		}
		seen[key] = n
	}
	return "", false
}

// --- review-migration ---

type AuditEntry struct {
	Command string `json:"command"`
	Module  string `json:"module"`
	Forced  bool   `json:"forced"`
}

func findForcedSwitches(lines [][]byte) ([]AuditEntry, error) {
	var forced []AuditEntry
	for _, line := range lines {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e AuditEntry
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, err
		}
		if e.Forced {
			forced = append(forced, e)
		}
	}
	return forced, nil
}

// --- verify-concurrency ---

type LatestState struct {
	mu    sync.Mutex
	seq   uint64
	value string
}

func (s *LatestState) Apply(seq uint64, val string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq <= s.seq {
		return false
	}
	s.seq = seq
	s.value = val
	return true
}

func (s *LatestState) Value() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.value
}

func fetchWithCancel(ctx context.Context, work func(context.Context) (string, error)) (string, error) {
	type outcome struct {
		val string
		err error
	}
	ch := make(chan outcome, 1)
	go func() {
		v, err := work(ctx)
		ch <- outcome{val: v, err: err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case out := <-ch:
		return out.val, out.err
	}
}

// Keep non-example helper references used for static analysis.
var (
	_ = newHTTPServer
	_ = findAccount
	_ = withTx
	_ = scoreBatch
	_ = runPeriodic
	_ = runAllocBench
	_ = findForcedSwitches
	_ = EventProtoJSON{}
	_ = RecordRef{}
)
