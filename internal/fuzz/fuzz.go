// Package fuzz is live differential testing: fresh inputs from a new seed, run through the
// original and the Go port, mismatches reported and optionally kept in the recording. It is
// rust-anything's `fuzz.rs` (the `fuzz` half; `gate` draws its own held-out inputs).
//
// One difference from the reference, on purpose: the harness runs given inputs through both
// sides without touching `cases.jsonl` (`harness.ReplayRecorded`), so a round has nothing to put
// back, and a run that is killed leaves the recording exactly as it was. `--keep` writes the
// recording once, at the end, by replacing the file with the old lines followed by the kept ones.
package fuzz

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/personaldata"
	"github.com/boracomet/go-anything/internal/recording"
)

// Keep says which fresh cases `--keep` appends to the recording.
type Keep string

const (
	KeepNone       Keep = ""
	KeepMismatches Keep = "mismatches"
	KeepAll        Keep = "all"
)

// Shown is how many mismatches an outcome lists; Failed counts them all.
const Shown = 20

// Options are `fuzz`'s flags.
type Options struct {
	ModuleDir string
	// Cases is the fresh cases per function in each round.
	Cases int
	// Seed is the first round's seed; later rounds count up from it. Random when nil.
	Seed *uint64
	// Time keeps starting rounds until this much time has passed; one round when nil or zero.
	Time *time.Duration
	Keep Keep
	// Generator is a command that prints each round's inputs in the `record --inputs` format, in
	// place of the built-in generator. It runs with GO_ANYTHING_SEED (the round's seed) and
	// GO_ANYTHING_CASES set.
	Generator string
	// Environ is the environment the kept cases are checked for secrets against; os.Environ()
	// when nil.
	Environ []string
	// Explore bounds the exploration of each TS/JS and Python class every round makes again
	// with argument values drawn from the round's seed (`--explore-states`, `--explore-depth`);
	// nil explores with explore.DefaultBounds, States 0 explores nothing.
	Explore *explore.Bounds
	// NodeArgs are extra arguments for node (`--node-arg`), for a TS/JS original.
	NodeArgs []string
	// Journal is a shadow module's mismatch journal (`--journal`): its calls stand in for the
	// generated inputs. Not with Generator, Seed or Time.
	Journal string
}

// Outcome is what a run found.
type Outcome struct {
	// Seed replays this run with --seed.
	Seed   uint64 `json:"seed"`
	Rounds int    `json:"rounds"`
	// Cases are the fresh cases run on both sides (inputs the original timed out on are left out).
	Cases  int `json:"cases"`
	Passed int `json:"passed"`
	Failed int `json:"failed"`
	// Missing are the exports the port does not provide.
	Missing []string `json:"missing"`
	// Mismatches are the first ones: {fn, args, expected, actual, at}.
	Mismatches []jsonv.Value `json:"mismatches"`
	// Smaller is the first mismatch on a smaller input that shows the same difference, when one was
	// found.
	Smaller *Smaller `json:"smaller,omitempty"`
	// Kept counts the cases appended to cases.jsonl (--keep).
	Kept      int    `json:"kept"`
	Recording string `json:"recording"`
	// Dropped counts fresh inputs the original could not be recorded on: they were not compared.
	Dropped int `json:"dropped,omitempty"`
	// Explored counts the fresh cases that explore a class's states with values from the seed.
	Explored int `json:"explored,omitempty"`
	// Journal is set by `--journal`: what the journal held and how much of it was compared.
	Journal *Journal `json:"journal,omitempty"`
	// PersonalData are the journal's calls kept by --keep that look like personal data or a key;
	// nil when none do, which proves nothing.
	PersonalData *personaldata.Found `json:"personal_data,omitempty"`
}

// RandomSeed is a seed from the clock, below a billion, so it is short to read and to type.
func RandomSeed() uint64 {
	return recording.SplitMix(uint64(time.Now().UnixNano())^uint64(os.Getpid())) % 1_000_000_000
}

// Run fuzzes the built port module.
func Run(ctx context.Context, opts Options) (*Outcome, error) {
	if opts.Cases <= 0 {
		return nil, errors.New("`--cases` must be at least 1")
	}
	moduleDir, err := filepath.Abs(opts.ModuleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	// Two runs on one module do not overlap: `--keep` reads the recording and writes it back, so
	// a second run in between would lose the first one's cases.
	// The context carries the lock, so what the run calls (the harness) does not wait for it.
	ctx, unlock, err := recording.LockRecording(ctx, moduleDir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	bounds := explore.DefaultBounds()
	if opts.Explore != nil {
		bounds = *opts.Explore
	}
	seed := RandomSeed()
	if opts.Seed != nil {
		seed = *opts.Seed
	}
	recorded, err := readRecording(moduleDir)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, c := range recorded {
		seen[caseID(c)] = true
	}
	if opts.Journal != "" {
		return runJournal(ctx, opts, moduleDir, m, seen)
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	recording.MarkPositionalOnly(m, root)
	found := recording.FindBoundaries(m, root)
	out := &Outcome{Seed: seed, Missing: []string{}, Mismatches: []jsonv.Value{}, Recording: filepath.Join(moduleDir, core.CasesFile)}
	var keep strings.Builder
	var budget time.Duration
	if opts.Time != nil {
		budget = *opts.Time
	}
	more := func(since time.Time) bool { return time.Since(since) < budget }
	started := time.Now()
	emptyRounds, unrecorded := 0, 0
	var failing *core.Case // the first failing input, and what differs on it
	var differs core.Mismatch

	roundErr := func() error {
		for {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("fuzz was stopped: %w", err)
			}
			roundSeed := seed + uint64(out.Rounds)
			out.Rounds++
			var generated []core.Case
			if opts.Generator != "" {
				generated, err = fromGenerator(ctx, m, opts.Generator, roundSeed, opts.Cases)
				if err != nil {
					return err
				}
			} else {
				salt := recording.SplitMix(roundSeed) | 0x100
				for _, in := range recording.Fresh(m, opts.Cases, salt) {
					generated = append(generated, core.Case{Fn: in.Fn, Args: in.Args, Kwargs: in.Kwargs})
				}
				for _, in := range recording.FreshBoundaries(m, found, recorded, opts.Cases, salt) {
					generated = append(generated, core.Case{Fn: in.Fn, Args: in.Args, Kwargs: in.Kwargs})
				}
				generated = append(generated, variants(recorded, opts.Cases, salt)...)
			}
			var fresh []core.Case
			for _, c := range generated {
				if id := caseID(c); !seen[id] {
					seen[id] = true
					fresh = append(fresh, c)
				}
			}
			// Each class explored again with values drawn from this round's seed (rust-anything's
			// `add_explored`): a state only other values reach is checked too.
			explored, err := harness.ExploredInputs(ctx, moduleDir, recording.SplitMix(roundSeed)|0x100, bounds, opts.NodeArgs)
			if err != nil {
				return fmt.Errorf("round %d (seed %d): %w", out.Rounds, roundSeed, err)
			}
			exploredIDs := map[string]bool{}
			for _, c := range explored {
				if id := caseID(c); !seen[id] {
					seen[id] = true
					exploredIDs[id] = true
					fresh = append(fresh, c)
				}
			}
			if len(fresh) == 0 {
				// This round's seed made nothing new. With a time budget the next round has
				// another seed; a generator that stays exhausted is given up on.
				emptyRounds++
				if opts.Time != nil && more(started) && emptyRounds < 1000 {
					continue
				}
				return nil
			}
			rep, err := harness.ReplayRecorded(ctx, moduleDir, fresh, core.DiffOptions{NodeArgs: opts.NodeArgs})
			if err != nil {
				return fmt.Errorf("round %d (seed %d): %w", out.Rounds, roundSeed, err)
			}
			if len(rep.Recorded) == 0 {
				unrecorded += len(fresh)
			}
			out.Dropped += rep.Left
			for _, c := range rep.Recorded {
				if exploredIDs[caseID(c)] {
					out.Explored++
				}
			}
			out.Cases += rep.Total
			out.Passed += rep.Passed
			out.Failed += rep.Failed
			for _, name := range rep.Missing {
				if !contains(out.Missing, name) {
					out.Missing = append(out.Missing, name)
				}
			}
			fails := map[int]bool{}
			for _, mm := range rep.Mismatches {
				fails[mm.Index] = true
			}
			if failing == nil && len(rep.Mismatches) > 0 {
				differs = rep.Report().Mismatches[0]
				failing = &fresh[differs.Index]
			}
			for k, c := range rep.Recorded {
				if opts.Keep == KeepAll || (opts.Keep == KeepMismatches && fails[rep.Positions[k]]) {
					keep.Write(c.Line())
					keep.WriteByte('\n')
					out.Kept++
				}
			}
			for _, mm := range rep.Mismatches {
				if len(out.Mismatches) < Shown {
					out.Mismatches = append(out.Mismatches, mm.Value())
				}
			}
			if opts.Time == nil || !more(started) {
				return nil
			}
		}
	}()
	sort.Strings(out.Missing)
	if roundErr != nil {
		if out.Kept == 0 {
			return nil, roundErr
		}
		if err := appendKept(moduleDir, keep.String(), opts.Environ); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("round %d failed; the %s kept from the rounds before it appended to %s: %w",
			out.Rounds, countOf(out.Kept, "case"), core.CasesFile, roundErr)
	}
	// Inputs were generated but none could be recorded and compared: nothing was verified, and
	// that is a failure of the run, not "nothing new to try".
	if out.Cases == 0 && (out.Dropped > 0 || unrecorded > 0) {
		n := max(out.Dropped, unrecorded)
		return nil, fmt.Errorf("no fresh cases were compared: %s could not be recorded (the original timed out, its result could not be encoded, or it ended the run). Check the original on those inputs, raise GO_ANYTHING_CASE_TIMEOUT, or try another --seed",
			countOf(n, "generated input"))
	}
	if err := appendKept(moduleDir, keep.String(), opts.Environ); err != nil {
		return nil, err
	}
	if failing != nil {
		out.Smaller = smaller(ctx, moduleDir, m, root, *failing, differs, opts.NodeArgs)
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func countOf(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func readRecording(moduleDir string) ([]core.Case, error) {
	data, err := os.ReadFile(filepath.Join(moduleDir, core.CasesFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []core.Case
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		c, err := core.ParseCase([]byte(line))
		if err != nil {
			continue // `diff` and `gate` name a bad line; a fuzz round only needs the good ones
		}
		out = append(out, c)
	}
	return out, nil
}

// canon writes a value so that numbers are compared by value (`1` and `1.0` are one) and the
// keys of an object are sorted: the same value from two runtimes is one key.
func canon(v jsonv.Value, b *strings.Builder) {
	switch v.Kind() {
	case jsonv.Number:
		if f, ok := v.Float(); ok {
			fmt.Fprintf(b, "%v", f)
		} else {
			b.WriteString(v.Literal())
		}
	case jsonv.Array:
		b.WriteByte('[')
		for i, x := range v.Items() {
			if i > 0 {
				b.WriteByte(',')
			}
			canon(x, b)
		}
		b.WriteByte(']')
	case jsonv.Object:
		members := append([]jsonv.Member{}, v.Members()...)
		sort.SliceStable(members, func(i, j int) bool { return members[i].Key < members[j].Key })
		b.WriteByte('{')
		for i, m := range members {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(jsonv.StringValue(m.Key).String())
			b.WriteByte(':')
			canon(m.Value, b)
		}
		b.WriteByte('}')
	default:
		b.WriteString(v.String())
	}
}

// CaseID is the structural identity of a call: two lines with the same one call the same thing.
func CaseID(c core.Case) string { return caseID(c) }

// caseID is the structural identity of a call, to leave out what the recording (or an earlier
// round) holds. Positional arguments and keyword arguments stay apart, so calls with different
// argument styles are different calls; empty keyword arguments are none.
func caseID(c core.Case) string {
	if c.IsScenario() {
		return explore.ScenarioKey(c)
	}
	var b strings.Builder
	b.WriteString(jsonv.StringValue(c.Fn).String())
	b.WriteByte('|')
	canon(jsonv.ArrayValue(c.Args...), &b)
	if c.Kwargs != nil && len(c.Kwargs.Members()) > 0 {
		b.WriteByte('|')
		canon(*c.Kwargs, &b)
	}
	return b.String()
}
