package skills_test

// The Go code of the guides that examples_b_test.go runs, verbatim from their SKILL.md, as in
// snippets_test.go. It is a file of its own so that a group of guides can be added without
// editing the others.

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf16"
)

// --- verify-session-restore ---

type SessionWindow struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	Draft string `json:"draft,omitempty"`
}

// restoreSession reads the newest copy that parses. dropped names the entries it could not use.
func restoreSession(newestFirst ...[]byte) (windows []SessionWindow, dropped []string, err error) {
	for _, raw := range newestFirst {
		var file struct {
			Windows []json.RawMessage `json:"windows"`
		}
		if err = json.Unmarshal(raw, &file); err != nil {
			continue
		}
		for i, entry := range file.Windows {
			var w SessionWindow
			if e := json.Unmarshal(entry, &w); e != nil || w.ID == "" {
				dropped = append(dropped, fmt.Sprintf("window %d", i))
				continue
			}
			windows = append(windows, w)
		}
		return windows, dropped, nil
	}
	return nil, nil, fmt.Errorf("no copy of the session can be read: %w", err)
}

var errNotRestored = errors.New("session not restored yet: nothing saved")

type SessionSaver struct {
	mu       sync.Mutex
	restored bool
	Write    func([]byte) error
}

func (s *SessionSaver) Restored() { s.mu.Lock(); s.restored = true; s.mu.Unlock() }

func (s *SessionSaver) Save(state []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.restored {
		return errNotRestored
	}
	return s.Write(state)
}

// --- verify-profile-isolation ---

func profileFolder(profile string) (string, error) {
	if profile == "" || profile == "." || profile == ".." {
		return "", fmt.Errorf("invalid profile name %q", profile)
	}
	clean := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, strings.ToLower(profile))
	if clean == profile {
		return clean, nil
	}
	sum := sha256.Sum256([]byte(profile))
	return clean + "-" + hex.EncodeToString(sum[:4]), nil
}

func childEnv(base []string, profile string) []string {
	return append(slices.Clone(base), "APP_PROFILE="+profile)
}

// --- verify-idle-work ---

func mergeStreams(a, b <-chan string, emit func(string)) {
	for a != nil || b != nil {
		select {
		case v, ok := <-a:
			if !ok {
				a = nil // never ready again
				continue
			}
			emit(v)
		case v, ok := <-b:
			if !ok {
				b = nil
				continue
			}
			emit(v)
		}
	}
}

func batchByDelay(in <-chan string, delay time.Duration, flush func([]string)) {
	var pending []string
	var due <-chan time.Time // nil, so never ready, while nothing is pending
	for {
		select {
		case item, ok := <-in:
			if !ok {
				if len(pending) > 0 {
					flush(pending)
				}
				return
			}
			pending = append(pending, item)
			if due == nil {
				due = time.After(delay)
			}
		case <-due:
			flush(pending)
			pending, due = nil, nil
		}
	}
}

// --- verify-native-install ---

func libraryTarget(hostOS, hostArch string, musl bool) (string, error) {
	systems := map[string]string{"darwin": "darwin", "linux": "linux", "win32": "windows", "windows": "windows"}
	arches := map[string]string{
		"x64": "amd64", "x86_64": "amd64", "amd64": "amd64",
		"arm64": "arm64", "aarch64": "arm64",
	}
	goos, goarch := systems[strings.ToLower(hostOS)], arches[strings.ToLower(hostArch)]
	if goos == "" || goarch == "" {
		return "", fmt.Errorf("no build for %s/%s", hostOS, hostArch)
	}
	if musl {
		return "", fmt.Errorf("no build for %s/%s with musl: this library needs glibc", hostOS, hostArch)
	}
	return goos + "-" + goarch, nil
}

func explainStartFailure(path string, err error) string {
	_, statErr := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) && statErr == nil:
		return "present, but its loader is missing: it was built for another C library"
	case errors.Is(err, fs.ErrNotExist):
		return "not installed"
	case errors.Is(err, syscall.ENOEXEC):
		return "built for another system or processor"
	case errors.Is(err, fs.ErrPermission):
		return "not executable, or blocked by the system"
	}
	return err.Error()
}

// --- port-agent-tools ---

type ToolDelta struct {
	Index          int
	ID, Name, Args string
}

type ToolCall struct {
	ID, Name string
	Args     json.RawMessage
}

func assembleToolCalls(deltas []ToolDelta, finished bool) ([]ToolCall, error) {
	if !finished {
		return nil, errors.New("the stream ended early: no tool call is complete")
	}
	var calls []ToolCall
	for _, d := range deltas {
		switch {
		case d.Index < 0 || d.Index > len(calls):
			return nil, fmt.Errorf("tool call %d came before call %d", d.Index, len(calls))
		case d.Index == len(calls):
			calls = append(calls, ToolCall{})
		}
		c := &calls[d.Index]
		c.ID, c.Name = c.ID+d.ID, c.Name+d.Name
		c.Args = append(c.Args, d.Args...)
	}
	for i := range calls {
		if len(calls[i].Args) == 0 {
			calls[i].Args = json.RawMessage("{}") // a tool without parameters
		}
		if !json.Valid(calls[i].Args) {
			return nil, fmt.Errorf("the arguments of %s are not valid JSON", calls[i].Name)
		}
	}
	return calls, nil
}

var errOutcomeUnknown = errors.New("started before, outcome unknown: check, do not run again")

type EffectLedger struct {
	mu   sync.Mutex         // held during the effect: one effect at a time
	runs map[string]*string // by call id, nil while the outcome is unknown; on disk if a restart may retry
}

func (l *EffectLedger) Once(callID string, effect func() (string, error)) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if result, seen := l.runs[callID]; seen {
		if result == nil {
			return "", errOutcomeUnknown
		}
		return *result, nil
	}
	l.runs[callID] = nil
	result, err := effect()
	if err != nil {
		return "", err
	}
	l.runs[callID] = &result
	return result, nil
}

// --- verify-async-writes ---

type AsyncWriter struct {
	queue chan []byte
	done  chan struct{}
	mu    sync.Mutex
	err   error
}

// newAsyncWriter writes to w from one goroutine; at most waiting writes are kept in memory.
func newAsyncWriter(w io.Writer, waiting int) *AsyncWriter {
	a := &AsyncWriter{queue: make(chan []byte, waiting), done: make(chan struct{})}
	go func() {
		defer close(a.done)
		buffered := bufio.NewWriter(w)
		for p := range a.queue {
			if a.first(nil) == nil {
				_, err := buffered.Write(p)
				a.first(err)
			}
		}
		a.first(buffered.Flush())
	}()
	return a
}

// first keeps the first error and returns it.
func (a *AsyncWriter) first(err error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err == nil {
		a.err = err
	}
	return a.err
}

// Write is for one producer, which also calls Close.
func (a *AsyncWriter) Write(p []byte) (int, error) {
	if err := a.first(nil); err != nil {
		return 0, err
	}
	a.queue <- bytes.Clone(p)
	return len(p), nil
}

// Close waits for every write and returns the first error of any of them.
func (a *AsyncWriter) Close() error {
	close(a.queue)
	<-a.done
	return a.first(nil)
}

// --- port-kafka-consumer ---

type PartitionTracker struct {
	mu         sync.Mutex
	generation int
	waiting    []int64 // delivered and not committed yet, in delivery order
	finished   map[int64]bool
}

// Assign starts a new assignment and forgets the messages of the one before.
func (t *PartitionTracker) Assign() (generation int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.generation++
	t.waiting, t.finished = nil, map[int64]bool{}
	return t.generation
}

func (t *PartitionTracker) Delivered(offset int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.waiting = append(t.waiting, offset)
}

// Finished reports the offset to commit, if this message lets the commit move.
func (t *PartitionTracker) Finished(generation int, offset int64) (commit int64, move bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if generation != t.generation {
		return 0, false
	}
	t.finished[offset] = true
	for len(t.waiting) > 0 && t.finished[t.waiting[0]] {
		commit, move = t.waiting[0]+1, true
		delete(t.finished, t.waiting[0])
		t.waiting = t.waiting[1:]
	}
	return commit, move
}

// --- verify-file-identity ---

func sameTarget(a, b string) (bool, error) {
	ia, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(ia, ib), nil
}

type FileChange string

const (
	FileSame      FileChange = "same"
	FileReplaced  FileChange = "replaced"  // open the path again, read from 0
	FileTruncated FileChange = "truncated" // same file, read from 0
	FileGone      FileChange = "gone"      // may come back: try again
)

func compareWithOpen(path string, open *os.File, readUpTo int64) (FileChange, error) {
	held, err := open.Stat()
	if err != nil {
		return "", err
	}
	now, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return FileGone, nil
	case err != nil:
		return "", err
	case !os.SameFile(held, now):
		return FileReplaced, nil
	case now.Size() < readUpTo:
		return FileTruncated, nil
	}
	return FileSame, nil
}

// --- port-plugin-contracts ---

type HostPlugin interface{ Name() string }

// BeforeSaveHook is optional.
type BeforeSaveHook interface {
	BeforeSave(doc string) (string, error)
}

// findHook looks for an optional hook in a plugin and in what it wraps.
func findHook[H any](p HostPlugin) (H, bool) {
	for {
		if hook, ok := p.(H); ok {
			return hook, true
		}
		wrapper, ok := p.(interface{ Unwrap() HostPlugin })
		if !ok {
			var none H
			return none, false
		}
		p = wrapper.Unwrap()
	}
}

// runBeforeSave returns doc unchanged when the plugin has no hook or fails.
func runBeforeSave(p HostPlugin, doc string) (out string, err error) {
	hook, ok := findHook[BeforeSaveHook](p)
	if !ok {
		return doc, nil
	}
	defer func() {
		if r := recover(); r != nil {
			out, err = doc, fmt.Errorf("plugin %s panicked: %v", p.Name(), r)
		}
	}()
	if out, err = hook.BeforeSave(doc); err != nil {
		return doc, fmt.Errorf("plugin %s: %w", p.Name(), err)
	}
	return out, nil
}

func hostSupports(host, wanted string) (bool, error) {
	var hMajor, hMinor, wMajor, wMinor int
	if _, err := fmt.Sscanf(host, "%d.%d", &hMajor, &hMinor); err != nil {
		return false, fmt.Errorf("host version %q: %w", host, err)
	}
	if _, err := fmt.Sscanf(wanted, "%d.%d", &wMajor, &wMinor); err != nil {
		return false, fmt.Errorf("wanted version %q: %w", wanted, err)
	}
	return hMajor == wMajor && hMinor >= wMinor, nil
}

// --- port-command-routing ---

type CommandRouter struct {
	Commands map[string]bool     // "remote", "remote add"
	Aliases  map[string][]string // "ra": {"remote", "add"}
}

func (r CommandRouter) Resolve(args []string) (command string, rest []string, err error) {
	followed := map[string]bool{}
	for {
		for n := len(args); n > 0; n-- {
			if name := strings.Join(args[:n], " "); r.Commands[name] {
				return name, args[n:], nil
			}
		}
		if len(args) == 0 {
			return "", nil, errors.New("no command given")
		}
		expansion, ok := r.Aliases[args[0]]
		if !ok {
			return "", nil, fmt.Errorf("unknown command %q", args[0])
		}
		if followed[args[0]] {
			return "", nil, fmt.Errorf("alias %q leads back to itself", args[0])
		}
		followed[args[0]] = true
		args = slices.Concat(expansion, args[1:])
	}
}

func expandAbbreviation(names []string, typed string) (string, error) {
	var matches []string
	for _, name := range names {
		if name == typed {
			return name, nil
		}
		if typed != "" && strings.HasPrefix(name, typed) {
			matches = append(matches, name)
		}
	}
	sort.Strings(matches)
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("unknown command %q", typed)
	case 1:
		return matches[0], nil
	}
	return "", fmt.Errorf("%q is ambiguous: %s", typed, strings.Join(matches, ", "))
}

// --- verify-text-positions ---

// byteOffset turns a UTF-16 position in a line into a byte offset. A position past the end is the
// end, and one inside a surrogate pair is the start of its character.
func byteOffset(line string, units int) int {
	for i, r := range line {
		size := utf16.RuneLen(r)
		if units < size {
			return i
		}
		units -= size
	}
	return len(line)
}

// utf16Column is the other way: the UTF-16 position of a byte offset in a line.
func utf16Column(line string, offset int) int {
	units := 0
	for i, r := range line {
		if i >= offset {
			break
		}
		units += utf16.RuneLen(r)
	}
	return units
}

// lineStarts gives the byte offset of each line, ended as LSP says: \n, \r\n or a lone \r.
func lineStarts(text string) []int {
	starts := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\r' && i+1 < len(text) && text[i+1] == '\n' {
			i++
		} else if text[i] != '\n' && text[i] != '\r' {
			continue
		}
		starts = append(starts, i+1)
	}
	return starts
}

// --- port-editor-behavior ---

// TextEdit replaces the bytes From..To of the old text.
type TextEdit struct {
	From, To int
	Text     string
}

// applyEdits applies edits whose positions are all in the old text, and moves the caret with it.
// A caret where text is inserted stays before it, unless after is set.
func applyEdits(old string, edits []TextEdit, caret int, after bool) (string, int, error) {
	sorted := slices.Clone(edits)
	slices.SortStableFunc(sorted, func(a, b TextEdit) int { return cmp.Compare(a.From, b.From) })
	var out strings.Builder
	pos, moved := 0, caret
	for _, e := range sorted {
		if e.From < pos || e.To < e.From || e.To > len(old) {
			return "", 0, fmt.Errorf("edit %d..%d overlaps another one or is outside the text", e.From, e.To)
		}
		out.WriteString(old[pos:e.From])
		switch {
		case caret > e.From && caret >= e.To, caret == e.From && caret == e.To && after:
			moved += len(e.Text) - (e.To - e.From)
		case caret > e.From: // the text around the caret was replaced
			moved += e.From - caret
		}
		out.WriteString(e.Text)
		pos = e.To
	}
	out.WriteString(old[pos:])
	return out.String(), moved, nil
}

type EditRecord struct {
	Kind        string // "type" or "delete"
	Start, End  int    // where the edit began, and the caret after it
	Composition int    // not 0 while an input method composes; the same number until it ends
	At          time.Time
}

func sameUndoStep(prev, next EditRecord, pause time.Duration) bool {
	if prev.Composition != 0 || next.Composition != 0 {
		return prev.Composition == next.Composition
	}
	return prev.Kind == next.Kind && prev.End == next.Start && next.At.Sub(prev.At) <= pause
}

// --- verify-audio-cuts ---

// frameAt is the frame at a time given in ticks, halves rounded up. Times are not negative.
func frameAt(ticks, ticksPerSecond, rate int64) int64 {
	whole, part := ticks/ticksPerSecond, ticks%ticksPerSecond
	return whole*rate + (2*part*rate+ticksPerSecond)/(2*ticksPerSecond)
}

// segmentFrames gives the length of each segment between cuts, so that they add up to the whole.
func segmentFrames(cuts []int64, ticksPerSecond, rate int64) []int64 {
	var lengths []int64
	for i := 1; i < len(cuts); i++ {
		from, to := frameAt(cuts[i-1], ticksPerSecond, rate), frameAt(cuts[i], ticksPerSecond, rate)
		lengths = append(lengths, to-from)
	}
	return lengths
}

// crossfade joins two interleaved clips over fade frames with linear gains that add up to 1.
func crossfade(a, b []float32, fade, channels int) ([]float32, error) {
	n := fade * channels
	if channels < 1 || fade < 0 || len(a)%channels != 0 || len(b)%channels != 0 || n > len(a) || n > len(b) {
		return nil, errors.New("the clips must be whole frames and at least as long as the fade")
	}
	out := slices.Clone(a[:len(a)-n])
	tail := a[len(a)-n:]
	for i := range n {
		in := (float32(i/channels) + 0.5) / float32(fade)
		out = append(out, tail[i]*(1-in)+b[i]*in)
	}
	return append(out, b[n:]...), nil
}

// --- verify-buffer-reuse ---

type Frame struct {
	Width, Height int
	Pix           []byte // 4 bytes per pixel, rows without padding
}

type FramePool struct{ frames sync.Pool }

// Get returns a frame of zeros, in used memory when there is enough of it.
func (p *FramePool) Get(width, height int) *Frame {
	f, _ := p.frames.Get().(*Frame)
	if f == nil {
		f = &Frame{}
	}
	size := width * height * 4
	if cap(f.Pix) < size {
		f.Pix = make([]byte, size)
	}
	f.Width, f.Height, f.Pix = width, height, f.Pix[:size]
	clear(f.Pix)
	return f
}

// Put gives the memory to the next Get. The caller must not touch the frame again.
func (p *FramePool) Put(f *Frame) { p.frames.Put(f) }

// Keep is a copy for a cache, a queue or a caller.
func (f *Frame) Keep() *Frame {
	return &Frame{Width: f.Width, Height: f.Height, Pix: bytes.Clone(f.Pix)}
}

func copyRows(dst []byte, dstStride int, src []byte, srcStride, rowBytes, rows int) {
	for y := range rows {
		copy(dst[y*dstStride:][:rowBytes], src[y*srcStride:][:rowBytes])
	}
}

// --- verify-video-seeking ---

// Packet is one coded picture. Times are in ticks of the stream's time base.
type Packet struct {
	PTS int64
	Key bool
}

// seekPlan takes packets in decode order. show is the packet on screen at target, start the
// keyframe to decode from: decode start..show and drop every picture with a smaller PTS.
func seekPlan(packets []Packet, target int64) (start, show int, err error) {
	start, show = -1, -1
	for i, p := range packets {
		if p.PTS <= target && (show < 0 || p.PTS > packets[show].PTS) {
			show = i
		}
	}
	if show < 0 {
		return 0, 0, fmt.Errorf("no picture is on screen at %d", target)
	}
	for i, p := range packets[:show+1] {
		if p.Key && p.PTS <= packets[show].PTS {
			start = i
		}
	}
	if start < 0 {
		return 0, 0, fmt.Errorf("no keyframe before the picture at %d", target)
	}
	return start, show, nil
}

// frameTicks is the PTS of frame n at num/den frames per second in a time base of 1/timescale.
func frameTicks(n, num, den, timescale int64) int64 {
	ticks := new(big.Int).Mul(big.NewInt(n*den), big.NewInt(timescale))
	ticks.Add(ticks.Lsh(ticks, 1), big.NewInt(num)) // to the nearest tick
	return ticks.Div(ticks, big.NewInt(2*num)).Int64()
}

// --- port-parallel-exports ---

func exportAll[T any](ctx context.Context, limit int, jobs []string, run func(context.Context, string) (T, error)) ([]T, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results, errs := make([]T, len(jobs)), make([]error, len(jobs))
	places := make(chan struct{}, max(limit, 1))
	var wg sync.WaitGroup
	for i, job := range jobs {
		places <- struct{}{} // wait for a place before the goroutine exists
		if err := ctx.Err(); err != nil {
			errs[i] = err
			break
		}
		wg.Add(1)
		go func() {
			defer func() { <-places; wg.Done() }()
			if results[i], errs[i] = run(ctx, job); errs[i] != nil {
				cancel()
			}
		}()
	}
	wg.Wait()
	var stopped error
	for i, err := range errs {
		if err != nil && !errors.Is(err, context.Canceled) {
			return nil, fmt.Errorf("%s: %w", jobs[i], err)
		}
		stopped = cmp.Or(stopped, err)
	}
	if stopped != nil {
		return nil, stopped
	}
	return results, nil
}

func writeExport(target string, produce func(io.Writer) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(target), ".export-*")
	if err != nil {
		return err
	}
	err = errors.Join(produce(tmp), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), target)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// --- verify-thumbnail-cache ---

type ThumbSpec struct {
	Width, Height int
	Fit, Format   string
	Quality       int
	Renderer      int // raise it when the same input gives other pixels
}

func thumbKey(source []byte, spec ThumbSpec) (string, error) {
	parts, err := json.Marshal(struct {
		Source [sha256.Size]byte
		Spec   ThumbSpec
	}{sha256.Sum256(source), spec})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(parts)
	return hex.EncodeToString(sum[:]), nil
}

type ThumbCache struct {
	mu      sync.Mutex
	entries map[string][]byte
}

// Load reads the source once: the key and the picture come from the same bytes.
func (c *ThumbCache) Load(read func() ([]byte, error), spec ThumbSpec, render func([]byte, ThumbSpec) ([]byte, error)) ([]byte, error) {
	source, err := read()
	if err != nil {
		return nil, err
	}
	key, err := thumbKey(source, spec)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if thumb, ok := c.entries[key]; ok {
		return thumb, nil
	}
	thumb, err := render(source, spec)
	if err != nil {
		return nil, err // a failure is not stored
	}
	if c.entries == nil {
		c.entries = map[string][]byte{}
	}
	c.entries[key] = thumb
	return thumb, nil
}

// --- port-track-selection ---

type MediaTrack struct {
	Stream              int // index in the file, over all kinds of stream
	Language            string
	Default, Commentary bool
}

// languageBase reduces a tag to one code: "ger", "deu" and "de-AT" all give "de".
func languageBase(tag string) string {
	base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(tag, "_", "-")), "-")
	codes := map[string]string{ // extend with the original's table
		"ger": "de", "deu": "de", "fre": "fr", "fra": "fr", "eng": "en", "tur": "tr",
		"spa": "es", "por": "pt", "jpn": "ja", "chi": "zh", "zho": "zh", "und": "",
	}
	if short, ok := codes[base]; ok {
		return short
	}
	return base
}

// pickTrack follows the wanted languages in order, then the default flag, then the file's order.
// Commentary is taken only when there is nothing else.
func pickTrack(tracks []MediaTrack, wanted []string) (MediaTrack, bool) {
	score := func(t MediaTrack) int {
		s := 0
		for i, tag := range wanted {
			if base := languageBase(tag); base != "" && languageBase(t.Language) == base {
				s = 10 * (len(wanted) - i)
				if strings.EqualFold(t.Language, tag) {
					s += 4 // "pt-BR" before "pt" when "pt-BR" was asked for
				}
				break
			}
		}
		if t.Default {
			s += 2
		}
		if t.Commentary {
			s -= 1000
		}
		return s
	}
	best := -1
	for i, t := range tracks {
		if best < 0 || score(t) > score(tracks[best]) {
			best = i
		}
	}
	if best < 0 {
		return MediaTrack{}, false
	}
	return tracks[best], true
}

// --- verify-cache-locale ---

func etagMatches(ifNoneMatch, etag string) bool {
	if strings.TrimSpace(ifNoneMatch) == "*" {
		return true
	}
	want := strings.TrimPrefix(etag, "W/")
	for rest := ifNoneMatch; ; {
		_, tag, ok := strings.Cut(rest, `"`)
		if !ok {
			return false
		}
		if tag, rest, ok = strings.Cut(tag, `"`); ok && `"`+tag+`"` == want {
			return true
		}
	}
}

func variantKey(url, vary string, request http.Header) (key string, store bool) {
	names := strings.Split(strings.ToLower(vary), ",")
	for i := range names {
		names[i] = strings.TrimSpace(names[i])
	}
	sort.Strings(names)
	key = strconv.Quote(url)
	for _, name := range names {
		if name == "*" {
			return "", false
		}
		if name != "" {
			key += " " + name + "=" + strconv.Quote(strings.Join(request.Values(name), ","))
		}
	}
	return key, true
}

func upperFor(language, s string) string {
	switch base, _, _ := strings.Cut(strings.ToLower(language), "-"); base {
	case "tr", "az":
		return strings.ToUpperSpecial(unicode.TurkishCase, s)
	}
	return strings.ReplaceAll(strings.ToUpper(s), "ß", "SS") // as JavaScript and Python do
}
