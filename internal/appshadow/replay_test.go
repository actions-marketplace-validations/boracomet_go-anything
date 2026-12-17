package appshadow

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/jsonv"
)

type nopWriteCloser struct{ bytes.Buffer }

func (n *nopWriteCloser) Close() error { return nil }

func TestShadowReplayNoSecondCallOrBlockedProducer(t *testing.T) {
	q := make(chan []byte, 1)
	count := 0
	cap1 := NewTraceCapture("one")
	cap1.Check("normalize", "one")
	answer := cap1.Call("model", "one", func() string {
		count++
		return "reply"
	})
	if err := cap1.Submit(answer, q); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count = %d, want 1", count)
	}
	cap2 := NewTraceCapture("two")
	cap2.RecordReply("model", "two", "next")
	if err := cap2.Submit("next", q); err == nil {
		t.Fatal("expected full queue to reject second submit without blocking")
	}
	raw := <-q
	v, err := jsonv.ParseUnique(raw)
	if err != nil {
		t.Fatal(err)
	}
	trace, err := decodeTraceFromValue(v)
	if err != nil {
		t.Fatal(err)
	}
	if trace.Output != answer || len(trace.Events) != 2 {
		t.Fatalf("unexpected trace: %+v", trace)
	}
	select {
	case extra := <-q:
		t.Fatalf("unexpected extra trace: %s", extra)
	default:
	}
}

func TestShadowReplayOverflowRejectsWholeTraceWithoutChangingLiveResult(t *testing.T) {
	q := make(chan []byte, 1)
	sample := NewTraceCapture("")
	sample.RecordReply("first", "a", "b")
	big := strings.Repeat("x", ReplayLimit+1)
	got := sample.Call("second", "c", func() string { return big })
	if len(got) != ReplayLimit+1 {
		t.Fatalf("live reply altered: len=%d", len(got))
	}
	if err := sample.Submit("ok", q); err == nil {
		t.Fatal("expected overflowed capture to fail submit")
	}
	select {
	case extra := <-q:
		t.Fatalf("overflowed trace must not enqueue: %s", extra)
	default:
	}
}

func TestShadowReplayRejectDriftBeforeDisclosingReplies(t *testing.T) {
	trace := &Trace{
		Input: "a",
		Events: []TraceEvent{
			{Call: "api", Request: "abc", Reply: "secret1"},
			{Call: "api", Request: "abc", Reply: "secret2"},
		},
		Output: "done",
	}
	call := `{"call":"api","request":"abc"}`
	okStream := call + "\n" + call + "\n" + `{"output":"done"}` + "\n"

	var buf nopWriteCloser
	s := &replaySession{caseNum: 1, progress: &atomic.Int64{}}
	if f := s.dialog(trace, &buf, bufio.NewReader(strings.NewReader(okStream))); f != nil {
		t.Fatalf("expected ok dialog, got %+v", f)
	}
	wantSent := "{\"input\":\"a\"}\n{\"reply\":\"secret1\"}\n{\"reply\":\"secret2\"}\n"
	if buf.String() != wantSent {
		t.Fatalf("sent:\n%q\nwant:\n%q", buf.String(), wantSent)
	}

	badStreams := []string{
		strings.Replace(okStream, "abc", "abz", 1),
		strings.Replace(okStream, "api", "API", 1),
		strings.Replace(okStream, `"call":`, `"call":"wrong","call":`, 1),
		okStream + "extra\n",
		strings.Replace(okStream, "done", "secret3", 1),
		call + "\n",
	}
	for _, bad := range badStreams {
		var b nopWriteCloser
		sess := &replaySession{caseNum: 1, progress: &atomic.Int64{}}
		f := sess.dialog(trace, &b, bufio.NewReader(strings.NewReader(bad)))
		if f == nil {
			t.Fatalf("expected failure for bad stream:\n%s", bad)
		}
		encoded, _ := json.Marshal(f)
		if strings.Contains(string(encoded), "secret") {
			t.Fatalf("failure leaked secret: %s", encoded)
		}
		if f.Step == 1 && b.String() != "{\"input\":\"a\"}\n" {
			t.Fatalf("step 1 failure disclosed reply: %q", b.String())
		}
	}
}

func TestShadowReplayNoVacuousOrTruncatedPass(t *testing.T) {
	for _, input := range []string{
		"",
		"{}\n",
		"{\"input\":\"x\",\"events\":[],\"output\":\"x\"}\n",
		"{}",
	} {
		if _, err := ShadowReplay(strings.NewReader(input), ShadowReplayOptions{
			Build:              "missing",
			Timeout:            time.Second,
			ExternallyIsolated: true,
		}); err == nil {
			t.Fatalf("expected error for %q", input)
		}
	}
	if _, err := readReplayLine(bufio.NewReader(strings.NewReader(strings.Repeat("a", ReplayLimit+1)))); err == nil {
		t.Fatal("expected overlong line to fail")
	}
}

func TestShadowReplayEndToEndAdapter(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	dir := t.TempDir()
	adapterPath := filepath.Join(dir, "adapter.py")
	adapterCode := `import json, sys
drift = len(sys.argv) > 1 and sys.argv[1] == "drift"
line = sys.stdin.readline()
inp = json.loads(line)["input"]
norm = inp.strip()
print(json.dumps({"check": "normalize", "value": norm}), flush=True)
prompt = norm.lower() if drift else norm
print(json.dumps({"call": "model", "request": prompt}), flush=True)
reply = json.loads(sys.stdin.readline())["reply"]
print(json.dumps({"output": reply.strip()}), flush=True)
`
	if err := os.WriteFile(adapterPath, []byte(adapterCode), 0o644); err != nil {
		t.Fatal(err)
	}

	var traces bytes.Buffer
	t1 := Trace{
		Input: " Hello ",
		Events: []TraceEvent{
			{IsCheck: true, Check: "normalize", Value: "Hello"},
			{Call: "model", Request: "Hello", Reply: "  Good morning!"},
		},
		Output: "Good morning!",
	}
	t2 := Trace{
		Input: " Hello ",
		Events: []TraceEvent{
			{IsCheck: true, Check: "normalize", Value: "Hello"},
			{Call: "model", Request: "Hello", Reply: "  Welcome back!"},
		},
		Output: "Welcome back!",
	}
	if err := t1.WriteLine(&traces); err != nil {
		t.Fatal(err)
	}
	if err := t2.WriteLine(&traces); err != nil {
		t.Fatal(err)
	}

	exp2 := 2
	// Matching adapter passes both cases (including two distinct replies for same prompt).
	rep, err := ShadowReplay(bytes.NewReader(traces.Bytes()), ShadowReplayOptions{
		Build:              "python3 -I " + adapterPath,
		Timeout:            5 * time.Second,
		ExternallyIsolated: true,
		Expected:           &exp2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Cases != 2 || rep.Matched != 2 || rep.RepliesSent != 2 || len(rep.Failures) != 0 {
		t.Fatalf("unexpected matching report: %+v", rep)
	}

	// Drifting adapter fails at case 1, step 2, byte 0, with zero replies sent.
	repDrift, err := ShadowReplay(bytes.NewReader(traces.Bytes()), ShadowReplayOptions{
		Build:              "python3 -I " + adapterPath + " drift",
		Timeout:            5 * time.Second,
		ExternallyIsolated: true,
		Expected:           &exp2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if repDrift.Cases != 1 || repDrift.Matched != 0 || repDrift.RepliesSent != 0 || len(repDrift.Failures) != 1 {
		t.Fatalf("unexpected drift report: %+v", repDrift)
	}
	f := repDrift.Failures[0]
	if f.Case != 1 || f.Step != 2 || f.Reason != "request" || f.FirstDifferentByte == nil || *f.FirstDifferentByte != 0 {
		t.Fatalf("unexpected drift failure: %+v", f)
	}

	// Wrong expected count fails.
	exp3 := 3
	if _, err := ShadowReplay(bytes.NewReader(traces.Bytes()), ShadowReplayOptions{
		Build:              "python3 -I " + adapterPath,
		Timeout:            5 * time.Second,
		ExternallyIsolated: true,
		Expected:           &exp3,
	}); err == nil {
		t.Fatal("expected incomplete trace set error when expected=3 for 2 traces")
	}
}
