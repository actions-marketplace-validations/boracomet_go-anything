package goany

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// The binary wire (go-anything's docs/wire.md): a call whose arguments have the declared shape
// crosses as compact bytes instead of JSON text, read and written by code `bridge` generates per
// function on both sides. Everything is little endian: an int64 or a float64 is 8 bytes, a
// boolean 1, a count or a length 4 (u32), a string its length and its UTF-8 bytes. A list is its
// count and its items, an optional value a presence byte (0 none, 1 a value) and the value, an
// ordered map its count and its keys and values. A goany.Value is tagged:
//
//	0 undefined  1 null  2 false  3 true  4 an integer (int64)  5 a number (its JSON literal)
//	6 a string   7 an array (count, items)  8 an object (count, key and value per member)
//
// An answer is a status byte and what follows it: 0 the result, 1 an error's "Class: message",
// 2 a panic's text, 3 "use the JSON wire for this call" (the arguments did not decode).

// Status is the first byte of an answer of the binary wire.
const (
	StatusOK       byte = 0
	StatusError    byte = 1
	StatusPanic    byte = 2
	StatusFallback byte = 3
)

// Operations of GoAnythingWire other than a function call (a function is its index, from 0).
const (
	OpFlush     = -1 // in: the 8-byte token of an answer that did not fit; out: that answer
	OpTable     = -2 // the names this library answers, for the wrapper to check it was built with it
	OpBatchNew  = -3 // in: the batch's index (u32) and its items; answers its handle (int64)
	OpBatchRun  = -4 // handle; in: the other arguments; answers every item's result
	OpBatchRank = -5 // handle; in: the other arguments and min; answers the indexes, best first
	OpBatchFree = -6 // handle: the batch is dropped
	OpBatchLive = -7 // answers how many batches are held (int64)
)

// Tags of a goany.Value on the binary wire.
const (
	tagUndefined byte = iota
	tagNull
	tagFalse
	tagTrue
	tagInt
	tagNumber
	tagString
	tagArray
	tagObject
)

// ErrFallback is what a wire function answers when its arguments did not decode: the wrapper
// then makes the same call through the JSON wire, which says exactly what was wrong.
var ErrFallback = errors.New("go-anything: the arguments did not decode from the binary wire")

// PanicError is a panic recovered from a goroutine of a batch: it answers as a panic.
type PanicError struct{ Value any }

func (e *PanicError) Error() string { return fmt.Sprint(e.Value) }

// Reader reads the binary wire. The first error sticks: every later read returns a zero value,
// and Err reports it.
type Reader struct {
	buf []byte
	at  int
	err error
}

// NewReader reads b.
func NewReader(b []byte) *Reader { return &Reader{buf: b} }

// Err is the first error, or nil.
func (r *Reader) Err() error { return r.err }

// Finish is Err, or an error when bytes are left unread.
func (r *Reader) Finish() error {
	if r.err == nil && r.at != len(r.buf) {
		r.err = fmt.Errorf("go-anything: %d bytes left after the arguments", len(r.buf)-r.at)
	}
	return r.err
}

func (r *Reader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || n > len(r.buf)-r.at {
		r.err = errors.New("go-anything: wire data ended early")
		return nil
	}
	out := r.buf[r.at : r.at+n]
	r.at += n
	return out
}

// U8 reads one byte.
func (r *Reader) U8() byte {
	b := r.take(1)
	if b == nil {
		return 0
	}
	return b[0]
}

// Count reads a count or a length (u32).
func (r *Reader) Count() int {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return int(binary.LittleEndian.Uint32(b))
}

// Int reads an int64.
func (r *Reader) Int() int64 {
	b := r.take(8)
	if b == nil {
		return 0
	}
	return int64(binary.LittleEndian.Uint64(b))
}

// Float reads a float64.
func (r *Reader) Float() float64 {
	b := r.take(8)
	if b == nil {
		return 0
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(b))
}

// IntFromFloat reads a JS number that must be an integer (a JS caller has no int64).
func (r *Reader) IntFromFloat() int64 {
	f := r.Float()
	if r.err == nil && (f != math.Trunc(f) || f < -(1<<63) || f >= 1<<63) {
		r.err = fmt.Errorf("go-anything: %v is not an int64", f)
	}
	return int64(f)
}

// Bool reads a boolean.
func (r *Reader) Bool() bool { return r.U8() != 0 }

// String reads a string: its length and UTF-8 bytes. Bytes that are not UTF-8 are an error.
func (r *Reader) String() string {
	b := r.take(r.Count())
	if r.err != nil {
		return ""
	}
	if !utf8.Valid(b) {
		r.err = errors.New("go-anything: a string on the wire is not UTF-8")
		return ""
	}
	return string(b)
}

// Bytes reads bytes: their length and the bytes, copied.
func (r *Reader) Bytes() []byte {
	b := r.take(r.Count())
	if r.err != nil {
		return nil
	}
	return append([]byte{}, b...)
}

// Present reads the presence byte of an optional value.
func (r *Reader) Present() bool { return r.U8() != 0 }

// ReadSlice reads a list of items.
func ReadSlice[T any](r *Reader, item func(*Reader) T) []T {
	n := r.Count()
	if r.err != nil {
		return nil
	}
	if n > len(r.buf)-r.at {
		// Every item takes at least a byte: a count beyond the bytes left is broken data.
		r.err = errors.New("go-anything: wire data ended early")
		return nil
	}
	out := make([]T, 0, n)
	for i := 0; i < n && r.err == nil; i++ {
		out = append(out, item(r))
	}
	return out
}

// ReadPtr reads an optional value: nil when it is absent.
func ReadPtr[T any](r *Reader, inner func(*Reader) T) *T {
	if !r.Present() {
		return nil
	}
	v := inner(r)
	return &v
}

// Value reads a tagged goany.Value. It is the value the JSON wire would have parsed from the
// same argument: numbers keep their literal, objects their key order, markers are objects.
func (r *Reader) Value() Value { return r.value(0) }

func (r *Reader) value(depth int) Value {
	if depth > 10000 {
		r.err = errors.New("go-anything: a value nests too deep for the wire")
		return Value{}
	}
	switch tag := r.U8(); tag {
	case tagUndefined:
		return Undefined()
	case tagNull:
		return Null()
	case tagFalse:
		return Bool(false)
	case tagTrue:
		return Bool(true)
	case tagInt:
		return Int(r.Int())
	case tagNumber:
		lit := r.String()
		if r.err == nil && !isNumberLiteral(lit) {
			r.err = fmt.Errorf("go-anything: %q is not a JSON number", lit)
		}
		return Value{kind: KindNumber, text: lit}
	case tagString:
		return Str(r.String())
	case tagArray:
		n := r.Count()
		if n > len(r.buf)-r.at {
			r.take(n)
			return Value{}
		}
		items := make([]Value, 0, n)
		for i := 0; i < n && r.err == nil; i++ {
			items = append(items, r.value(depth+1))
		}
		return Array(items...)
	case tagObject:
		n := r.Count()
		if n > len(r.buf)-r.at {
			r.take(n)
			return Value{}
		}
		members := make([]Member, 0, n)
		for i := 0; i < n && r.err == nil; i++ {
			k := r.String()
			members = append(members, Member{k, r.value(depth + 1)})
		}
		return Object(members...)
	default:
		if r.err == nil {
			r.err = fmt.Errorf("go-anything: unknown value tag %d", tag)
		}
		return Value{}
	}
}

// isNumberLiteral is whether s is a JSON number literal.
func isNumberLiteral(s string) bool {
	i := 0
	if i < len(s) && s[i] == '-' {
		i++
	}
	switch {
	case i < len(s) && s[i] == '0':
		i++
	case i < len(s) && s[i] >= '1' && s[i] <= '9':
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	default:
		return false
	}
	if i < len(s) && s[i] == '.' {
		i++
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	return i == len(s)
}

// Writer writes the binary wire.
type Writer struct{ buf []byte }

// Bytes is what was written.
func (w *Writer) Bytes() []byte { return w.buf }

// U8 writes one byte.
func (w *Writer) U8(b byte) { w.buf = append(w.buf, b) }

// Count writes a count or a length (u32).
func (w *Writer) Count(n int) { w.buf = binary.LittleEndian.AppendUint32(w.buf, uint32(n)) }

// Int writes an int64.
func (w *Writer) Int(n int64) { w.buf = binary.LittleEndian.AppendUint64(w.buf, uint64(n)) }

// Float writes a float64.
func (w *Writer) Float(f float64) {
	w.buf = binary.LittleEndian.AppendUint64(w.buf, math.Float64bits(f))
}

// U32 writes a u32.
func (w *Writer) U32(n uint32) { w.buf = binary.LittleEndian.AppendUint32(w.buf, n) }

// IntAsFloat writes an int64 as a JS number, as JSON.parse reads its literal: the nearest float64.
func (w *Writer) IntAsFloat(n int64) { w.Float(float64(n)) }

// Bool writes a boolean.
func (w *Writer) Bool(b bool) {
	if b {
		w.U8(1)
	} else {
		w.U8(0)
	}
}

// String writes a string. Bytes that are not UTF-8 become U+FFFD one by one, as the JSON wire
// writes them (encoding/json), so both wires give the caller the same text.
func (w *Writer) String(s string) {
	if utf8.ValidString(s) {
		w.Count(len(s))
		w.buf = append(w.buf, s...)
		return
	}
	at := len(w.buf)
	w.Count(0)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			w.buf = append(w.buf, "�"...)
		} else {
			w.buf = append(w.buf, s[i:i+size]...)
		}
		i += size
	}
	binary.LittleEndian.PutUint32(w.buf[at:], uint32(len(w.buf)-at-4))
}

// WriteBytes writes bytes: their length and the bytes.
func (w *Writer) WriteBytes(b []byte) {
	w.Count(len(b))
	w.buf = append(w.buf, b...)
}

// WriteSlice writes a list; a nil slice is an empty list, as the JSON wire writes it.
func WriteSlice[T any](w *Writer, xs []T, item func(*Writer, T)) {
	w.Count(len(xs))
	for _, x := range xs {
		item(w, x)
	}
}

// WritePtr writes an optional value: absent for nil.
func WritePtr[T any](w *Writer, p *T, inner func(*Writer, T)) {
	if p == nil {
		w.U8(0)
		return
	}
	w.U8(1)
	inner(w, *p)
}

// WriteMap writes an ordered map, keys in order; a nil map is empty.
func WriteMap[T any](w *Writer, m *Map[T], item func(*Writer, T)) {
	w.Count(m.Len())
	for k, x := range m.All() {
		w.String(k)
		item(w, x)
	}
}

// WriteOptMap writes an optional ordered map: absent for nil.
func WriteOptMap[T any](w *Writer, m *Map[T], item func(*Writer, T)) {
	if m == nil {
		w.U8(0)
		return
	}
	w.U8(1)
	WriteMap(w, m, item)
}

// Value writes a tagged goany.Value. A number keeps its literal; a marker object is an object,
// which the wrapper reads back as the JSON wire's markers.
func (w *Writer) Value(v Value) {
	switch v.kind {
	case KindNull:
		w.U8(tagNull)
	case KindBool:
		if v.b {
			w.U8(tagTrue)
		} else {
			w.U8(tagFalse)
		}
	case KindNumber:
		w.U8(tagNumber)
		w.String(v.text)
	case KindString:
		w.U8(tagString)
		w.String(v.text)
	case KindArray:
		w.U8(tagArray)
		w.Count(len(v.arr))
		for _, x := range v.arr {
			w.Value(x)
		}
	case KindObject:
		w.U8(tagObject)
		w.Count(len(v.obj))
		for _, m := range v.obj {
			w.String(m.Key)
			w.Value(m.Value)
		}
	}
}

// WireFunc answers one function call of the binary wire: it reads the arguments from r, calls
// the port and writes the result to w. ErrFallback sends the caller to the JSON wire; another
// error is the port's.
type WireFunc func(r *Reader, w *Writer) error

// WireTable is what a port module's GoAnythingWire answers: its functions by index, and its
// batch classes by index, with their names for OpTable.
type WireTable struct {
	Funcs   []WireFunc
	Names   []string
	Batches []BatchClass
}

// pending holds answers that did not fit the caller's buffer, by token, until it fetches them
// with OpFlush and a buffer large enough.
var pending = struct {
	sync.Mutex
	next    uint64
	answers map[uint64][]byte
}{answers: map[uint64][]byte{}}

// ServeWire answers one call of GoAnythingWire, writing the answer into out (the caller's
// buffer). It returns the answer's length, or minus its length when it did not fit: the answer
// is then kept and out holds the 8-byte token that fetches it (OpFlush).
func ServeWire(op, handle int64, in, out []byte, t *WireTable) int64 {
	if op == OpFlush {
		if len(in) != 8 {
			return 0
		}
		token := binary.LittleEndian.Uint64(in)
		pending.Lock()
		answer, ok := pending.answers[token]
		if ok && len(answer) <= len(out) {
			delete(pending.answers, token)
		}
		pending.Unlock()
		if !ok || len(answer) > len(out) {
			return 0
		}
		return int64(copy(out, answer))
	}
	w := &Writer{buf: out[:0]}
	answer(op, handle, in, w, t)
	if len(w.buf) <= len(out) && (len(w.buf) == 0 || &w.buf[0] == &out[0]) {
		return int64(len(w.buf))
	}
	if len(w.buf) <= len(out) {
		return int64(copy(out, w.buf))
	}
	pending.Lock()
	pending.next++
	token := pending.next
	pending.answers[token] = w.buf
	pending.Unlock()
	if len(out) >= 8 {
		binary.LittleEndian.PutUint64(out, token)
	}
	return -int64(len(w.buf))
}

// answer writes the status byte and what follows it.
func answer(op, handle int64, in []byte, w *Writer, t *WireTable) {
	w.U8(StatusOK)
	defer func() {
		if r := recover(); r != nil {
			w.buf = append(w.buf[:0], StatusPanic)
			w.buf = append(w.buf, fmt.Sprint(r)...)
		}
	}()
	err := dispatch(op, handle, in, w, t)
	var p *PanicError
	switch {
	case err == nil:
	case errors.Is(err, ErrFallback):
		w.buf = append(w.buf[:0], StatusFallback)
	case errors.As(err, &p):
		w.buf = append(w.buf[:0], StatusPanic)
		w.buf = append(w.buf, fmt.Sprint(p.Value)...)
	default:
		w.buf = append(w.buf[:0], StatusError)
		w.buf = append(w.buf, err.Error()...)
	}
}

func dispatch(op, handle int64, in []byte, w *Writer, t *WireTable) error {
	r := NewReader(in)
	switch {
	case op >= 0 && op < int64(len(t.Funcs)):
		return t.Funcs[op](r, w)
	case op == OpTable:
		names := make([]string, 0, len(t.Batches))
		for _, b := range t.Batches {
			names = append(names, b.Name)
		}
		w.buf = append(w.buf, TableText(t.Names, names)...)
		return nil
	case op == OpBatchNew:
		i := r.Count()
		if r.Err() != nil || i >= len(t.Batches) {
			panic(fmt.Sprintf("go-anything: no batch class %d in this port module", i))
		}
		b, err := t.Batches[i].New(r)
		if err != nil {
			return err
		}
		w.Int(holdBatch(t.Batches[i].Name, b))
		return nil
	case op == OpBatchRun, op == OpBatchRank:
		b := lookupBatch(handle)
		if op == OpBatchRun {
			return b.Run(r, w)
		}
		return b.Rank(r, w)
	case op == OpBatchFree:
		releaseBatch(handle)
		return nil
	case op == OpBatchLive:
		w.Int(int64(LiveBatches()))
		return nil
	}
	panic(fmt.Sprintf("go-anything: no operation %d in this port module", op))
}

// TableText is OpTable's answer: the wire version, then one line per function and, after a line
// ";", one per batch class. The wrapper compares it with the names it was generated with, so a
// library built from other signatures is never called by index.
func TableText(funcs, batches []string) string {
	var b strings.Builder
	b.WriteString("goany-wire/1\n")
	for _, f := range funcs {
		b.WriteString(f + "\n")
	}
	b.WriteString(";\n")
	for _, n := range batches {
		b.WriteString(n + "\n")
	}
	return b.String()
}

// Batches: a batch class keeps many values of one parameter of a function in Go, and runs the
// function over all of them per call, on all cores (rust-anything's `codegen_batch`, with a
// goroutine pool where it uses rayon).

// BatchRunner is one batch: Run answers the result of every item, in order; Rank the indexes of
// the items whose result is at least min, highest first.
type BatchRunner interface {
	Run(r *Reader, w *Writer) error
	Rank(r *Reader, w *Writer) error
}

// BatchClass is one batch class of a port module: its name and how to build one from its items.
type BatchClass struct {
	Name string
	New  func(r *Reader) (BatchRunner, error)
}

var batchObjects = struct {
	sync.Mutex
	next int64
	live map[int64]BatchRunner
}{live: map[int64]BatchRunner{}}

// LiveBatches is how many batches are held: built and not released.
func LiveBatches() int {
	batchObjects.Lock()
	defer batchObjects.Unlock()
	return len(batchObjects.live)
}

func holdBatch(_ string, b BatchRunner) int64 {
	batchObjects.Lock()
	defer batchObjects.Unlock()
	batchObjects.next++
	batchObjects.live[batchObjects.next] = b
	return batchObjects.next
}

func lookupBatch(handle int64) BatchRunner {
	batchObjects.Lock()
	defer batchObjects.Unlock()
	b, ok := batchObjects.live[handle]
	if !ok {
		panic(fmt.Sprintf("go-anything: no batch %d: it was released, or never made", handle))
	}
	return b
}

func releaseBatch(handle int64) {
	batchObjects.Lock()
	defer batchObjects.Unlock()
	delete(batchObjects.live, handle)
}

// Parallel calls f for every index below n on all cores and returns the results in order. When
// calls fail, it returns the error of the lowest index, as calling f in a loop and stopping at
// the first error would; a panic is recovered and returned as a *PanicError.
func Parallel[R any](n int, f func(i int) (R, error)) ([]R, error) {
	out := make([]R, n)
	call := func(i int) (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = &PanicError{r}
			}
		}()
		out[i], err = f(i)
		return err
	}
	workers := runtime.GOMAXPROCS(0)
	const minChunk = 64
	if workers < 2 || n < 2*minChunk {
		for i := range n {
			if err := call(i); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	chunk := max(minChunk, n/(workers*8))
	var next atomic.Int64
	var failed struct {
		sync.Mutex
		at  int
		err error
	}
	failed.at = n
	var failedAt atomic.Int64
	failedAt.Store(int64(n))
	var wg sync.WaitGroup
	for range min(workers, (n+chunk-1)/chunk) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				start := int(next.Add(int64(chunk))) - chunk
				if start >= n || int64(start) > failedAt.Load() {
					return
				}
				for i := start; i < min(start+chunk, n); i++ {
					if int64(i) > failedAt.Load() {
						break
					}
					if err := call(i); err != nil {
						failed.Lock()
						if i < failed.at {
							failed.at, failed.err = i, err
							failedAt.Store(int64(i))
						}
						failed.Unlock()
						break
					}
				}
			}
		}()
	}
	wg.Wait()
	if failed.err != nil {
		return nil, failed.err
	}
	return out, nil
}

// Rankable is a result a batch can rank.
type Rankable interface{ ~int64 | ~float64 }

// Rank is the default rank of a batch: the indexes of the results at least min, highest result
// first, equal results in the items' order (a stable sort, as JS `sort` and Python `sorted` are),
// by the total order of floats rust-anything's `total_cmp` uses (NaN is never at least min).
func Rank[T Rankable](results []T, min float64) []uint32 {
	type hit struct {
		key uint64
		at  uint32
	}
	hits := make([]hit, 0, len(results))
	for i, r := range results {
		if f := float64(r); f >= min {
			hits = append(hits, hit{totalKey(f), uint32(i)})
		}
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].key > hits[b].key })
	order := make([]uint32, len(hits))
	for i, h := range hits {
		order[i] = h.at
	}
	return order
}

// totalKey orders floats as unsigned integers do: -0 below +0, as total_cmp orders them.
func totalKey(f float64) uint64 {
	bits := math.Float64bits(f)
	if bits>>63 == 1 {
		return ^bits
	}
	return bits | 1<<63
}

// SplitJoined splits text, the items joined into one string, at the end offsets the wrapper
// sent: UTF-16 code units from JS (utf16), code points from Python.
func SplitJoined(text string, ends []uint32, utf16 bool) ([]string, error) {
	out := make([]string, 0, len(ends))
	ascii := true
	for i := 0; i < len(text); i++ {
		if text[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	from, unit := 0, 0
	for _, e := range ends {
		end := int(e)
		if ascii {
			if end < from || end > len(text) {
				return nil, errors.New("go-anything: the items' offsets do not fit their text")
			}
			out = append(out, text[from:end])
			from = end
			continue
		}
		at := from
		for unit < end {
			if at >= len(text) {
				return nil, errors.New("go-anything: the items' offsets do not fit their text")
			}
			r, size := utf8.DecodeRuneInString(text[at:])
			at += size
			unit++
			if utf16 && r > 0xFFFF {
				unit++
			}
		}
		if unit != end {
			return nil, errors.New("go-anything: an item ends inside a character")
		}
		out = append(out, text[from:at])
		from = at
	}
	if from != len(text) {
		return nil, errors.New("go-anything: the items' offsets do not fit their text")
	}
	return out, nil
}

// ReadJoined reads string items: their count, each one's end offset (u32) and the joined text.
func (r *Reader) ReadJoined(utf16 bool) []string {
	n := r.Count()
	if r.err != nil {
		return nil
	}
	if n > (len(r.buf)-r.at)/4 {
		r.err = errors.New("go-anything: wire data ended early")
		return nil
	}
	ends := make([]uint32, n)
	for i := range ends {
		ends[i] = uint32(r.Count())
	}
	text := r.String()
	if r.err != nil {
		return nil
	}
	items, err := SplitJoined(text, ends, utf16)
	if err != nil {
		r.err = err
	}
	return items
}

// WriteJoined writes string results: their count, each one's end offset in the receiver's units
// (UTF-16 code units for JS, code points for Python) and the joined text.
func (w *Writer) WriteJoined(items []string, utf16 bool) {
	w.Count(len(items))
	end := 0
	for _, s := range items {
		s = validUTF8(s)
		if utf16 {
			for _, r := range s {
				end++
				if r > 0xFFFF {
					end++
				}
			}
		} else {
			end += utf8.RuneCountInString(s)
		}
		w.Count(end)
	}
	at := len(w.buf)
	w.Count(0)
	for _, s := range items {
		w.buf = append(w.buf, validUTF8(s)...)
	}
	binary.LittleEndian.PutUint32(w.buf[at:], uint32(len(w.buf)-at-4))
}

// validUTF8 is s with each byte that is not UTF-8 replaced by U+FFFD, as encoding/json writes it.
func validUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteString("\uFFFD")
		} else {
			b.WriteString(s[i : i+size])
		}
		i += size
	}
	return b.String()
}

// ArgsMode reads the first byte of a batch call's arguments: 1 when they follow as a JSON array
// (the wrapper sends that when they do not fit the binary wire), which it returns parsed.
func (r *Reader) ArgsMode() (*Args, bool) {
	if r.U8() != 1 {
		return nil, false
	}
	rest := r.take(len(r.buf) - r.at)
	v, err := Parse(rest)
	if err != nil || v.kind != KindArray {
		panic(fmt.Sprintf("go-anything: the arguments of a batch call are not a JSON array: %v", err))
	}
	return &Args{Positional: v.arr}, true
}
