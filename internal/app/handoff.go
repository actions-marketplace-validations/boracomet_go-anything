package app

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/effects"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// `app handoff` (rust-anything's `app/handoff.rs`): every case of `app replay` starts from the
// same files, so no case reads what another build wrote. Here each recorded case that writes runs
// in the original and in the build, and the recorded cases then read what is left with the other
// program: the build reads the original's files (a rollout one command at a time), and the
// original reads the build's (a rollback).

// What one hand-over may cost: the writes tried, the reads made to find the pairs, the pairs
// compared, and the bytes of the written folders kept at once (two of the original's and one of
// the build's for each write).
const (
	maxHandoffWriters    = 100
	maxHandoffLooks      = 3000
	maxHandoffPairs      = 500
	maxHandoffStateBytes = int64(1) << 30
)

// passGap is between two runs of the original that are compared, so a clock that counts seconds
// differs between them and becomes a wildcard.
const passGap = 1100 * time.Millisecond

// HandoffOptions are the parameters of `app handoff`.
type HandoffOptions struct {
	Repo string
	// Build is the command line of the build to check; the original when "".
	Build       string
	TimeoutSecs *uint64
}

// HandoffDifference is a pair whose reader answers another way.
type HandoffDifference struct {
	Writer   string    `json:"writer"`
	Reader   string    `json:"reader"`
	Problems []Problem `json:"problems"`
}

// HandoffOutcome is what `app handoff` found.
type HandoffOutcome struct {
	Build []string `json:"build"`
	// States is how many different sets of files the writes left.
	States int `json:"states"`
	// WritersLeftOut were over the limit of writes.
	WritersLeftOut []string `json:"writers_left_out,omitempty"`
	// WritersFailed are the writes the original itself fails on.
	WritersFailed []string `json:"writers_failed,omitempty"`
	// BuildFailedToWrite are the writes on which the build did not exit as the original did.
	BuildFailedToWrite []string `json:"build_failed_to_write,omitempty"`
	// NotReadBack are the writes no tried case's answer shows: nothing was checked for them.
	NotReadBack []string `json:"not_read_back,omitempty"`
	Readers     int      `json:"readers"`
	PairsFound  int      `json:"pairs_found"`
	// Pairs were compared in at least one direction, BuildPairs in the first and RollbackPairs in
	// the second.
	Pairs         int `json:"pairs"`
	BuildPairs    int `json:"build_pairs"`
	ReadsTried    int `json:"reads_tried"`
	ReadsPossible int `json:"reads_possible"`
	// Unstable pairs are left out: the answers changed from one run to the next.
	Unstable           int                 `json:"unstable"`
	RollbackPairs      int                 `json:"rollback_pairs"`
	BuildReadsOriginal []HandoffDifference `json:"build_reads_original"`
	OriginalReadsBuild []HandoffDifference `json:"original_reads_build"`

	rollbackNotWritten int // pairs without a rollback, since the build failed to write
}

// Passed is whether both versions read each other's files as the original reads its own.
func (o *HandoffOutcome) Passed() bool {
	return len(o.BuildReadsOriginal) == 0 && len(o.OriginalReadsBuild) == 0 && len(o.BuildFailedToWrite) == 0
}

// Lines is the outcome as text.
func (o *HandoffOutcome) Lines() []string {
	tried := ""
	if o.Pairs+o.Unstable < o.PairsFound {
		tried = fmt.Sprintf(" (%d of %d tried)", o.Pairs+o.Unstable, o.PairsFound)
	}
	out := []string{fmt.Sprintf("%s of written files, read back by %s: %s where the original's answer shows the write%s.",
		countOf(o.States, "different set"), countOf(o.Readers, "recorded case"), countOf(o.Pairs, "pair"), tried)}
	for _, d := range []struct {
		what  string
		diffs []HandoffDifference
		pairs int
	}{
		{"The build reads what the original wrote", o.BuildReadsOriginal, o.BuildPairs},
		{"The original reads what the build wrote (a rollback)", o.OriginalReadsBuild, o.RollbackPairs},
	} {
		out = append(out, fmt.Sprintf("%s: %d of %d answers the same", d.what, d.pairs-len(d.diffs), d.pairs))
		for i, diff := range d.diffs {
			if i == 10 {
				out = append(out, fmt.Sprintf("- ... and %d more", len(d.diffs)-i))
				break
			}
			first := diff.Problems[0]
			how := first.Field + " differs"
			if first.Field == "status" {
				how, _, _ = strings.Cut(first.Detail, "\n")
			}
			out = append(out, fmt.Sprintf("- %s writes, %s reads: %s", diff.Writer, diff.Reader, how))
		}
	}
	notChecked := "Not checked, no recorded case's answer shows the write (record one that reads it back with `app record --inputs`)"
	if o.ReadsTried < o.ReadsPossible {
		notChecked = "Not checked, none of the cases tried shows the write in its answer"
	}
	for _, l := range []struct {
		names []string
		what  string
	}{
		{o.BuildFailedToWrite, "The build did not exit as the original did on these writes, so nothing read them back (run `app replay` first)"},
		{o.WritersFailed, "Not tried, the original itself fails there"},
		{o.WritersLeftOut, "Not tried, over the limit of writes"},
		{o.NotReadBack, notChecked},
	} {
		if len(l.names) == 0 {
			continue
		}
		shown, more := l.names, ""
		if len(shown) > 10 {
			shown, more = shown[:10], fmt.Sprintf(" and %d more", len(shown)-10)
		}
		out = append(out, l.what+": "+strings.Join(shown, ", ")+more)
	}
	if o.ReadsTried < o.ReadsPossible {
		out = append(out, fmt.Sprintf("Over the limit: %d of %d reads were tried", o.ReadsTried, o.ReadsPossible))
	}
	if o.Unstable > 0 {
		out = append(out, "Left out, the answers changed from one run to the next: "+countOf(o.Unstable, "pair"))
	}
	if left := o.Pairs - o.BuildPairs; left > 0 {
		out = append(out, "Left out, the build's answer changed from one run to the next: "+countOf(left, "pair"))
	}
	if left := o.Pairs - o.RollbackPairs - o.rollbackNotWritten; left > 0 {
		out = append(out, "Left out, the rollback changed from one run to the next: "+countOf(left, "pair"))
	}
	return append(out, "This is a test, not a proof: only what the recorded cases write was tried, each read once after one write.")
}

// handedPair is one write with one read of it, compared in both directions.
type handedPair struct {
	writer, reader string
	// stable is whether the original answered the same way twice.
	stable bool
	// buildWrote is false when the build failed to write, so there is no rollback to compare.
	buildWrote bool
	// buildReads and originalReads are how each direction differs.
	buildReads, originalReads []Problem
	// buildAgain and originalAgain are whether it differed again after a write of its own.
	buildAgain, originalAgain bool
}

// add counts a pair. A difference counts only when it came back in the second run; one that did
// not is neither a match nor a difference.
func (o *HandoffOutcome) add(p handedPair) {
	buildSettled := p.stable && (len(p.buildReads) == 0 || p.buildAgain)
	rollbackSettled := p.stable && p.buildWrote && (len(p.originalReads) == 0 || p.originalAgain)
	if !buildSettled && !rollbackSettled {
		o.Unstable++
		return
	}
	o.Pairs++
	if !p.buildWrote {
		o.rollbackNotWritten++
	}
	if buildSettled {
		o.BuildPairs++
		if len(p.buildReads) > 0 {
			o.BuildReadsOriginal = append(o.BuildReadsOriginal, HandoffDifference{p.writer, p.reader, p.buildReads})
		}
	}
	if rollbackSettled {
		o.RollbackPairs++
		if len(p.originalReads) > 0 {
			o.OriginalReadsBuild = append(o.OriginalReadsBuild, HandoffDifference{p.writer, p.reader, p.originalReads})
		}
	}
}

// handedState is what one write left: the folder of each of the original's two runs, and the
// build's, "" when it did not exit as the original did.
type handedState struct {
	writer   *spec
	original [2]string
	build    string
}

// handoffRun is the two programs and what their runs share.
type handoffRun struct {
	repo            string
	original, build []string
	timeout         time.Duration
	fx              *effects.Config
	fresh           string
	norm            *Normalizers
	folder          string // holds the folder of every run
	seq             atomic.Int64
}

// run runs a case on a copy of base and returns the folder it left; the caller removes it.
func (h *handoffRun) run(command []string, sp *spec, base string) (string, *runResult, error) {
	kept := filepath.Join(h.folder, strconv.FormatInt(h.seq.Add(1), 10))
	res, err := runCaseIn(kept, command, h.repo, sp.c, h.timeout, base, h.fx, false, false)
	if err != nil {
		os.RemoveAll(kept)
		return "", nil, err
	}
	return kept, res, nil
}

// read runs a reader on a copy of what base holds, and keeps only its answer.
func (h *handoffRun) read(command []string, reader *spec, base string) (*runResult, error) {
	kept, res, err := h.run(command, reader, base)
	if err != nil {
		return nil, err
	}
	return res, os.RemoveAll(kept)
}

// write runs every writer in the original, in the build and, more than a second later, in the
// original again. Writes one of the programs fails on are added to the two lists.
func (h *handoffRun) write(writers []*spec, originalFailed, buildFailed *[]string) ([]handedState, error) {
	type written struct {
		folder string
		status runStatus
		err    error
	}
	pass := func(command []string) []written {
		return parMap(writers, func(sp *spec) written {
			kept, res, err := h.run(command, sp, h.fresh)
			if err != nil {
				return written{err: err}
			}
			return written{kept, res.status, nil}
		})
	}
	first := pass(h.original)
	build := pass(h.build)
	time.Sleep(passGap)
	second := pass(h.original)
	var states []handedState
	for i, sp := range writers {
		one, port, two := first[i], build[i], second[i]
		if err := cmp.Or(one.err, port.err, two.err); err != nil {
			return nil, err
		}
		if fine := (runStatus{}); one.status != fine || two.status != fine {
			*originalFailed = append(*originalFailed, sp.name)
			continue
		}
		s := handedState{writer: sp, original: [2]string{one.folder, two.folder}}
		if port.status == one.status {
			s.build = port.folder
		} else if !slices.Contains(*buildFailed, sp.name) {
			*buildFailed = append(*buildFailed, sp.name)
		}
		states = append(states, s)
	}
	return states, nil
}

// distinct keeps one of the writes that left the same files, and removes the folders of the rest.
func distinct(states []handedState) []handedState {
	digest := func(folder string) [sha256.Size]byte {
		sum := sha256.New()
		if folder != "" {
			work := filepath.Join(folder, workDir)
			for _, path := range walkFiles(work) {
				data, _ := os.ReadFile(path)
				fmt.Fprintf(sum, "%q %d\n", relSlash(work, path), len(data))
				sum.Write(data)
			}
		}
		return [sha256.Size]byte(sum.Sum(nil))
	}
	seen := map[[3][sha256.Size]byte]bool{}
	var out []handedState
	for _, s := range states {
		key := [3][sha256.Size]byte{digest(s.original[0]), digest(s.original[1]), digest(s.build)}
		if !seen[key] {
			seen[key] = true
			out = append(out, s)
			continue
		}
		for _, folder := range []string{s.original[0], s.original[1], s.build} {
			if folder != "" {
				os.RemoveAll(folder)
			}
		}
	}
	return out
}

// handedAnswer is how the original answers a reader, settled from two runs.
type handedAnswer struct {
	one     *runResult
	settled *recorded
	stable  bool
}

func newHandedAnswer(n *Normalizers, reader *spec, one, two *runResult) handedAnswer {
	a := handedAnswer{one: one, settled: settle(n, reader.c, one, two)}
	a.stable = one.status == two.status && one.status.kind != timedOut
	for _, nz := range a.settled.noise {
		// Whole lines that come and go, or bytes that change, leave nothing to compare with.
		if slices.Contains(textFields, nz.field) && (a.settled.binary || nz.kind == NoiseLines) {
			a.stable = false
		}
	}
	return a
}

// problems is how another run's answer differs: its exit code, what it printed, and what reached
// the sinks. The files it leaves are not compared: `app replay` does that.
func (a handedAnswer) problems(n *Normalizers, run *runResult) []Problem {
	var out []Problem
	same := run.status == a.one.status
	if !same {
		out = append(out, problem("status", fmt.Sprintf("expected %s, got %s\n", a.one.status, run.status), mismatch.At{Kind: "value"}))
	}
	for _, f := range []struct {
		field            string
		expected, actual []byte
	}{
		{"stdout", a.settled.stdout, run.stdout},
		{"stderr", a.settled.stderr, run.stderr},
		{EffectsExt, a.settled.effects, run.effects},
	} {
		if f.field == "stderr" && n.stderrStatusOnly && same && a.one.status != (runStatus{}) && (len(f.expected) == 0) == (len(f.actual) == 0) {
			continue
		}
		var kind NoiseKind
		for _, nz := range a.settled.noise {
			if nz.field == f.field {
				kind = nz.kind
			}
		}
		unordered, wild := kind == NoiseOrder, kind == NoiseValues || kind == NoiseLines
		if detail := compareWith(n, f.expected, f.actual, a.settled.binary, unordered, wild); detail != "" {
			out = append(out, problem(f.field, detail, locateWith(n, f.expected, f.actual, a.settled.binary, unordered, wild)))
		}
	}
	return out
}

// answered is one run of a reader, or why it could not run.
type answered struct {
	res *runResult
	err error
}

// answers asks for each read twice, more than a second apart, and settles the two.
func answers[T any](h *handoffRun, reads []T, reader func(T) *spec, ask func(read T, which int) (*runResult, error)) ([]handedAnswer, error) {
	pass := func(which int) []answered {
		return parMap(reads, func(read T) answered {
			res, err := ask(read, which)
			return answered{res, err}
		})
	}
	first := pass(0)
	time.Sleep(passGap)
	second := pass(1)
	out := make([]handedAnswer, len(reads))
	for i, read := range reads {
		if err := cmp.Or(first[i].err, second[i].err); err != nil {
			return nil, err
		}
		out[i] = newHandedAnswer(h.norm, reader(read), first[i].res, second[i].res)
	}
	return out, nil
}

// readOf is one reader on one state.
type readOf struct {
	state  *handedState
	reader *spec
}

// compare asks the original about its own files twice, then the build about the original's and
// the original about the build's.
func (h *handoffRun) compare(pairs []readOf) ([]handedPair, error) {
	settled, err := answers(h, pairs, func(p readOf) *spec { return p.reader }, func(p readOf, which int) (*runResult, error) {
		return h.read(h.original, p.reader, filepath.Join(p.state.original[which], workDir))
	})
	if err != nil {
		return nil, err
	}
	type numbered struct {
		readOf
		answer handedAnswer
	}
	asked := make([]numbered, len(pairs))
	for i, p := range pairs {
		asked[i] = numbered{p, settled[i]}
	}
	type compared struct {
		pair handedPair
		err  error
	}
	results := parMap(asked, func(q numbered) compared {
		pair := handedPair{writer: q.state.writer.name, reader: q.reader.name, stable: q.answer.stable, buildWrote: q.state.build != ""}
		if !pair.stable {
			return compared{pair: pair}
		}
		run, err := h.read(h.build, q.reader, filepath.Join(q.state.original[0], workDir))
		if err != nil {
			return compared{err: err}
		}
		pair.buildReads = q.answer.problems(h.norm, run)
		if pair.buildWrote {
			if run, err = h.read(h.original, q.reader, filepath.Join(q.state.build, workDir)); err != nil {
				return compared{err: err}
			}
			pair.originalReads = q.answer.problems(h.norm, run)
		}
		return compared{pair: pair}
	})
	out := make([]handedPair, len(results))
	for i, r := range results {
		if r.err != nil {
			return nil, r.err
		}
		out[i] = r.pair
	}
	return out, nil
}

// confirm writes and reads the pairs that differ once more, from the start, and notes on each in
// which direction the difference came back.
func (h *handoffRun) confirm(pairs []readOf, compared []handedPair, buildFailed *[]string) error {
	var suspects []int
	var writers []*spec
	for i, c := range compared {
		if len(c.buildReads) == 0 && len(c.originalReads) == 0 {
			continue
		}
		suspects = append(suspects, i)
		if w := pairs[i].state.writer; !slices.Contains(writers, w) {
			writers = append(writers, w)
		}
	}
	if len(suspects) == 0 {
		return nil
	}
	var originalFailed []string
	states, err := h.write(writers, &originalFailed, buildFailed)
	if err != nil {
		return err
	}
	var again []readOf
	var place []int
	for _, i := range suspects {
		for s := range states {
			if states[s].writer == pairs[i].state.writer {
				again = append(again, readOf{&states[s], pairs[i].reader})
				place = append(place, i)
			}
		}
	}
	second, err := h.compare(again)
	if err != nil {
		return err
	}
	for k, c := range second {
		compared[place[k]].buildAgain = len(c.buildReads) > 0
		compared[place[k]].originalAgain = len(c.originalReads) > 0
	}
	return nil
}

// spreadPairs picks up to limit reads so that every state is read before one is read twice, and
// not by the same reader each time.
func spreadPairs[T any](byState [][]T, limit int) (states []int, readers []T) {
	longest := 0
	for _, r := range byState {
		longest = max(longest, len(r))
	}
	for round := range longest {
		for i, r := range byState {
			if round >= len(r) {
				continue
			}
			if len(states) == limit {
				return states, readers
			}
			states, readers = append(states, i), append(readers, r[(round+i)%len(r)])
		}
	}
	return states, readers
}

// Handoff checks that the build reads the files the original wrote, and the original those the
// build wrote, over the recorded cases of a CLI.
func Handoff(opts HandoffOptions) (*HandoffOutcome, error) {
	if err := checkTimeout(opts.TimeoutSecs); err != nil {
		return nil, err
	}
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return nil, err
	}
	dir := Dir(repo)
	config, err := LoadConfig(repo)
	if err != nil {
		return nil, err
	}
	switch {
	case config == nil:
		return nil, fmt.Errorf("no recording in %s: run `%s app record %s -- <command>` first", dir, core.Name, opts.Repo)
	case config.IsServer():
		return nil, fmt.Errorf("`app handoff` is for a CLI, and the recording in %s is a server's. Try both directions by hand: stop one version, start the other on the same files", dir)
	case len(config.Run) == 0:
		return nil, fmt.Errorf("the recording in %s does not say how to run the original: record again", dir)
	case config.Effects != nil && config.Effects.DBReset != nil:
		return nil, errors.New("this recording resets its data with --db-reset, so one case cannot read what another wrote. `app handoff` needs the data in files given with --fresh")
	}
	build := config.Run
	if opts.Build != "" {
		if build, err = ShellSplit(opts.Build); err != nil {
			return nil, err
		}
		if len(build) == 0 {
			return nil, errors.New("the build command is empty")
		}
	}
	secs := max(config.TimeoutSecs, 1)
	if opts.TimeoutSecs != nil {
		secs = *opts.TimeoutSecs
	}
	specs, err := loadSpecs(dir)
	if err != nil {
		return nil, err
	}
	h := &handoffRun{repo: repo, original: config.Run, build: build, timeout: time.Duration(secs) * time.Second}
	if h.norm, err = NewNormalizers(config); err != nil {
		return nil, err
	}
	if len(config.Fresh) > 0 {
		h.fresh = filepath.Join(dir, FreshDir)
		if !isDir(h.fresh) {
			return nil, fmt.Errorf("no %s: record again to snapshot the fresh files", h.fresh)
		}
	}
	if config.Effects != nil {
		// What the reader answers tells what it read; a dump would show the write itself, which a
		// reader never touched.
		fx := *config.Effects
		fx.DBDump, fx.Dumped = nil, nil
		if !fx.IsEmpty() {
			h.fx = &fx
		}
	}

	place := map[string]int{}
	for i, name := range config.Recorded {
		place[name] = i
	}
	placeOf := func(sp *spec) int {
		if i, ok := place[sp.name]; ok {
			return i
		}
		return len(place)
	}
	var cases, writers []*spec
	for _, sp := range specs {
		if sp.status.kind != expectSkip && sp.status.kind != expectKilled {
			cases = append(cases, sp)
		}
	}
	slices.SortStableFunc(cases, func(a, b *spec) int {
		return cmp.Or(cmp.Compare(placeOf(a), placeOf(b)), strings.Compare(a.name, b.name))
	})
	for _, sp := range cases {
		if sp.outDir != "" || sp.hasRem {
			writers = append(writers, sp)
		}
	}
	if len(writers) == 0 {
		return nil, errors.New("no recorded case writes or removes a file, so there is nothing one version could leave for the other. Record a command that writes with --inputs, and give the files it uses with --fresh")
	}
	out := &HandoffOutcome{Build: build, BuildReadsOriginal: []HandoffDifference{}, OriginalReadsBuild: []HandoffDifference{}}
	room := int(min(max(maxHandoffStateBytes/max(3*sizeOf(h.fresh), 1), 1), maxHandoffWriters))
	if len(writers) > room {
		for _, sp := range writers[room:] {
			out.WritersLeftOut = append(out.WritersLeftOut, sp.name)
		}
		writers = writers[:room]
	}

	SweepTempDirs("handoff")
	if h.folder, err = tempDir("handoff"); err != nil {
		return nil, err
	}
	defer os.RemoveAll(h.folder)
	states, err := h.write(writers, &out.WritersFailed, &out.BuildFailedToWrite)
	if err != nil {
		return nil, err
	}
	states = distinct(states)
	out.States = len(states)
	out.ReadsPossible = len(cases) * len(states)

	// A case that answers the same on the starting files and after the write does not show the
	// write, so an equal answer would prove nothing.
	byState, err := h.whoShows(states, cases, &out.ReadsTried)
	if err != nil {
		return nil, err
	}
	readers := map[string]bool{}
	for i, found := range byState {
		out.PairsFound += len(found)
		if len(found) == 0 {
			out.NotReadBack = append(out.NotReadBack, states[i].writer.name)
		}
		for _, r := range found {
			readers[r.name] = true
		}
	}
	out.Readers = len(readers)
	if out.PairsFound == 0 {
		if out.ReadsTried < out.ReadsPossible {
			return nil, fmt.Errorf("none of the %d of %d reads tried shows what another case wrote, and the rest were not tried (the limit), so nothing was handed over. Record fewer cases that write, or put the cases that read first", out.ReadsTried, out.ReadsPossible)
		}
		more := ""
		if n := len(out.WritersFailed); n > 0 {
			more = "; " + countOf(n, "other write") + " failed in the original itself"
		}
		return nil, fmt.Errorf("no recorded case's answer depends on what another case wrote, so nothing was handed over (%s). Record a command that reads the written files back with --inputs%s", countOf(len(states), "write"), more)
	}

	which, chosen := spreadPairs(byState, maxHandoffPairs)
	pairs := make([]readOf, len(which))
	for i, s := range which {
		pairs[i] = readOf{&states[s], chosen[i]}
	}
	compared, err := h.compare(pairs)
	if err != nil {
		return nil, err
	}
	if err := h.confirm(pairs, compared, &out.BuildFailedToWrite); err != nil {
		return nil, err
	}
	for _, c := range compared {
		out.add(c)
	}
	if out.Pairs == 0 {
		return nil, fmt.Errorf("the original's answers changed from one run to the next in all %s, so nothing was compared: record with --normalize for the part that changes", countOf(out.Unstable, "pair"))
	}
	return out, nil
}

// whoShows finds, for each state, the cases whose answer shows the write: the original answers
// them another way than on the starting files. tried is set to the reads made.
func (h *handoffRun) whoShows(states []handedState, cases []*spec, tried *int) ([][]*spec, error) {
	type look struct {
		place  int
		reader *spec
	}
	var looks []look
	var used []*spec
	for _, reader := range cases {
		for s := range states {
			if len(looks) == maxHandoffLooks {
				break
			}
			if s == 0 {
				used = append(used, reader)
			}
			looks = append(looks, look{s, reader})
		}
	}
	*tried = len(looks)
	before, err := answers(h, used, func(sp *spec) *spec { return sp }, func(sp *spec, _ int) (*runResult, error) {
		return h.read(h.original, sp, h.fresh)
	})
	if err != nil {
		return nil, err
	}
	byName := map[string]*handedAnswer{}
	for i, sp := range used {
		byName[sp.name] = &before[i]
	}
	runs := parMap(looks, func(l look) answered {
		res, err := h.read(h.original, l.reader, filepath.Join(states[l.place].original[0], workDir))
		return answered{res, err}
	})
	byState := make([][]*spec, len(states))
	for i, l := range looks {
		if runs[i].err != nil {
			return nil, runs[i].err
		}
		if len(byName[l.reader.name].problems(h.norm, runs[i].res)) > 0 {
			byState[l.place] = append(byState[l.place], l.reader)
		}
	}
	return byState, nil
}

// sizeOf is the bytes of a folder's files; 0 for "".
func sizeOf(dir string) int64 {
	var total int64
	if dir != "" {
		for _, path := range walkFiles(dir) {
			if st, err := os.Stat(path); err == nil {
				total += st.Size()
			}
		}
	}
	return total
}
