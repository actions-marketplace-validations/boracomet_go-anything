package worthit

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/agentruns"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/portmap"
	"github.com/boracomet/go-anything/internal/profile"
	"github.com/boracomet/go-anything/internal/report"
)

// minRecorded is how many ported functions, or finished ports, a range has to rest on.
const minRecorded = 5

// notEnough is the status of a range that would rest on fewer.
const notEnough = "not-enough-evidence"

// Figure is a speed-up this project measured on a port of its own and wrote down. ports.json holds
// them all, with the file and the words each was taken from.
type Figure struct {
	Language core.Lang `json:"language"`
	What     string    `json:"what"`
	// Speedup is the original's time over the port's: below 1 the port is slower.
	Speedup profile.Float `json:"speedup"`
	// Counts: it is the figure of one function, so a range may rest on it. Why says why not.
	Counts bool   `json:"counts"`
	Why    string `json:"why,omitempty"`
	Source string `json:"source"`
	Quote  string `json:"quote"`
	// LoadedMachine: the source says that other work ran on the machine.
	LoadedMachine bool `json:"loaded_machine"`
}

//go:embed ports.json
var portsJSON []byte

func recorded(lang core.Lang) []Figure {
	var all []Figure
	if err := json.Unmarshal(portsJSON, &all); err != nil {
		panic("worthit/ports.json: " + err.Error()) // embedded: a test reads it
	}
	return slices.DeleteFunc(all, func(f Figure) bool { return f.Language != lang })
}

// Range is the 10th percentile, the median and the 90th of what is on record.
type Range struct {
	Low  profile.Float `json:"low"`
	Mid  profile.Float `json:"mid"`
	High profile.Float `json:"high"`
}

// rank is the nearest-rank percentile of sorted values.
func rank[T any](sorted []T, percent float64) T {
	at := int(math.Ceil(percent / 100 * float64(len(sorted))))
	return sorted[min(max(at, 1), len(sorted))-1]
}

// Realistic is what a port would do to the run if it went as the recorded ones did.
type Realistic struct {
	// Status is `range` or `not-enough-evidence`.
	Status string `json:"status"`
	Why    string `json:"why"`
	// Functions counts the recorded functions of this language; OwnFunctions are the ones of them
	// that `bench` timed in the OwnPorts modules of this repository.
	Functions    int `json:"functions"`
	OwnFunctions int `json:"own_functions"`
	OwnPorts     int `json:"own_ports"`
	// PerFunction is the speed-up of the recorded functions themselves. Best and OwnCode are the
	// whole run with the best single function ported, and with all of the project's own code.
	PerFunction *Range `json:"per_function"`
	Best        *Range `json:"best"`
	OwnCode     *Range `json:"own_code"`
	// Recorded are this project's figures for the language, the ones that do not count included.
	Recorded []Figure `json:"recorded"`
	// LeftOut are ports in this repository whose timings could not be used, with the reason.
	LeftOut []string `json:"left_out"`
}

// amdahl is the speed-up of a whole run when part p of it gets k times faster.
func amdahl(p, k float64) float64 { return 1 / ((1 - p) + p/k) }

// wholeRun is what the recorded speed-ups make of a run of which part p is ported.
func wholeRun(p float64, k Range) *Range {
	at := func(k profile.Float) profile.Float { return profile.Float(amdahl(p, float64(k))) }
	return &Range{Low: at(k.Low), Mid: at(k.Mid), High: at(k.High)}
}

// realistic collects the speed-ups on record for the language, this project's and the ones `bench`
// saved for the ports of the repository, and applies them to the run.
func realistic(root string, lang core.Lang, m measured, best *Candidate) *Realistic {
	r := &Realistic{Status: notEnough, Recorded: recorded(lang), LeftOut: []string{}}
	if r.Recorded == nil {
		r.Recorded = []Figure{}
	}
	var speedups []float64
	loaded := 0
	for _, f := range r.Recorded {
		if f.Counts {
			speedups = append(speedups, float64(f.Speedup))
			if f.LoadedMachine {
				loaded++
			}
		}
	}
	for _, dir := range portmap.Modules(filepath.Join(root, "go")) {
		manifest, err := core.ReadManifest(dir)
		if err != nil || manifest.Language != lang {
			continue
		}
		rows, note := report.ReadBench(dir)
		used := 0
		for _, row := range rows {
			if !row.Failing && row.Speedup > 0 {
				speedups = append(speedups, row.Speedup)
				used++
			}
		}
		switch {
		case used > 0:
			r.OwnPorts++
			r.OwnFunctions += used
		case note != "":
			r.LeftOut = append(r.LeftOut, manifest.ModuleName+": "+note)
		case len(rows) == 0:
			r.LeftOut = append(r.LeftOut, fmt.Sprintf("%s: not timed yet, run `%s bench`", manifest.ModuleName, core.Name))
		default:
			r.LeftOut = append(r.LeftOut, manifest.ModuleName+": its recorded cases do not all match")
		}
	}
	r.Functions = len(speedups)
	if r.Functions < minRecorded {
		r.Why = fmt.Sprintf("Functions ported from %s with a figure of their own on record: %d; a range takes at least %d. "+
			"`%s bench` on a finished port under go/ adds its functions.", lang.DisplayName(), r.Functions, minRecorded, core.Name)
		return r
	}
	if m.totalMs < profile.MinRunMs {
		r.Why = m.shortRun()
		return r
	}
	slices.Sort(speedups)
	k := Range{Low: profile.Float(rank(speedups, 10)), Mid: profile.Float(rank(speedups, 50)), High: profile.Float(rank(speedups, 90))}
	r.Status, r.PerFunction = "range", &k
	if best != nil {
		r.Best = wholeRun(best.p, k)
	}
	if m.ownPct > 0 {
		r.OwnCode = wholeRun(part(m.ownPct, nil), k)
	}
	r.Why = fmt.Sprintf("%s ported from %s, %.2fx to %.2fx each, %d of them in %s of this repository. It holds if a new port goes as those did.",
		counted(r.Functions, "recorded function"), lang.DisplayName(), float64(k.Low), float64(k.High), r.OwnFunctions, counted(r.OwnPorts, "port"))
	if loaded > 0 {
		r.Why += fmt.Sprintf(" %d of them were measured while other work ran on the machine.", loaded)
	}
	if r.OwnFunctions > 0 {
		r.Why += " `bench` does not note how busy the machine was."
	}
	return r
}

// Counts is Range for whole numbers.
type Counts struct {
	Low  int64 `json:"low"`
	Mid  int64 `json:"mid"`
	High int64 `json:"high"`
}

func countsOf(values []int64) *Counts {
	slices.Sort(values)
	return &Counts{Low: rank(values, 10), Mid: rank(values, 50), High: rank(values, 90)}
}

// Tokens is what one port took in tokens, from the `go --agent` runs of this repository.
type Tokens struct {
	// Status is `range` or `not-enough-evidence`.
	Status string `json:"status"`
	Why    string `json:"why"`
	// Ports are the finished ports whose tokens are all known; Unknown finished ones are left out.
	Ports   int `json:"ports"`
	Unknown int `json:"unknown"`
	// PerPort is input, output and cache writes; CacheReads, which cost less, are on their own.
	PerPort    *Counts `json:"per_port"`
	CacheReads *Counts `json:"cache_reads"`
	Rounds     *Counts `json:"rounds"`
}

func tokens(root string) *Tokens {
	t := &Tokens{Status: notEnough}
	ports, unknown, err := agentruns.Finished(root)
	if err != nil {
		t.Why = fmt.Sprintf("%s could not be read: %v", agentruns.File, err)
		return t
	}
	t.Ports, t.Unknown = len(ports), unknown
	left := ""
	if unknown > 0 {
		left = fmt.Sprintf(" Left out: %s whose agent did not report its usage.", counted(unknown, "finished port"))
	}
	if t.Ports < minRecorded {
		t.Why = fmt.Sprintf("Finished ports of this repository with their tokens on record: %d; a range takes at least %d. `%s go --agent claude` or `--agent codex` records them in %s.%s",
			t.Ports, minRecorded, core.Name, agentruns.File, left)
		return t
	}
	var used, cached, rounds []int64
	for _, p := range ports {
		used = append(used, p.Tokens.Input+p.Tokens.Output+p.Tokens.CacheWrite)
		cached = append(cached, p.Tokens.CacheRead)
		rounds = append(rounds, int64(p.Rounds))
	}
	t.Status, t.PerPort, t.CacheReads, t.Rounds = "range", countsOf(used), countsOf(cached), countsOf(rounds)
	t.Why = fmt.Sprintf("%s of this repository, from %s.%s", counted(t.Ports, "finished port"), agentruns.File, left)
	return t
}

func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// short is a number of tokens as a person reads it: 950, 12k, 1.3M.
func short(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 999_500:
		return fmt.Sprintf("%.0fk", float64(n)/1e3)
	}
	return fmt.Sprintf("%.1fM", float64(n)/1e6)
}

// evidence is the part of the page about what ports on record say.
func (r *Report) evidence(b *strings.Builder) {
	b.WriteString("\n## What ports on record say\n\n")
	e := r.Realistic
	if e.Status != "range" {
		fmt.Fprintf(b, "- Realistic speed-up: not enough evidence. %s\n", e.Why)
	} else {
		line := func(what string, g *Range) {
			if g == nil {
				return
			}
			fmt.Fprintf(b, "- Realistic speed-up of the whole run with %s ported: %.2fx to %.2fx, median %.2fx", what, float64(g.Low), float64(g.High), float64(g.Mid))
			if g.High < r.Target {
				fmt.Fprintf(b, ", below the %.2fx target", float64(r.Target))
			}
			b.WriteString("\n")
		}
		if r.Best != nil {
			line(r.Best.Name, e.Best)
		}
		line("all of the project's own code", e.OwnCode)
		fmt.Fprintf(b, "- It rests on %s\n", e.Why)
	}
	figures := slices.Clone(e.Recorded)
	slices.SortStableFunc(figures, func(a, b Figure) int { return cmp.Compare(a.Speedup, b.Speedup) })
	for _, f := range figures {
		if f.Counts {
			continue
		}
		loaded := ""
		if f.LoadedMachine {
			loaded = ", on a loaded machine"
		}
		fmt.Fprintf(b, "- On record but not counted (%s): %s, %.2fx%s (%s)\n", f.Why, f.What, float64(f.Speedup), loaded, f.Source)
	}
	for _, l := range e.LeftOut {
		fmt.Fprintf(b, "- Not used: %s\n", l)
	}
	t := r.Tokens
	if t.Status != "range" {
		fmt.Fprintf(b, "- Tokens per port: not enough evidence. %s\n", t.Why)
		return
	}
	fmt.Fprintf(b, "- Tokens per port: %s to %s, median %s, and %s to %s more read from the cache, in %d to %d agent turns. %s\n",
		short(t.PerPort.Low), short(t.PerPort.High), short(t.PerPort.Mid), short(t.CacheReads.Low), short(t.CacheReads.High), t.Rounds.Low, t.Rounds.High, t.Why)
}
