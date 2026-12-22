package skills_test

// Behaviour of the code in the second set of guides (snippets_a_test.go). Each test also runs the
// port one would write first and requires it to fail, so a guide cannot warn of a trap that is
// not there. Where `go-anything app client-check` has a suite for the subject, the guide's code
// must pass that suite. Time in the retry, cancel and reconnect tests is synctest's fake clock.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/apphttp"
)

// clientCheckFailures runs observe on every row of a client-check plan and returns the numbers of
// the rows whose observation the suite refuses.
func clientCheckFailures(t *testing.T, suite apphttp.ClientCheckSuite, observe func(input json.RawMessage) any) []int {
	t.Helper()
	plan, _, err := apphttp.ClientCheck(suite, "", "")
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(plan, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 {
		t.Fatalf("%s: empty plan", suite)
	}
	for _, row := range rows {
		seen, err := json.Marshal(observe(row["input"]))
		if err != nil {
			t.Fatal(err)
		}
		row["observed"] = seen
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	// The command wants a file per side; both hold this one implementation.
	dir := t.TempDir()
	files := []string{filepath.Join(dir, "original.json"), filepath.Join(dir, "candidate.json")}
	for _, f := range files {
		if err := os.WriteFile(f, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, passed, err := apphttp.ClientCheck(suite, files[0], files[1])
	if err != nil {
		t.Fatal(err)
	}
	var report apphttp.ClientCheckReport
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatal(err)
	}
	if passed != (len(report.CandidateFailed) == 0) {
		t.Fatalf("%s: passed=%v with failures %v", suite, passed, report.CandidateFailed)
	}
	return report.CandidateFailed
}

func decodeInput[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestExampleDecideWhatToPort(t *testing.T) {
	// A 10 s run spends 4 s in a function that is 20 times faster in Go.
	perItem := PortEstimate{Total: 10 * time.Second, Hot: 4 * time.Second, Calls: 2_000_000, Crossing: 4 * time.Microsecond, Factor: 20}
	batched := perItem
	batched.Calls = 100

	naive := func(e PortEstimate) time.Duration { return time.Duration(float64(e.Total) / e.Factor) }
	if naive(perItem) != 500*time.Millisecond {
		t.Fatalf("naive estimate = %v", naive(perItem))
	}
	if got, want := perItem.After(), 14200*time.Millisecond; got != want {
		t.Errorf("one crossing per item: %v, want %v (slower than the original)", got, want)
	}
	if got := perItem.Ceiling(); got >= 1 {
		t.Errorf("ceiling with a crossing per item = %.2f, want below 1", got)
	}
	if got, want := batched.After(), 6200*time.Millisecond+400*time.Microsecond; got != want {
		t.Errorf("batched: %v, want %v", got, want)
	}
	if got := batched.Ceiling(); got < 1.66 || got > 1.67 {
		t.Errorf("batched ceiling = %.3f, want 1.667", got)
	}
}

func TestExampleReviewLanguagePitfalls(t *testing.T) {
	// The right column is what node prints for Math.round.
	differs := false
	for _, tc := range []struct{ x, want float64 }{
		{2.5, 3}, {-2.5, -2}, {-2.6, -3}, {0.49999999999999994, 0}, {7, 7}, {math.Inf(-1), math.Inf(-1)},
	} {
		if got := jsRound(tc.x); got != tc.want {
			t.Errorf("jsRound(%v) = %v, want %v", tc.x, got, tc.want)
		}
		differs = differs || math.Round(tc.x) != tc.want
	}
	if !differs {
		t.Error("math.Round agrees with Math.round on every row: the trap is not tested")
	}
	for _, x := range []float64{-0.5, -0.2} {
		if r := jsRound(x); r != 0 || !math.Signbit(r) {
			t.Errorf("jsRound(%v) = %v, want -0", x, r)
		}
	}
	if !math.IsNaN(jsRound(math.NaN())) {
		t.Error("jsRound(NaN) is a number")
	}

	n := int32(33)
	if got := jsShiftLeft(1, n); got != 2 {
		t.Errorf("1 << 33 = %d, want 2 as in JavaScript and Java", got)
	}
	if int32(1)<<uint32(n) == 2 {
		t.Error("Go's shift wraps its count: the trap is gone")
	}

	const s = "a🦀b"
	if got := utf16Slice(s, 1, 3); got != "🦀" {
		t.Errorf("utf16Slice(1, 3) = %q", got)
	}
	if got := utf16Slice(s, 3, 99); got != "b" {
		t.Errorf("utf16Slice past the end = %q", got)
	}
	if s[1:3] == "🦀" {
		t.Error("byte offsets agree with UTF-16 offsets: the trap is not tested")
	}
	if strings.ToUpper("straße") == "STRASSE" {
		t.Error("strings.ToUpper expands ß now: correct the guide")
	}
}

func TestExampleFixMismatches(t *testing.T) {
	// The port differs from the original whenever a tab comes before a digit.
	fails := func(s string) bool {
		tab := strings.IndexByte(s, '\t')
		return tab >= 0 && strings.ContainsAny(s[tab:], "0123456789")
	}
	const input = "héllo wörld\tand 12 more\twords 7 at the end"
	got := shrink(input, fails)
	if !fails(got) || utf8.RuneCountInString(got) != 2 {
		t.Errorf("shrink = %q, want a tab and one digit", got)
	}
	if got := shrink("ok", func(string) bool { return false }); got != "ok" {
		t.Errorf("nothing to remove: %q", got)
	}

	// Building the candidate with append writes into the input that is still in use.
	broken := func(input string) string {
		cur := []rune(input)
		for size := len(cur) / 2; size > 0; size /= 2 {
			for i := 0; i+size <= len(cur); {
				shorter := append(cur[:i], cur[i+size:]...)
				if fails(string(shorter)) {
					cur = shorter
				} else {
					i += size
				}
			}
		}
		return string(cur)
	}
	if out := broken(input); fails(out) && utf8.RuneCountInString(out) == 2 {
		t.Errorf("the append version works on this input (%q): the trap is not tested", out)
	}
}

func TestExampleVerifyAliasing(t *testing.T) {
	cart := func() []CartLine {
		return []CartLine{{"a", 1000, []string{"new"}}, {"b", 250, nil}, {"c", 99, nil}}
	}
	gift := CartLine{SKU: "gift"}

	all := cart()
	if got := withGift(all[:2], gift); len(got) != 3 || got[2].SKU != "gift" || all[2].SKU != "c" {
		t.Errorf("withGift changed the caller's array: %+v", all)
	}
	all = cart()
	if _ = append(all[:2], gift); all[2].SKU != "gift" {
		t.Error("a plain append did not overwrite the caller's line: the trap is gone")
	}

	all = cart()
	saved := snapshot(all)
	shallow := slices.Clone(all)
	discount(all, 10)
	all[0].Tags[0] = "sold"
	if all[0].Cents != 900 || all[1].Cents != 225 {
		t.Errorf("discount did not reach the caller: %+v", all)
	}
	if !reflect.DeepEqual(saved, cart()) {
		t.Errorf("snapshot changed with the original: %+v", saved)
	}
	if shallow[0].Tags[0] != "sold" {
		t.Error("slices.Clone copied the inner slice: correct the guide")
	}
	byValue := cart()
	for _, line := range byValue {
		line.Cents = 0
	}
	if byValue[0].Cents == 0 {
		t.Error("ranging by value changed the slice")
	}

	// A buffer that the library reuses stands in for C memory.
	owned := []byte("first")
	view := owned
	kept := copyFromC(&owned[0], len(owned))
	copy(owned, "XXXXX")
	if string(kept) != "first" || string(view) != "XXXXX" {
		t.Errorf("copy = %q, view = %q", kept, view)
	}
}

func TestExampleVerifyRecording(t *testing.T) {
	original := func(age int64) bool { return age >= 18 }
	wrongPort := func(age int64) bool { return age > 18 }
	accepts := func(inputs []int64) bool {
		for _, v := range inputs {
			if original(v) != wrongPort(v) {
				return false
			}
		}
		return true
	}
	if !accepts([]int64{-7, 0, 1, 17, 42, 1 << 40}) {
		t.Fatal("the wrong port should pass without a case on the limit")
	}
	var b strings.Builder
	if err := boundaryCases(&b, "isAdult", 18, 65); err != nil {
		t.Fatal(err)
	}
	var inputs []int64
	for line := range strings.Lines(b.String()) {
		var in struct {
			Fn   string
			Args []int64
		}
		if err := json.Unmarshal([]byte(line), &in); err != nil || in.Fn != "isAdult" || len(in.Args) != 1 {
			t.Fatalf("%q: %v", line, err)
		}
		inputs = append(inputs, in.Args[0])
	}
	if want := []int64{17, 18, 19, 64, 65, 66}; !slices.Equal(inputs, want) {
		t.Fatalf("inputs = %v, want %v", inputs, want)
	}
	if accepts(inputs) {
		t.Error("the boundary cases accept a port with > for >=")
	}
	if raw, _ := json.Marshal(InputLine{Fn: "f"}); !strings.Contains(string(raw), `"args":null`) {
		t.Errorf("a nil Args is written as %s: correct the guide", raw)
	}
}

func TestExampleFollowTheOriginal(t *testing.T) {
	before := `{"fn":"price","args":[1],"ok":10}
{"fn":"price","args":[9007199254740993],"ok":1}
{"fn":"price","args":[9007199254740992],"ok":2}
{"fn":"price","args":[3],"error":"ValueError: no"}`
	// Upstream changed the answer for 3, and a new case moved every line.
	after := `{"fn":"price","args":[0],"ok":0}
{"fn":"price","args":[1],"ok":10}
{"fn":"price","args":[9007199254740993],"ok":1}
{"fn":"price","args":[9007199254740992],"ok":2}
{"fn":"price","args":[3],"ok":30}`

	read := func(text string) map[string]string {
		got, err := answersByInput(strings.NewReader(text))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	old, now := read(before), read(after)
	if len(old) != 4 || len(now) != 5 {
		t.Fatalf("%d and %d inputs, want 4 and 5: two IDs above 2^53 fell together", len(old), len(now))
	}
	if got, want := changedAnswers(old, now), []string{`{"args":[3],"fn":"price"}`}; !slices.Equal(got, want) {
		t.Errorf("changed = %v, want %v", got, want)
	}
	moved, lines := 0, strings.Split(after, "\n")
	for i, line := range strings.Split(before, "\n") {
		if lines[i] != line {
			moved++
		}
	}
	if moved != 4 {
		t.Errorf("comparing by line finds %d changes, expected it to report all 4", moved)
	}
	if _, err := answersByInput(strings.NewReader(`{"fn":`)); err == nil {
		t.Error("a cut-off recording was read without an error")
	}
}

func TestExamplePortReports(t *testing.T) {
	for _, tc := range []struct{ n, d, up, even int64 }{
		{5, 2, 3, 2}, {-5, 2, -3, -2}, {7, 2, 4, 4}, {-7, 2, -4, -4}, {4, 3, 1, 1}, {5, 3, 2, 2}, {-5, 3, -2, -2},
		{0, 7, 0, 0}, {1, 2, 1, 0}, {-1, 2, -1, 0},
		{math.MaxInt64, math.MaxInt64, 1, 1}, {math.MinInt64, 1, math.MinInt64, math.MinInt64},
	} {
		if got := divRound(tc.n, tc.d, false); got != tc.up {
			t.Errorf("divRound(%d, %d) = %d, want %d", tc.n, tc.d, got, tc.up)
		}
		if got := divRound(tc.n, tc.d, true); got != tc.even {
			t.Errorf("divRound(%d, %d, even) = %d, want %d", tc.n, tc.d, got, tc.even)
		}
	}
	if got := new(big.Rat).SetFrac64(-5, 200).FloatString(2); got != "-0.03" {
		t.Errorf("big.Rat rounds -0.025 to %s: correct the guide", got)
	}

	naive := func(c int64) string { return fmt.Sprintf("%d.%02d", c/100, c%100) }
	broken := 0
	for _, tc := range []struct {
		cents int64
		want  string
	}{
		{0, "0.00"}, {5, "0.05"}, {-5, "-0.05"}, {-105, "-1.05"}, {99999, "999.99"}, {100000, "1,000.00"},
		{-123456789, "-1,234,567.89"}, {math.MinInt64, "-92,233,720,368,547,758.08"},
	} {
		if got := formatCents(tc.cents, ",", "."); got != tc.want {
			t.Errorf("formatCents(%d) = %s, want %s", tc.cents, got, tc.want)
		}
		if naive(tc.cents) != strings.ReplaceAll(tc.want, ",", "") {
			broken++
		}
	}
	if broken < 3 {
		t.Errorf("the / and %% version is wrong on %d rows only", broken)
	}
	if got := formatCents(123456, ".", ","); got != "1.234,56" {
		t.Errorf("German grouping: %s", got)
	}

	// Python's csv.writer gives "a, b\r\n" for the same row.
	var b strings.Builder
	w := csv.NewWriter(&b)
	if err := w.Write([]string{"a", " b"}); err != nil {
		t.Fatal(err)
	}
	w.Flush()
	if b.String() != "a,\" b\"\n" {
		t.Errorf("encoding/csv wrote %q: correct the guide", b.String())
	}
	if got := strconv.FormatFloat(-0.001, 'f', 2, 64); got != "-0.00" {
		t.Errorf("-0.001 formats as %s: correct the guide", got)
	}
}

func TestExampleShadowBeforeSwitch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slow := func() { time.Sleep(time.Second) }
		start := time.Now()
		q := NewShadowQueue(2)
		defer close(q.jobs)
		accepted := 0
		for range 10 {
			if q.Submit(slow) {
				accepted++
			}
		}
		if waited := time.Since(start); waited != 0 {
			t.Errorf("Submit made the caller wait %v", waited)
		}
		if accepted < 2 || int64(accepted)+q.Dropped.Load() != 10 {
			t.Errorf("accepted %d, dropped %d of 10", accepted, q.Dropped.Load())
		}

		// Comparing in the request path costs every caller the port's time.
		start = time.Now()
		for range 10 {
			slow()
		}
		if time.Since(start) != 10*time.Second {
			t.Error("the blocking version did not block")
		}
	})

	chosen := 0
	for i := range 10_000 {
		key := "customer-" + strconv.Itoa(i)
		if inSample(key, 10) != inSample(key, 10) {
			t.Fatal("the same key was judged twice in two ways")
		}
		if inSample(key, 10) {
			chosen++
			if !inSample(key, 50) {
				t.Fatal("a larger sample lost a key of the smaller one")
			}
		}
	}
	if chosen < 800 || chosen > 1200 {
		t.Errorf("a 10%% sample chose %d of 10000 keys", chosen)
	}
	if inSample("x", 0) || !inSample("x", 100) {
		t.Error("0% and 100% are not none and all")
	}
}

// wrappedWriter is what a logging middleware passes on: no Flusher, but an Unwrap.
type wrappedWriter struct{ http.ResponseWriter }

func (w wrappedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func TestExamplePortServerSentEvents(t *testing.T) {
	type wire struct {
		Wire  string
		Split int
	}
	fixed := clientCheckFailures(t, apphttp.SuiteSSE, func(raw json.RawMessage) any {
		in := decodeInput[wire](t, raw)
		events := [][]string{}
		r := io.MultiReader(strings.NewReader(in.Wire[:in.Split]), strings.NewReader(in.Wire[in.Split:]))
		if err := readSSE(r, 1024, func(ev SSEEvent) error {
			events = append(events, []string{ev.Type, ev.Data})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return map[string]any{"events": events}
	})
	if len(fixed) != 0 {
		t.Errorf("readSSE fails the sse suite on cases %v", fixed)
	}
	broken := clientCheckFailures(t, apphttp.SuiteSSE, func(raw json.RawMessage) any {
		events := [][]string{}
		for _, block := range strings.Split(decodeInput[wire](t, raw).Wire, "\n\n") {
			if data, ok := strings.CutPrefix(block, "data: "); ok {
				events = append(events, []string{"message", data})
			}
		}
		return map[string]any{"events": events}
	})
	if len(broken) == 0 {
		t.Error("splitting on a blank line passes the sse suite: the trap is not tested")
	}

	// Ids, line ends in the data and what writeSSE refuses.
	rec := httptest.NewRecorder()
	if err := writeSSE(rec, "7", "", "a\r\nb\rc"); err != nil {
		t.Fatal(err)
	}
	if err := writeSSE(rec, "", "done", ""); err != nil {
		t.Fatal(err)
	}
	if want := "id: 7\ndata: a\ndata: b\ndata: c\n\nevent: done\ndata: \n\n"; rec.Body.String() != want {
		t.Errorf("wrote %q, want %q", rec.Body, want)
	}
	if err := writeSSE(rec, "8\ndata: forged", "", "x"); err == nil {
		t.Error("a line break in an id was written")
	}
	var got []SSEEvent
	if err := readSSE(rec.Body, 1024, func(ev SSEEvent) error { got = append(got, ev); return nil }); err != nil {
		t.Fatal(err)
	}
	if want := []SSEEvent{{"message", "a\nb\nc", "7"}, {"done", "", "7"}}; !slices.Equal(got, want) {
		t.Errorf("events = %+v, want %+v", got, want)
	}
	if err := readSSE(strings.NewReader("data: "+strings.Repeat("x", 100)), 50, nil); err == nil {
		t.Error("an event over the limit was accepted")
	}

	// The first event must arrive while the handler still waits, behind a middleware.
	arrivesEarly := func(send func(http.ResponseWriter) error, patience time.Duration) bool {
		seen, early := make(chan struct{}), make(chan bool, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if err := send(wrappedWriter{w}); err != nil {
				t.Error(err)
			}
			select {
			case <-seen:
				early <- true
			case <-time.After(patience):
				early <- false
			}
		}))
		defer srv.Close()
		resp, err := srv.Client().Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if err := readSSE(resp.Body, 1024, func(SSEEvent) error { close(seen); return nil }); err != nil {
			t.Fatal(err)
		}
		return <-early
	}
	if !arrivesEarly(func(w http.ResponseWriter) error { return writeSSE(w, "1", "", "hello") }, 10*time.Second) {
		t.Error("writeSSE did not flush through the middleware")
	}
	if arrivesEarly(func(w http.ResponseWriter) error {
		_, err := io.WriteString(w, "data: hello\n\n")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		return err
	}, 200*time.Millisecond) {
		t.Error("the type assertion found a flusher behind the middleware: the trap is not tested")
	}
}

func TestExamplePortRetries(t *testing.T) {
	type plan struct {
		Statuses    []int
		RetryAfterS *int  `json:"retry_after_s"`
		DeadlineMS  int64 `json:"deadline_ms"`
		MaxAttempts int   `json:"max_attempts"`
		BaseMS      int64 `json:"base_ms"`
	}
	type doer func(ctx context.Context, in plan, try func(context.Context) (*http.Response, error)) (*http.Response, error)
	run := func(do doer) []int {
		return clientCheckFailures(t, apphttp.SuiteRetry, func(raw json.RawMessage) any {
			in := decodeInput[plan](t, raw)
			at, status := []int64{}, 0
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				ctx, cancel := context.WithTimeout(t.Context(), time.Duration(in.DeadlineMS)*time.Millisecond)
				defer cancel()
				resp, err := do(ctx, in, func(context.Context) (*http.Response, error) {
					r := &http.Response{StatusCode: in.Statuses[len(at)], Header: http.Header{}, Body: http.NoBody}
					if in.RetryAfterS != nil && len(at) == 0 {
						r.Header.Set("Retry-After", strconv.Itoa(*in.RetryAfterS))
					}
					at = append(at, time.Since(start).Milliseconds())
					return r, nil
				})
				if err == nil {
					status = resp.StatusCode
				}
			})
			return map[string]any{"status": status, "attempts_ms": at}
		})
	}
	noJitter := func(d time.Duration) time.Duration { return d }
	if failed := run(func(ctx context.Context, in plan, try func(context.Context) (*http.Response, error)) (*http.Response, error) {
		p := RetryPolicy{Attempts: in.MaxAttempts, Base: time.Duration(in.BaseMS) * time.Millisecond, Max: time.Minute, Jitter: noJitter}
		return p.Do(ctx, try)
	}); len(failed) != 0 {
		t.Errorf("RetryPolicy fails the retry suite on cases %v", failed)
	}
	if failed := run(func(ctx context.Context, in plan, try func(context.Context) (*http.Response, error)) (*http.Response, error) {
		var resp *http.Response
		for i := range in.MaxAttempts { // sleeps on, whatever the server or the clock says
			resp, _ = try(ctx)
			if resp.StatusCode < 400 {
				break
			}
			time.Sleep(time.Duration(in.BaseMS<<i) * time.Millisecond)
		}
		return resp, ctx.Err()
	}); len(failed) == 0 {
		t.Error("a plain sleep loop passes the retry suite: the trap is not tested")
	}

	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for value, want := range map[string]time.Duration{
		"7": 7 * time.Second, "0": 0, "": time.Minute, "soon": time.Minute, "-3": time.Minute,
		now.Add(90 * time.Second).Format(http.TimeFormat): 90 * time.Second,
		now.Add(-time.Hour).Format(http.TimeFormat):       0,
	} {
		if got := retryAfter(value, now, time.Minute); got != want {
			t.Errorf("retryAfter(%q) = %v, want %v", value, got, want)
		}
	}

	// A cancel ends the wait at once.
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		start := time.Now()
		_, err := RetryPolicy{Attempts: 3, Base: time.Hour, Max: time.Hour, Jitter: noJitter}.Do(ctx,
			func(context.Context) (*http.Response, error) { return nil, errors.New("refused") })
		if !errors.Is(err, context.Canceled) || time.Since(start) != time.Second {
			t.Errorf("cancelled after %v with %v", time.Since(start), err)
		}
	})

	// During an outage 100 calls with three attempts each send 110 requests, not 300.
	budget := &RetryBudget{Per: 10, Max: 5}
	sent := 0
	for range 100 {
		for attempt := range 3 {
			if !budget.Allow(attempt > 0) {
				break
			}
			sent++
		}
	}
	if sent != 110 {
		t.Errorf("sent %d requests with a budget of one retry in ten, want 110", sent)
	}
	sum := 0.0
	for range 10 {
		sum += 0.1
	}
	if sum >= 1 {
		t.Error("ten times 0.1 is 1: correct the guide")
	}
}

func TestExamplePortCancellation(t *testing.T) {
	// The client leaves while the card is being charged.
	order := func(place func(ctx context.Context, charge, save func(context.Context) error) error) (charged, saved bool) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		_ = place(ctx, func(context.Context) error {
			charged = true
			cancel()
			return nil
		}, func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			saved = true
			return nil
		})
		return charged, saved
	}
	if charged, saved := order(placeOrder); !charged || !saved {
		t.Errorf("charged %v, saved %v: the order is lost", charged, saved)
	}
	if charged, saved := order(func(ctx context.Context, charge, save func(context.Context) error) error {
		if err := charge(ctx); err != nil {
			return err
		}
		return save(ctx)
	}); !charged || saved {
		t.Error("passing the request's context on still saved the order: the trap is not tested")
	}

	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		err := placeOrder(t.Context(), func(context.Context) error { return nil }, func(ctx context.Context) error {
			<-ctx.Done()
			return fmt.Errorf("save: %w", ctx.Err())
		})
		if stopReason(err) != "timeout" || time.Since(start) != 10*time.Second {
			t.Errorf("a stuck save ended after %v with %v", time.Since(start), err)
		}
	})
	if stopReason(fmt.Errorf("get: %w", context.Canceled)) != "cancel" || stopReason(io.EOF) != "" || stopReason(nil) != "" {
		t.Error("stopReason mixes up its answers")
	}

	// One job fails while another is still writing.
	synctest.Test(t, func(t *testing.T) {
		boom := errors.New("boom")
		var writes atomic.Int64
		fails := func(context.Context) error { time.Sleep(time.Second); return boom }
		writer := func(ctx context.Context) error {
			<-ctx.Done()
			time.Sleep(time.Second) // finishes its row
			writes.Add(1)
			return ctx.Err()
		}
		if err := runAll(t.Context(), writer, fails); !errors.Is(err, boom) {
			t.Errorf("runAll = %v, want the first error", err)
		}
		if writes.Load() != 1 {
			t.Error("runAll returned before the writer had ended")
		}
		if err := runAll(t.Context(), func(context.Context) error { return nil }); err != nil {
			t.Errorf("runAll without a failure = %v", err)
		}

		first := make(chan error, 2) // the port of Promise.all that only waits for the first error
		ctx, cancel := context.WithCancel(t.Context())
		for _, job := range []func(context.Context) error{writer, fails} {
			go func() { first <- job(ctx) }()
		}
		<-first
		cancel()
		if writes.Load() != 1 {
			t.Error("the first-error version waited for the writer: the trap is not tested")
		}
		<-first
	})
}

func TestExampleVerifySchemaEvolution(t *testing.T) {
	observe := func(forward func([]byte) ([]byte, error)) func(json.RawMessage) any {
		return func(raw json.RawMessage) any {
			in := decodeInput[struct{ Document json.RawMessage }](t, raw)
			out, err := forward(in.Document)
			if err != nil {
				return map[string]any{"error": "invalid_id"}
			}
			return map[string]any{"forwarded": json.RawMessage(out)}
		}
	}
	if failed := clientCheckFailures(t, apphttp.SuiteSchema, observe(func(doc []byte) ([]byte, error) {
		var ticket Ticket
		if err := json.Unmarshal(doc, &ticket); err != nil {
			return nil, err
		}
		return json.Marshal(ticket)
	})); len(failed) != 0 {
		t.Errorf("Ticket fails the schema suite on cases %v", failed)
	}
	if failed := clientCheckFailures(t, apphttp.SuiteSchema, observe(func(doc []byte) ([]byte, error) {
		var ticket struct {
			ID   string `json:"id"`
			Note string `json:"note,omitempty"`
		}
		if err := json.Unmarshal(doc, &ticket); err != nil {
			return nil, err
		}
		return json.Marshal(ticket)
	})); len(failed) == 0 {
		t.Error("a plain struct passes the schema suite: the trap is not tested")
	}

	var a Ticket
	if err := json.Unmarshal([]byte(`{"id":"1","ID":"shadow","n":9007199254740993,"status":"on_hold"}`), &a); err != nil {
		t.Fatal(err)
	}
	b := a
	if err := b.Set("status", StatusClosed); err != nil {
		t.Fatal(err)
	}
	for want, ticket := range map[string]Ticket{
		`{"ID":"shadow","id":"1","n":9007199254740993,"status":"on_hold"}`: a,
		`{"ID":"shadow","id":"1","n":9007199254740993,"status":"closed"}`:  b,
	} {
		if got, err := json.Marshal(ticket); err != nil || string(got) != want {
			t.Errorf("got %s (%v), want %s", got, err, want)
		}
	}
	if a.ID != "1" {
		t.Errorf("id = %q: a field that differs only in case won", a.ID)
	}
	var plain struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(`{"id":"1","ID":"shadow"}`), &plain); err != nil || plain.ID != "shadow" {
		t.Errorf("encoding/json kept %q (%v): correct the guide", plain.ID, err)
	}

	hold := Status("on_hold")
	if hold.CanEdit() || hold.Known() || !StatusOpen.CanEdit() || StatusClosed.CanEdit() {
		t.Error("an unknown status is treated as a known one")
	}
	if byName := map[string]int{"open": 0, "closed": 1}; byName["on_hold"] != byName["open"] {
		t.Error("a lookup map no longer turns an unknown name into the zero value")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestExampleVerifyCredentialScope(t *testing.T) {
	// hops sends one request that is redirected along targets, and lists what each hop received.
	hops := func(client http.Client, header, marker, origin string, targets ...string) (seen []any, err error) {
		seen = []any{}
		client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			var got any
			if v := r.Header.Get(header); v != "" {
				got = v
			}
			seen = append(seen, got)
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: r}
			if n := len(seen); n <= len(targets) {
				resp.StatusCode = http.StatusFound
				resp.Header.Set("Location", targets[n-1])
			}
			return resp, nil
		})
		req, err := http.NewRequest(http.MethodGet, origin, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(header, marker)
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		return seen, err
	}
	run := func(client http.Client, header string) []int {
		return clientCheckFailures(t, apphttp.SuiteCredentials, func(raw json.RawMessage) any {
			in := decodeInput[struct {
				Origin, Redirect, Credential string
				NextClient                   string `json:"next_client"`
			}](t, raw)
			markers, err := hops(client, header, in.Credential, in.Origin, in.Redirect)
			logged := []any{}
			if err != nil && strings.Contains(err.Error(), "marker") {
				logged = append(logged, err.Error())
			}
			next, _ := hops(client, header, in.NextClient, in.Origin)
			return map[string]any{"markers": markers, "next_client": next[0], "logged_markers": logged}
		})
	}
	const key = "X-Api-Key"
	fixed := http.Client{CheckRedirect: keepOrigin("Authorization", "Cookie", key)}
	for _, header := range []string{"Authorization", key} {
		if failed := run(fixed, header); len(failed) != 0 {
			t.Errorf("keepOrigin fails the credentials suite with %s on cases %v", header, failed)
		}
	}
	// Go's own rule: 1 same origin, 2 other host, 3 other port, 4 https to http.
	if failed := run(http.Client{}, "Authorization"); !slices.Equal(failed, []int{3, 4}) {
		t.Errorf("the default client fails cases %v with Authorization, the guide says 3 and 4", failed)
	}
	if failed := run(http.Client{}, key); !slices.Equal(failed, []int{2, 3, 4}) {
		t.Errorf("the default client fails cases %v with %s, the guide says 2, 3 and 4", failed, key)
	}
	if seen, _ := hops(http.Client{}, "Authorization", "A", "https://a.invalid/", "https://sub.a.invalid/"); seen[1] != "A" {
		t.Error("the default client drops Authorization for a subdomain: correct the guide")
	}
	// Once the chain has left the origin, coming back does not bring the secret back.
	seen, err := hops(fixed, key, "A", "https://a.invalid/", "https://b.invalid/", "https://a.invalid/end")
	if err != nil || !reflect.DeepEqual(seen, []any{"A", nil, nil}) {
		t.Errorf("a.invalid, b.invalid, a.invalid received %v (%v)", seen, err)
	}

	type config struct {
		User  string
		token Secret
	}
	holder := config{"ada", NewSecret("hunter2")}
	encoded, err := json.Marshal(map[string]any{"token": holder.token})
	if err != nil {
		t.Fatal(err)
	}
	printed := fmt.Sprintf("%v %+v %#v %s %q %x", holder, holder, holder, holder.token, holder.token, holder.token) + string(encoded)
	if strings.Contains(printed, "hunter2") || strings.Contains(printed, "68756e74657232") {
		t.Errorf("the secret was printed: %s", printed)
	}
	if holder.token.Reveal() != "hunter2" {
		t.Error("Reveal lost the value")
	}
	hidden := struct{ token stringerSecret }{"hunter2"}
	if !strings.Contains(fmt.Sprintf("%+v", hidden), "hunter2") {
		t.Error("fmt calls String on unexported fields now: correct the guide")
	}
}

// stringerSecret is the usual way to hide a value, and not enough in an unexported field.
type stringerSecret string

func (stringerSecret) String() string { return "[secret]" }

func TestExampleVerifyStreamMemory(t *testing.T) {
	const size, queue = 4096, 8
	measure := func(chunks int) (bytesRead, peak, left int64) {
		var live LiveBytes
		err := pump(t.Context(), io.LimitReader(zeroReader{}, int64(chunks*size)), size, queue, &live, func(b []byte) error {
			bytesRead += int64(len(b))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return bytesRead, live.peak.Load(), live.now.Load()
	}
	if failed := clientCheckFailures(t, apphttp.SuiteMemory, func(raw json.RawMessage) any {
		n, peak, left := measure(decodeInput[struct{ Chunks int }](t, raw).Chunks)
		return map[string]any{"bytes": n, "peak_bytes": peak, "outstanding": left / size}
	}); len(failed) != 0 {
		t.Errorf("pump fails the memory suite on cases %v", failed)
	}
	if failed := clientCheckFailures(t, apphttp.SuiteMemory, func(raw json.RawMessage) any {
		all, err := io.ReadAll(io.LimitReader(zeroReader{}, int64(decodeInput[struct{ Chunks int }](t, raw).Chunks*size)))
		if err != nil {
			t.Fatal(err)
		}
		return map[string]any{"bytes": len(all), "peak_bytes": len(all), "outstanding": 0}
	}); len(failed) == 0 {
		t.Error("io.ReadAll passes the memory suite: the trap is not tested")
	}

	// A slow consumer: the count stays within the bound the comment promises.
	synctest.Test(t, func(t *testing.T) {
		var live LiveBytes
		if err := pump(t.Context(), io.LimitReader(zeroReader{}, 100*size+1), size, queue, &live, func([]byte) error {
			time.Sleep(time.Millisecond)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if peak := live.peak.Load(); peak > (queue+2)*size {
			t.Errorf("%d bytes in flight, the bound is %d", peak, (queue+2)*size)
		}
		full := errors.New("disk full")
		if err := pump(t.Context(), zeroReader{}, size, queue, &live, func([]byte) error { return full }); err != full {
			t.Errorf("pump = %v, want the handler's error", err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := pump(ctx, zeroReader{}, size, queue, &live, func([]byte) error {
			time.Sleep(time.Millisecond)
			return nil
		}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("pump on an endless input ended with %v", err)
		}
	})

	// 32 lines of 1 MiB, of which eight bytes each are stored.
	lines := func(yield func(string) bool) {
		for range 32 {
			if !yield(strings.Repeat("x", 1<<20)) {
				return
			}
		}
	}
	heapAfter := func(collect func() []string) int64 {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		ids := collect()
		runtime.GC()
		runtime.ReadMemStats(&after)
		if len(ids) != 32 || ids[31] != "xxxxxxxx" {
			t.Fatalf("ids = %q", ids)
		}
		return int64(after.HeapAlloc) - int64(before.HeapAlloc)
	}
	if held := heapAfter(func() []string { return orderIDs(lines) }); held > 4<<20 {
		t.Errorf("32 ids hold %d bytes", held)
	}
	if held := heapAfter(func() []string {
		var ids []string
		lines(func(line string) bool { ids = append(ids, line[:8]); return true })
		return ids
	}); held < 16<<20 {
		t.Errorf("slices of the lines hold only %d bytes: the trap is not tested", held)
	}

	sc := bufio.NewScanner(strings.NewReader("ok\n" + strings.Repeat("x", 70_000) + "\nlost\n"))
	read := 0
	for sc.Scan() {
		read++
	}
	if read != 1 || !errors.Is(sc.Err(), bufio.ErrTooLong) {
		t.Errorf("Scanner read %d lines and ended with %v", read, sc.Err())
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// rawServer answers one connection with reply and hands back the bytes of the request.
func rawServer(t *testing.T, reply string) (url string, request <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	got := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			got <- ""
			return
		}
		defer conn.Close()
		var head strings.Builder
		for br := bufio.NewReader(conn); !strings.HasSuffix(head.String(), "\r\n\r\n"); {
			line, err := br.ReadString('\n')
			head.WriteString(line)
			if err != nil {
				break
			}
		}
		_, _ = io.WriteString(conn, reply)
		got <- head.String()
	}()
	return "http://" + ln.Addr().String(), got
}

func TestExampleVerifyHTTPTransport(t *testing.T) {
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	_, _ = io.WriteString(zw, "plain")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	gzipReply := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Encoding: gzip\r\nContent-Length: %d\r\n\r\n%s", packed.Len(), packed.String())

	fetch := func(tr *http.Transport, reply string, set func(http.Header)) (sent string, resp *http.Response) {
		url, request := rawServer(t, reply)
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		set(req.Header)
		resp, err = (&http.Client{Transport: tr, Timeout: 10 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return <-request, resp
	}

	sent, resp := fetch(newTransport(16, 20*time.Second), gzipReply, func(h http.Header) {
		h.Set("X-ID", "old")
		setExactHeader(h, "X-ID", "7")
	})
	if !strings.Contains(sent, "\r\nX-ID: 7\r\n") || strings.Contains(sent, "X-Id") || strings.Contains(sent, "Accept-Encoding") {
		t.Errorf("sent %q", sent)
	}
	if body, err := readBody(resp, 1024); err != nil || !bytes.Equal(body, packed.Bytes()) || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("body %q, headers %v (%v): want them as the server sent them", body, resp.Header, err)
	}

	sent, resp = fetch(http.DefaultTransport.(*http.Transport).Clone(), gzipReply, func(h http.Header) { h.Set("X-ID", "7") })
	if !strings.Contains(sent, "\r\nX-Id: 7\r\n") || !strings.Contains(sent, "Accept-Encoding: gzip") {
		t.Errorf("Go's defaults sent %q: correct the guide", sent)
	}
	if body, err := readBody(resp, 1024); err != nil || string(body) != "plain" || resp.Header.Get("Content-Encoding") != "" || resp.ContentLength != -1 {
		t.Errorf("Go's defaults gave %q, %v (%v): correct the guide", body, resp.Header, err)
	}

	const cutOff = "HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\nok"
	_, resp = fetch(newTransport(16, time.Minute), cutOff, func(http.Header) {})
	if _, err := readBody(resp, 1024); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a body that is cut off gave %v", err)
	}
	_, resp = fetch(newTransport(16, time.Minute), cutOff, func(http.Header) {})
	if body, _ := io.ReadAll(resp.Body); string(body) != "ok" {
		t.Errorf("without the check the caller gets %q", body)
	}
	_ = resp.Body.Close()
	_, resp = fetch(newTransport(16, time.Minute), "HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\nfour", func(http.Header) {})
	if _, err := readBody(resp, 3); err == nil {
		t.Error("a body over the limit was accepted")
	}

	tr := newTransport(16, 20*time.Second)
	if tr.MaxIdleConnsPerHost != 16 || tr.IdleConnTimeout != 15*time.Second || tr.Proxy == nil || !tr.ForceAttemptHTTP2 {
		t.Errorf("transport = %+v", tr)
	}
	if http.DefaultMaxIdleConnsPerHost != 2 {
		t.Error("the default pool size changed: correct the guide")
	}
}

func TestExamplePortWebSocketStreams(t *testing.T) {
	const n = 20
	inOrder := func(got []string) bool {
		for i, m := range got {
			if m != strconv.Itoa(i) {
				return false
			}
		}
		return len(got) == n
	}
	// Earlier messages take longer to write than later ones.
	pause := func(msg string) {
		i, _ := strconv.Atoi(msg)
		time.Sleep(time.Duration(n-i) * time.Millisecond)
	}
	synctest.Test(t, func(t *testing.T) {
		out := NewOutbox(n)
		ctx, cancel := context.WithCancel(t.Context())
		var got []string
		ended := make(chan error, 1)
		go func() {
			ended <- out.Run(ctx, func(msg []byte) error { pause(string(msg)); got = append(got, string(msg)); return nil })
		}()
		for i := range n {
			if err := out.Send([]byte(strconv.Itoa(i))); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(time.Second)
		cancel()
		if err := <-ended; !errors.Is(err, context.Canceled) || !inOrder(got) {
			t.Errorf("Run = %v, order %v", err, got)
		}

		arrived := make(chan string, n)
		for i := range n {
			go func() { msg := strconv.Itoa(i); pause(msg); arrived <- msg }()
		}
		got = nil
		for range n {
			got = append(got, <-arrived)
		}
		if inOrder(got) {
			t.Error("a goroutine per message kept the order: the trap is not tested")
		}

		stuck, start := NewOutbox(3), time.Now()
		var err error
		for i := 0; err == nil && i < 100; i++ {
			err = stuck.Send(nil)
		}
		if !errors.Is(err, ErrSlowReader) || time.Since(start) != 0 {
			t.Errorf("a reader that stopped gave %v after %v", err, time.Since(start))
		}
	})

	type frame struct {
		fin     bool
		opcode  byte
		payload string
	}
	join := func(limit int, frames ...frame) (msgs []string, err error) {
		f := Fragments{Max: limit}
		for _, fr := range frames {
			msg, done, err := f.Add(fr.fin, fr.opcode, []byte(fr.payload))
			if err != nil {
				return msgs, err
			}
			if done {
				msgs = append(msgs, string(msg))
			}
		}
		return msgs, nil
	}
	euro := "€"
	msgs, err := join(64, frame{false, 1, "10 " + euro[:1]}, frame{true, 9, "ping"}, frame{true, 0, euro[1:]}, frame{true, 1, ""}, frame{true, 2, "\xff"})
	if err != nil || !slices.Equal(msgs, []string{"10 €", "", "\xff"}) {
		t.Errorf("messages %q (%v)", msgs, err)
	}
	if utf8.ValidString(euro[:1]) {
		t.Error("a check of each fragment would pass: the trap is not tested")
	}
	for code, frames := range map[string][]frame{
		"1002": {{true, 0, "x"}},
		"1007": {{true, 1, "\xff"}},
		"1009": {{false, 1, "12345"}, {true, 0, "6789"}},
	} {
		if _, err := join(8, frames...); err == nil || !strings.HasPrefix(err.Error(), code) {
			t.Errorf("want %s, got %v", code, err)
		}
	}
	if _, err := join(8, frame{false, 1, "a"}, frame{true, 1, "b"}); err == nil || !strings.HasPrefix(err.Error(), "1002") {
		t.Errorf("a second start gave %v", err)
	}
}

func TestExamplePortReconnectingClients(t *testing.T) {
	// The server drops the connection after `cut` messages and starts a resume with the last one
	// the client confirmed. The handler fails once on message 3.
	const last = 6
	run := func(cut int, accept func(p *Position, seq int64, handle func() error) error) []int64 {
		var state []int64
		var p Position
		failed := false
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			_ = follow(ctx, time.Second, time.Minute, func(context.Context) (int, error) {
				if p.Last == last {
					cancel()
					return 0, nil
				}
				handled := 0
				for seq := max(p.Last, 1); seq <= last && handled < cut; seq++ {
					err := accept(&p, seq, func() error {
						if seq == 3 && !failed {
							failed = true
							return errors.New("database is away")
						}
						state = append(state, seq)
						return nil
					})
					if err != nil {
						return handled, err
					}
					handled++
				}
				return handled, io.ErrUnexpectedEOF
			})
		})
		return state
	}
	want := []int64{1, 2, 3, 4, 5, 6}
	for cut := 2; cut <= last; cut++ { // with 1 the repeated message is all a connection carries
		if got := run(cut, (*Position).Accept); !slices.Equal(got, want) {
			t.Errorf("cut after %d: state %v, want %v", cut, got, want)
		}
		for name, wrong := range map[string]func(p *Position, seq int64, handle func() error) error{
			"saving the position first": func(p *Position, seq int64, handle func() error) error {
				if seq <= p.Last {
					return nil
				}
				p.Last = seq
				return handle()
			},
			"not looking at the number": func(p *Position, seq int64, handle func() error) error {
				if err := handle(); err != nil {
					return err
				}
				p.Last = seq
				return nil
			},
		} {
			if got := run(cut, wrong); slices.Equal(got, want) {
				t.Errorf("cut after %d: %s gives the right state, the trap is not tested", cut, name)
			}
		}
	}
	p := Position{Last: 2}
	if err := p.Accept(4, func() error { t.Error("handled across a gap"); return nil }); !errors.Is(err, ErrGap) || p.Last != 2 {
		t.Errorf("a gap gave %v at %d", err, p.Last)
	}

	// A server that accepts and drops at once, for one minute.
	attempts := func(resetOnConnect bool) (n int) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			_ = follow(ctx, time.Second, 30*time.Second, func(context.Context) (int, error) {
				n++
				if resetOnConnect {
					return 1, io.EOF
				}
				return 0, io.EOF
			})
		})
		return n
	}
	if right, wrong := attempts(false), attempts(true); right > 12 || wrong < 3*right {
		t.Errorf("%d attempts in a minute, %d when a connection counts as success", right, wrong)
	}
	if err := follow(t.Context(), time.Hour, time.Hour, func(context.Context) (int, error) {
		return 0, fmt.Errorf("feed: %w", ErrGap)
	}); !errors.Is(err, ErrGap) {
		t.Errorf("follow hid the gap: %v", err)
	}

	var recent []string
	var fresh []bool
	for _, id := range []string{"a", "b", "a", "c", "d", "a", "d"} {
		fresh = append(fresh, firstTime(&recent, id, 3))
	}
	if want := []bool{true, true, false, true, true, true, false}; !slices.Equal(fresh, want) || len(recent) != 3 {
		t.Errorf("first time = %v, %d ids kept, want %v", fresh, len(recent), want)
	}
}
