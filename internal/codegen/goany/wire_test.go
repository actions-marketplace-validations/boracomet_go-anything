package goany

import (
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestReaderAndWriterRoundTrip(t *testing.T) {
	var w Writer
	w.Int(-1 << 63)
	w.Float(math.Copysign(0, -1))
	w.Bool(true)
	w.String("héllo")
	w.WriteBytes([]byte{0, 255})
	WriteSlice(&w, []string{"a", "bc"}, (*Writer).String)
	WritePtr(&w, (*float64)(nil), (*Writer).Float)
	f := 2.5
	WritePtr(&w, &f, (*Writer).Float)
	m := NewMap[int64]()
	m.Set("z", 1)
	m.Set("a", 2)
	WriteMap(&w, m, (*Writer).Int)
	r := NewReader(w.Bytes())
	if n := r.Int(); n != -1<<63 {
		t.Errorf("int %d", n)
	}
	if z := r.Float(); z != 0 || !math.Signbit(z) {
		t.Errorf("-0 came back as %v", z)
	}
	if !r.Bool() || r.String() != "héllo" {
		t.Error("bool or string")
	}
	if b := r.Bytes(); len(b) != 2 || b[1] != 255 {
		t.Errorf("bytes %v", b)
	}
	if xs := ReadSlice(r, (*Reader).String); strings.Join(xs, ",") != "a,bc" {
		t.Errorf("slice %v", xs)
	}
	if p := ReadPtr(r, (*Reader).Float); p != nil {
		t.Errorf("absent optional %v", *p)
	}
	if p := ReadPtr(r, (*Reader).Float); p == nil || *p != 2.5 {
		t.Error("present optional")
	}
	if n := r.Count(); n != 2 {
		t.Errorf("map count %d", n)
	}
	if k := r.String(); k != "z" {
		t.Errorf("first key %q: an ordered map keeps its order", k)
	}
	r.Int()
	_ = r.String()
	r.Int()
	if err := r.Finish(); err != nil {
		t.Fatal(err)
	}
}

func TestReaderStopsAtTheFirstError(t *testing.T) {
	r := NewReader([]byte{5, 0, 0, 0, 'a'})
	if s := r.String(); s != "" || r.Err() == nil {
		t.Fatalf("a string longer than the data: %q, %v", s, r.Err())
	}
	if r.Int() != 0 || r.Finish() == nil {
		t.Error("reads after an error answer zero and the error sticks")
	}
	r = NewReader([]byte{2, 0, 0, 0, 0xff, 0xfe})
	_ = r.String()
	if r.Err() == nil {
		t.Error("bytes that are not UTF-8 are refused, so the call goes through the JSON wire")
	}
	r = NewReader([]byte{1, 2})
	r.U8()
	if r.Finish() == nil {
		t.Error("bytes left after the arguments are an error")
	}
	r = NewReader([]byte{0xff, 0xff, 0xff, 0x7f})
	if xs := ReadSlice(r, (*Reader).Bool); xs != nil || r.Err() == nil {
		t.Error("a count beyond the data allocates nothing and fails")
	}
}

func TestValueOnTheWireIsWhatTheJSONWireParses(t *testing.T) {
	for _, text := range []string{
		`null`, `true`, `false`, `0`, `-12`, `1.5e+300`, `3.0`, `"x"`, `""`, `[]`, `{}`,
		`[1,"a",[null,{"k":[2.25]}]]`, `{"b":1,"a":2,"b":3}`, `{"$undefined":true}`, `{"$num":"NaN"}`,
		`{"$tuple":[1,2]}`, `{"$int":"123456789012345678901234567890"}`, `{"__proto__":{"x":1}}`,
	} {
		want, err := Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		var w Writer
		w.Value(want)
		r := NewReader(w.Bytes())
		got := r.Value()
		if err := r.Finish(); err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		if got.String() != want.String() {
			t.Errorf("%s came back as %s", text, got)
		}
	}
	// What the wrappers write and Go reads, tag by tag.
	var w Writer
	w.U8(tagUndefined)
	w.U8(tagInt)
	w.Int(-7)
	w.U8(tagNumber)
	w.String("1e+16")
	r := NewReader(w.Bytes())
	if v := r.Value(); !v.IsUndefined() {
		t.Errorf("tag 0 is undefined, got %s", v)
	}
	if v := r.Value(); v.Literal() != "-7" {
		t.Errorf("an integer keeps its literal: %s", v)
	}
	if v := r.Value(); v.Literal() != "1e+16" {
		t.Errorf("a number keeps the literal it was sent with: %s", v)
	}
	for _, bad := range []string{"1.", "01", "+1", "1e", "NaN", ""} {
		var w Writer
		w.U8(tagNumber)
		w.String(bad)
		r := NewReader(w.Bytes())
		r.Value()
		if r.Err() == nil {
			t.Errorf("%q is not a JSON number and must not become one", bad)
		}
	}
}

func TestWriterReplacesBytesThatAreNotUTF8AsTheJSONWireDoes(t *testing.T) {
	var w Writer
	w.String("a\xffb\xc3")
	r := NewReader(w.Bytes())
	got := r.String()
	json := Str("a\xffb\xc3").String()
	parsed, err := Parse([]byte(json))
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := parsed.AsString(); got != want {
		t.Errorf("binary wire %q, JSON wire %q", got, want)
	}
}

func TestServeWireKeepsAnAnswerThatDoesNotFitUntilItIsFetched(t *testing.T) {
	big := strings.Repeat("x", 100)
	table := &WireTable{
		Funcs: []WireFunc{
			func(r *Reader, w *Writer) error { w.String(r.String() + "!"); return r.Finish() },
			func(r *Reader, w *Writer) error { w.String(big); return nil },
			func(r *Reader, w *Writer) error { return errors.New("ValueError: no") },
			func(r *Reader, w *Writer) error { panic("boom") },
			func(r *Reader, w *Writer) error { r.Int(); return ErrFallback },
		},
		Names: []string{"shout", "big", "fails", "panics", "fallback"},
	}
	var in Writer
	in.String("hi")
	out := make([]byte, 64)
	n := ServeWire(0, 0, in.Bytes(), out, table)
	if n <= 0 || out[0] != StatusOK {
		t.Fatalf("n %d, status %d", n, out[0])
	}
	if s := NewReader(out[1:n]).String(); s != "hi!" {
		t.Errorf("answer %q", s)
	}
	n = ServeWire(1, 0, nil, out, table)
	if n >= 0 || -n != 1+4+100 {
		t.Fatalf("an answer larger than the buffer answers minus its size, got %d", n)
	}
	token := append([]byte(nil), out[:8]...)
	if ServeWire(OpFlush, 0, token, make([]byte, 10), table) != 0 {
		t.Error("a buffer still too small fetches nothing and keeps the answer")
	}
	large := make([]byte, -n)
	if got := ServeWire(OpFlush, 0, token, large, table); got != -n || large[0] != StatusOK {
		t.Fatalf("flush answered %d", got)
	}
	if ServeWire(OpFlush, 0, token, large, table) != 0 {
		t.Error("an answer is fetched once")
	}
	if n := ServeWire(2, 0, nil, out, table); out[0] != StatusError || string(out[1:n]) != "ValueError: no" {
		t.Errorf("an error answers its text: %q", out[:n])
	}
	if n := ServeWire(3, 0, nil, out, table); out[0] != StatusPanic || string(out[1:n]) != "boom" {
		t.Errorf("a panic answers its text: %q", out[:n])
	}
	if n := ServeWire(4, 0, nil, out, table); n != 1 || out[0] != StatusFallback {
		t.Errorf("arguments that do not decode answer the JSON wire's status: %q", out[:n])
	}
	if n := ServeWire(OpTable, 0, nil, out[:0:0], table); n >= 0 {
		t.Errorf("a zero buffer cannot hold the table: %d", n)
	}
	buf := make([]byte, 256)
	n = ServeWire(OpTable, 0, nil, buf, table)
	if string(buf[1:n]) != TableText(table.Names, nil) || !strings.HasPrefix(string(buf[1:n]), "goany-wire/1\nshout\n") {
		t.Errorf("table %q", buf[1:n])
	}
	if n := ServeWire(99, 0, nil, buf, table); buf[0] != StatusPanic || !strings.Contains(string(buf[1:n]), "no operation 99") {
		t.Errorf("an unknown operation panics: %q", buf[:n])
	}
}

type sumBatch struct{ items []float64 }

func (b sumBatch) Run(r *Reader, w *Writer) error {
	k := r.Float()
	if err := r.Finish(); err != nil {
		return ErrFallback
	}
	WriteSlice(w, b.items, func(w *Writer, x float64) { w.Float(x + k) })
	return nil
}

func (b sumBatch) Rank(r *Reader, w *Writer) error {
	WriteSlice(w, Rank(b.items, r.Float()), (*Writer).U32)
	return nil
}

func TestBatchesLiveBehindHandlesUntilReleased(t *testing.T) {
	table := &WireTable{Batches: []BatchClass{{Name: "SumBatch", New: func(r *Reader) (BatchRunner, error) {
		return sumBatch{ReadSlice(r, (*Reader).Float)}, nil
	}}}}
	before := LiveBatches()
	var in Writer
	in.Count(0)
	WriteSlice(&in, []float64{1, 2, 3}, (*Writer).Float)
	out := make([]byte, 128)
	n := ServeWire(OpBatchNew, 0, in.Bytes(), out, table)
	if n != 9 || out[0] != StatusOK {
		t.Fatalf("new answered %q", out[:n])
	}
	handle := int64(binary.LittleEndian.Uint64(out[1:9]))
	if LiveBatches() != before+1 {
		t.Error("the batch is held")
	}
	var args Writer
	args.Float(10)
	n = ServeWire(OpBatchRun, handle, args.Bytes(), out, table)
	r := NewReader(out[1:n])
	if xs := ReadSlice(r, (*Reader).Float); len(xs) != 3 || xs[2] != 13 {
		t.Errorf("run %v", xs)
	}
	n = ServeWire(OpBatchRank, handle, args.Bytes()[:8], out, table)
	r = NewReader(out[1:n])
	if n := r.Count(); n != 0 {
		t.Errorf("no item is at least 10: %d", n)
	}
	ServeWire(OpBatchFree, handle, nil, out, table)
	if LiveBatches() != before {
		t.Error("a released batch is dropped")
	}
	if n := ServeWire(OpBatchRun, handle, args.Bytes(), out, table); out[0] != StatusPanic || !strings.Contains(string(out[1:n]), "released") {
		t.Errorf("a released handle panics: %q", out[:n])
	}
}

func TestParallelAnswersInOrderAndTheFirstErrorByIndex(t *testing.T) {
	n := 10000
	out, err := Parallel(n, func(i int) (int, error) { return i * 2, nil })
	if err != nil || len(out) != n || out[n-1] != 2*(n-1) {
		t.Fatalf("%v %d", err, len(out))
	}
	_, err = Parallel(n, func(i int) (int, error) {
		if i == 7777 || i == 4321 || i == 9999 {
			return 0, errors.New("item " + string(rune('0'+i%10)))
		}
		return i, nil
	})
	if err == nil || err.Error() != "item 1" {
		t.Errorf("the error of the lowest failing index, as a loop gives it: %v", err)
	}
	_, err = Parallel(n, func(i int) (int, error) {
		if i == 5000 {
			panic("bad item")
		}
		return i, nil
	})
	var p *PanicError
	if !errors.As(err, &p) || p.Value != "bad item" {
		t.Errorf("a panic in a goroutine is returned, not a crash: %v", err)
	}
	small, err := Parallel(3, func(i int) (string, error) { return strings.Repeat("a", i), nil })
	if err != nil || small[2] != "aa" {
		t.Error("few items run inline")
	}
	if out, err := Parallel(0, func(int) (int, error) { return 0, nil }); err != nil || len(out) != 0 {
		t.Error("no items")
	}
}

func TestRankIsStableBestFirstAndTotallyOrdered(t *testing.T) {
	values := []float64{1, 3, math.NaN(), 3, math.Copysign(0, -1), 0, 2}
	got := Rank(values, math.Inf(-1))
	want := []uint32{1, 3, 6, 0, 5, 4}
	if len(got) != len(want) {
		t.Fatalf("%v, want %v (NaN is never at least min)", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%v, want %v: equal results keep the items' order, +0 ranks above -0", got, want)
		}
	}
	if got := Rank([]int64{5, 1, 5}, 2); len(got) != 2 || got[0] != 0 || got[1] != 2 {
		t.Errorf("ints: %v", got)
	}
	if got := Rank([]float64{1, 2}, math.NaN()); len(got) != 0 {
		t.Errorf("nothing is at least NaN: %v", got)
	}
}

func TestSplitJoinedCountsTheSendersUnits(t *testing.T) {
	items := []string{"", "ab", "é😀", "x"}
	text := strings.Join(items, "")
	// JS counts UTF-16 code units (😀 is two), Python code points (one).
	for _, c := range []struct {
		utf16 bool
		ends  []uint32
	}{{true, []uint32{0, 2, 5, 6}}, {false, []uint32{0, 2, 4, 5}}} {
		got, err := SplitJoined(text, c.ends, c.utf16)
		if err != nil || strings.Join(got, "|") != strings.Join(items, "|") {
			t.Errorf("utf16=%v: %q, %v", c.utf16, got, err)
		}
	}
	if _, err := SplitJoined(text, []uint32{0, 2, 4, 6}, true); err == nil {
		t.Error("an end inside a surrogate pair is refused")
	}
	if _, err := SplitJoined("abc", []uint32{2}, false); err == nil {
		t.Error("offsets that leave text over are refused")
	}
	if got, err := SplitJoined("abc", []uint32{1, 3}, false); err != nil || got[1] != "bc" {
		t.Errorf("ASCII: %q %v", got, err)
	}
	var w Writer
	w.WriteJoined([]string{"é😀", "\xff"}, true)
	r := NewReader(w.Bytes())
	if n := r.Count(); n != 2 {
		t.Fatal(n)
	}
	if e := r.Count(); e != 3 {
		t.Errorf("the first result ends at UTF-16 unit 3, got %d", e)
	}
	if e := r.Count(); e != 4 {
		t.Errorf("a byte that is not UTF-8 is one U+FFFD: end %d", e)
	}
	if s := r.String(); s != "é😀�" {
		t.Errorf("%q", s)
	}
}

func TestArgsModeReadsTheJSONArguments(t *testing.T) {
	r := NewReader(append([]byte{1}, `["q", 2]`...))
	a, ok := r.ArgsMode()
	if !ok || len(a.Positional) != 2 {
		t.Fatal("JSON arguments")
	}
	if _, err := Arg(a, 1, "n", String); err == nil || err.Error() != "TypeError: argument 'n': expected a string, got number" {
		t.Errorf("the JSON wire's message: %v", err)
	}
	r = NewReader([]byte{0, 1, 0, 0, 0, 'z'})
	if _, ok := r.ArgsMode(); ok || r.String() != "z" {
		t.Error("binary arguments follow a 0")
	}
}
