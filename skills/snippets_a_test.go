package skills_test

// The Go code of the second set of guides, verbatim, so that `go test ./skills` and `go vet ./skills`
// compile it. TestEverySkillGoSnippetIsCompiled fails when a guide and this file differ, and
// examples_a_test.go runs the code.

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"iter"
	"maps"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// --- decide-what-to-port ---

// PortEstimate holds what a profile of the original and one timed crossing tell you.
type PortEstimate struct {
	Total    time.Duration // the whole workload, waiting included
	Hot      time.Duration // inclusive time of the function you would port
	Calls    int           // how often a caller would cross into Go
	Crossing time.Duration // one call through the wrapper with its real arguments
	Factor   float64       // how much faster the body is in Go; 1 until you have measured it
}

// After predicts the run with the function in Go.
func (e PortEstimate) After() time.Duration {
	body := time.Duration(float64(e.Hot) / e.Factor)
	return e.Total - e.Hot + time.Duration(e.Calls)*e.Crossing + body
}

// Ceiling is the best speedup of the whole run, as if the body took no time at all.
func (e PortEstimate) Ceiling() float64 {
	left := e.Total - e.Hot + time.Duration(e.Calls)*e.Crossing
	return float64(e.Total) / float64(left)
}

// --- review-language-pitfalls ---

// jsRound is Math.round: halves go up, so -2.5 gives -2. math.Round gives -3.
func jsRound(x float64) float64 {
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	if r == 0 {
		return math.Copysign(0, x) // Math.round(-0.2) is -0
	}
	return r
}

// jsShiftLeft is `x << n`, as in Java: the count wraps at 32. Go would shift every bit out.
func jsShiftLeft(x, n int32) int32 {
	return x << (uint32(n) & 31)
}

// utf16Slice is s.substring(start, end) for start <= end, counted in UTF-16 units.
func utf16Slice(s string, start, end int) string {
	units := utf16.Encode([]rune(s))
	start = min(max(start, 0), len(units))
	end = min(max(end, start), len(units))
	return string(utf16.Decode(units[start:end]))
}

// --- fix-mismatches ---

// shrink drops characters from a failing input for as long as it still fails.
func shrink(input string, fails func(string) bool) string {
	cur := []rune(input)
	for size := max(len(cur)/2, 1); size > 0; {
		removed := false
		for i := 0; i+size <= len(cur); {
			// Concat copies. append(cur[:i], ...) would overwrite cur while it is still needed.
			shorter := slices.Concat(cur[:i], cur[i+size:])
			if fails(string(shorter)) {
				cur, removed = shorter, true
			} else {
				i += size
			}
		}
		if !removed {
			size /= 2
		}
	}
	return string(cur)
}

// --- verify-aliasing ---

type CartLine struct {
	SKU   string
	Cents int64
	Tags  []string
}

// withGift returns lines plus one more. The third index leaves no spare capacity,
// so append must copy instead of writing over what follows in the caller's array.
func withGift(lines []CartLine, gift CartLine) []CartLine {
	return append(lines[:len(lines):len(lines)], gift)
}

// discount changes the caller's lines, as the original does with its objects.
func discount(lines []CartLine, percent int64) {
	for i := range lines {
		lines[i].Cents -= lines[i].Cents * percent / 100
	}
}

// snapshot shares nothing with lines, not even the tags.
func snapshot(lines []CartLine) []CartLine {
	out := slices.Clone(lines)
	for i := range out {
		out[i].Tags = slices.Clone(out[i].Tags)
	}
	return out
}

// copyFromC copies n bytes that C owns. Call it before the library may free or reuse them.
func copyFromC(p *byte, n int) []byte {
	return bytes.Clone(unsafe.Slice(p, n))
}

// --- verify-recording ---

// InputLine is one line of a record --inputs file.
type InputLine struct {
	Fn   string `json:"fn"`
	Args []any  `json:"args"` // never nil: "args" must be an array, also for no arguments
}

// boundaryCases writes a call just under, on and just over every limit of a one-argument function.
func boundaryCases(w io.Writer, fn string, limits ...int64) error {
	enc := json.NewEncoder(w)
	for _, limit := range limits {
		for _, v := range []int64{limit - 1, limit, limit + 1} {
			if err := enc.Encode(InputLine{Fn: fn, Args: []any{v}}); err != nil {
				return err
			}
		}
	}
	return nil
}

// --- follow-the-original ---

// answersByInput splits each line of a cases.jsonl into what went in and what came out.
// RawMessage keeps every digit: decoding to any would round integers above 2^53.
func answersByInput(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	for dec := json.NewDecoder(r); ; {
		var answer map[string]json.RawMessage
		if err := dec.Decode(&answer); err == io.EOF {
			return out, nil
		} else if err != nil {
			return nil, err
		}
		input := map[string]json.RawMessage{}
		for _, key := range []string{"fn", "args", "kwargs", "class", "ctor", "calls"} {
			if v, ok := answer[key]; ok {
				input[key] = v
				delete(answer, key)
			}
		}
		in, _ := json.Marshal(input) // cannot fail: both hold JSON that was just decoded
		got, _ := json.Marshal(answer)
		out[string(in)] = string(got)
	}
}

// changedAnswers returns the inputs that both recordings hold with a different answer.
func changedAnswers(before, after map[string]string) []string {
	var changed []string
	for input, answer := range before {
		if now, ok := after[input]; ok && now != answer {
			changed = append(changed, input)
		}
	}
	slices.Sort(changed)
	return changed
}

// --- port-reports ---

// divRound divides and rounds halves away from zero, or to even when halfEven is set. d must be positive.
func divRound(n, d int64, halfEven bool) int64 {
	q, r := n/d, n%d
	up := int64(1)
	if n < 0 {
		r, up = -r, -1
	}
	// r > d-r is 2*r > d without the overflow.
	if r > d-r || r == d-r && (!halfEven || q%2 != 0) {
		q += up
	}
	return q
}

// formatCents prints 123456 as "1,234.56" (group ",", point ".") or "1.234,56" (group ".", point ",").
func formatCents(cents int64, group, point string) string {
	sign, abs := "", uint64(cents)
	if cents < 0 {
		sign, abs = "-", -abs // two's complement, right for math.MinInt64 too
	}
	whole := strconv.FormatUint(abs/100, 10)
	var b strings.Builder
	for i, digit := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(group)
		}
		b.WriteRune(digit)
	}
	return fmt.Sprintf("%s%s%s%02d", sign, b.String(), point, abs%100)
}

// --- shadow-before-switch ---

// ShadowQueue takes comparisons off the request path. Submit never waits.
type ShadowQueue struct {
	jobs    chan func()
	Dropped atomic.Int64
}

func NewShadowQueue(depth int) *ShadowQueue {
	q := &ShadowQueue{jobs: make(chan func(), depth)}
	go func() {
		for job := range q.jobs {
			job()
		}
	}()
	return q
}

func (q *ShadowQueue) Submit(job func()) bool {
	select {
	case q.jobs <- job:
		return true
	default:
		q.Dropped.Add(1)
		return false
	}
}

// inSample picks the same keys in every process and after every restart.
func inSample(key string, percent uint32) bool {
	h := fnv.New32a()
	_, _ = io.WriteString(h, key)
	return h.Sum32()%100 < percent
}

// --- port-server-sent-events ---

// writeSSE sends one event and flushes it.
func writeSSE(w http.ResponseWriter, id, event, data string) error {
	if strings.ContainsAny(id+event, "\r\n") {
		return errors.New("line break in an SSE id or event name")
	}
	data = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(data)
	msg := "data: " + strings.ReplaceAll(data, "\n", "\ndata: ") + "\n\n"
	if event != "" {
		msg = "event: " + event + "\n" + msg
	}
	if id != "" {
		msg = "id: " + id + "\n" + msg
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Second)) // not every writer supports one
	if _, err := io.WriteString(w, msg); err != nil {
		return err
	}
	return rc.Flush()
}

type SSEEvent struct{ Type, Data, ID string }

// readSSE calls emit for each complete event and fails when one grows past maxEvent bytes.
func readSSE(r io.Reader, maxEvent int, emit func(SSEEvent) error) error {
	br := bufio.NewReader(r)
	if bom, _ := br.Peek(3); string(bom) == "\ufeff" {
		_, _ = br.Discard(3)
	}
	var line, data []byte
	var typ, id string
	for afterCR := false; ; {
		c, err := br.ReadByte()
		if err == io.EOF {
			return nil // what has no blank line yet is dropped
		} else if err != nil {
			return err
		}
		secondHalf := c == '\n' && afterCR
		afterCR = c == '\r'
		switch {
		case secondHalf: // of CRLF
		case c != '\n' && c != '\r':
			if line = append(line, c); len(line)+len(data) > maxEvent {
				return errors.New("SSE event too large")
			}
		case len(line) == 0:
			if len(data) > 0 { // every data line left a \n, so a bare "data:" counts
				if err := emit(SSEEvent{Type: cmp.Or(typ, "message"), Data: string(data[:len(data)-1]), ID: id}); err != nil {
					return err
				}
			}
			data, typ = data[:0], ""
		default:
			name, value, _ := strings.Cut(string(line), ":")
			value, line = strings.TrimPrefix(value, " "), line[:0] // one space, not all of them
			switch name {
			case "data":
				data = append(append(data, value...), '\n')
			case "event":
				typ = value
			case "id":
				id = value // stays set for the events after this one
			}
		}
	}
}

// --- port-retries ---

// RetryPolicy: Attempts counts the first call too, and the delay doubles from Base up to Max.
type RetryPolicy struct {
	Attempts  int
	Base, Max time.Duration
	Jitter    func(time.Duration) time.Duration
}

// Do calls try until the answer is final, and returns the last answer as it is.
func (p RetryPolicy) Do(ctx context.Context, try func(context.Context) (*http.Response, error)) (*http.Response, error) {
	for attempt, delay := 1, p.Base; ; attempt, delay = attempt+1, min(delay*2, p.Max) {
		resp, err := try(ctx)
		final := err == nil && resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500
		if final || attempt >= p.Attempts || ctx.Err() != nil {
			return resp, err
		}
		wait := p.Jitter(delay)
		if err == nil {
			wait = retryAfter(resp.Header.Get("Retry-After"), time.Now(), wait)
		}
		if end, ok := ctx.Deadline(); ok && time.Until(end) <= wait {
			return resp, err // no time for another try: hand back what we have
		}
		if err == nil {
			_, _ = io.CopyN(io.Discard, resp.Body, 64<<10)
			_ = resp.Body.Close()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// retryAfter reads both forms of the header, seconds and an HTTP date, or gives otherwise.
func retryAfter(value string, now time.Time, otherwise time.Duration) time.Duration {
	if secs, err := strconv.ParseUint(value, 10, 31); err == nil {
		return time.Duration(secs) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(at.Sub(now), 0)
	}
	return otherwise
}

// RetryBudget allows one retry for every Per calls, and saves up at most Max of them.
type RetryBudget struct {
	Per, Max int
	mu       sync.Mutex
	calls    int
}

// Allow is asked before each send. A first call always goes out and pays towards a retry.
func (b *RetryBudget) Allow(retry bool) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !retry {
		b.calls = min(b.calls+1, b.Per*b.Max)
		return true
	}
	if b.calls < b.Per {
		return false
	}
	b.calls -= b.Per
	return true
}

// --- port-cancellation ---

func placeOrder(ctx context.Context, charge, save func(context.Context) error) error {
	if err := charge(ctx); err != nil {
		return err
	}
	// Charged: the client leaving must not stop the write any more, only this limit may.
	keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return save(keep)
}

// runAll runs every job, cancels the rest at the first error, and returns when all have ended.
func runAll(ctx context.Context, jobs ...func(context.Context) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var wg sync.WaitGroup
	for _, job := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := job(ctx); err != nil {
				cancel(err) // the first cause wins, later ones are ignored
			}
		}()
	}
	wg.Wait()
	return context.Cause(ctx)
}

// stopReason says why a call ended early: "cancel", "timeout", or "" for an ordinary error.
func stopReason(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "cancel"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return ""
}

// --- verify-schema-evolution ---

// Ticket checks the fields this build knows and carries all the others along.
type Ticket struct {
	ID     string
	fields map[string]json.RawMessage
}

func (t *Ticket) UnmarshalJSON(raw []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	var id *string
	if err := json.Unmarshal(fields["id"], &id); err != nil || id == nil {
		return errors.New("invalid_id") // missing, null and 3 are all refused
	}
	t.ID, t.fields = *id, fields
	return nil
}

func (t Ticket) MarshalJSON() ([]byte, error) { return json.Marshal(t.fields) }

// Set changes one field and leaves the rest as it was received.
func (t *Ticket) Set(name string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	t.fields = maps.Clone(t.fields)
	t.fields[name] = raw
	return nil
}

type Status string

const (
	StatusOpen   Status = "open"
	StatusClosed Status = "closed"
)

// CanEdit names the statuses that allow it, so one this build does not know never does.
func (s Status) CanEdit() bool { return s == StatusOpen }

// Known tells an old reader that it is looking at new data, for a log line or a metric.
func (s Status) Known() bool { return s == StatusOpen || s == StatusClosed }

// --- verify-credential-scope ---

// keepOrigin follows redirects, but sends the secret headers to the first origin only.
func keepOrigin(secretHeaders ...string) func(*http.Request, []*http.Request) error {
	return func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		first := via[0].URL
		if first.Scheme == "https" && next.URL.Scheme != "https" {
			return errors.New("refused a redirect from https to " + next.URL.Scheme)
		}
		for _, hop := range append(via[1:len(via):len(via)], next) {
			if hop.URL.Scheme != first.Scheme || hop.URL.Host != first.Host {
				for _, name := range secretHeaders {
					next.Header.Del(name)
				}
			}
		}
		return nil
	}
}

// Secret holds a value that no formatting verb, logger or encoder can print.
type Secret struct{ reveal func() string }

func NewSecret(value string) Secret { return Secret{func() string { return value }} }

func (s Secret) Reveal() string               { return s.reveal() }
func (s Secret) String() string               { return "[secret]" }
func (s Secret) MarshalText() ([]byte, error) { return []byte("[secret]"), nil }

// --- verify-stream-memory ---

// LiveBytes counts what is in flight and remembers the highest count.
type LiveBytes struct{ now, peak atomic.Int64 }

func (l *LiveBytes) Add(n int64) {
	now := l.now.Add(n)
	for peak := l.peak.Load(); now > peak && !l.peak.CompareAndSwap(peak, now); {
		peak = l.peak.Load()
	}
}

// pump reads chunks ahead of handle, but never holds more than queue+2 of them.
func pump(ctx context.Context, r io.Reader, size, queue int, live *LiveBytes, handle func([]byte) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	chunks, readErr := make(chan []byte, queue), make(chan error, 1)
	go func() {
		defer close(chunks)
		for {
			buf := make([]byte, size)
			live.Add(int64(size))
			n, err := io.ReadFull(r, buf)
			select {
			case chunks <- buf[:n]:
			case <-ctx.Done():
				err = ctx.Err()
			}
			if err != nil {
				readErr <- err
				return
			}
		}
	}()
	for chunk := range chunks {
		if len(chunk) > 0 {
			if err := handle(chunk); err != nil {
				return err
			}
		}
		live.Add(-int64(size))
	}
	if err := <-readErr; err != io.EOF && err != io.ErrUnexpectedEOF {
		return err
	}
	return nil
}

// orderIDs keeps the first eight bytes of every line, and nothing else of it.
func orderIDs(lines iter.Seq[string]) []string {
	var ids []string
	for line := range lines {
		ids = append(ids, strings.Clone(line[:min(8, len(line))]))
	}
	return ids
}

// --- verify-http-transport ---

// newTransport starts from Go's defaults, which read HTTP_PROXY, HTTPS_PROXY and NO_PROXY.
func newTransport(perHost int, serverIdle time.Duration) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableCompression = true // hand on the body and its headers as the server sent them
	t.MaxIdleConnsPerHost = perHost
	t.IdleConnTimeout = serverIdle * 3 / 4
	t.ResponseHeaderTimeout = 30 * time.Second
	return t
}

// setExactHeader sends name as written over HTTP/1.1. Header.Set would send X-ID as X-Id.
func setExactHeader(h http.Header, name, value string) {
	h.Del(name)
	h[name] = []string{value}
}

// readBody returns the whole body, or an error when it is cut off or longer than limit.
func readBody(resp *http.Response, limit int64) ([]byte, error) {
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("body cut off after %d bytes: %w", len(body), err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("body larger than %d bytes", limit)
	}
	return body, nil
}

// --- port-websocket-streams ---

var ErrSlowReader = errors.New("reader too slow")

// Outbox keeps the order of messages and never makes the sender wait.
type Outbox struct{ queue chan []byte }

func NewOutbox(depth int) *Outbox { return &Outbox{queue: make(chan []byte, depth)} }

// Send queues msg. On ErrSlowReader close the connection: a gap would go unnoticed.
func (o *Outbox) Send(msg []byte) error {
	select {
	case o.queue <- msg:
		return nil
	default:
		return ErrSlowReader
	}
}

// Run is the only writer of the connection. write must have a deadline of its own.
func (o *Outbox) Run(ctx context.Context, write func([]byte) error) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg := <-o.queue:
			if err := write(msg); err != nil {
				return err
			}
		}
	}
}

// Fragments joins data frames into messages: opcode 0 continues, 1 is text, 2 is binary.
type Fragments struct {
	Max  int
	kind byte
	buf  []byte
}

func (f *Fragments) Add(fin bool, opcode byte, payload []byte) (msg []byte, done bool, err error) {
	switch {
	case opcode >= 8:
		return nil, false, nil // ping, pong and close may come in between and are not data
	case (opcode == 0) != (f.kind != 0):
		return nil, false, errors.New("1002: continuation without a start, or a second start")
	case len(f.buf)+len(payload) > f.Max:
		return nil, false, errors.New("1009: message too big")
	case opcode != 0:
		f.kind = opcode
	}
	f.buf = append(f.buf, payload...)
	if !fin {
		return nil, false, nil
	}
	msg, kind := f.buf, f.kind
	f.buf, f.kind = nil, 0
	if kind == 1 && !utf8.Valid(msg) { // only the whole message has to be valid
		return nil, false, errors.New("1007: text is not UTF-8")
	}
	return msg, true, nil
}

// --- port-reconnecting-clients ---

// ErrGap says that messages between Last and the one received never arrived.
var ErrGap = errors.New("messages missing")

// Position is the last message that was handled. Save it together with the result.
type Position struct{ Last int64 }

func (p *Position) Accept(seq int64, handle func() error) error {
	switch {
	case seq <= p.Last:
		return nil // sent again after a resume
	case seq > p.Last+1:
		return fmt.Errorf("%w: have %d, got %d", ErrGap, p.Last, seq)
	}
	if err := handle(); err != nil {
		return err // Last stays, so a resume asks for this message again
	}
	p.Last = seq
	return nil
}

// firstTime reports whether id is not among the last keep ids, and remembers it.
func firstTime(recent *[]string, id string, keep int) bool {
	if slices.Contains(*recent, id) {
		return false
	}
	*recent = append(*recent, id)
	if over := len(*recent) - keep; over > 0 {
		*recent = slices.Delete(*recent, 0, over)
	}
	return true
}

// follow keeps a stream open. stream returns when the connection ends, and how many messages it handled.
func follow(ctx context.Context, first, most time.Duration, stream func(context.Context) (int, error)) error {
	for delay := first; ; delay = min(delay*2, most) {
		handled, err := stream(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrGap) {
			return err // the caller loads the full state and starts from there
		}
		if handled > 0 {
			delay = first
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay/2 + rand.N(delay/2+1)):
		}
	}
}
