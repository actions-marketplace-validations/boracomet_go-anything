package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/cache"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/fuzz"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/portmap"
	"github.com/boracomet/go-anything/internal/report"
)

// The measuring commands: fuzz, report, map and clean. Each one's logic lives in its own package.
func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newFuzzCmd(), newReportCmd(), newMapCmd(), newCleanCmd())
	})
}

func measureJSON(w io.Writer, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

func measureArg(args []string) string {
	if len(args) == 1 {
		return args[0]
	}
	return "."
}

func newFuzzCmd() *cobra.Command {
	var (
		cases     int
		seed      uint64
		secs      float64
		keep      string
		generator string
		journal   string
		asJSON    bool
		sandbox   bool
		nodeArgs  []string
		resolve   string
		explored  explore.Bounds
	)
	cmd := &cobra.Command{
		Use:   "fuzz [module]",
		Short: "3e. Run fresh inputs from a new seed through the original and the port and report where they differ",
		Long: `Runs inputs the recording does not hold, from a new seed, through the original and the Go
port, and reports where they differ: what the recorded cases did not cover. Recorded strings that
hold JSON, or base64 of JSON, get random values inside them. The exit status is 1 when any
fresh case differs.

--keep appends the mismatching cases to cases.jsonl, --keep=all every fresh case; the recorded
lines stay as they are, so gate accepts the file and the next diff and gate check what was kept.
--journal <file> replays the calls a shadow module journaled instead of generating inputs
(GO_ANYTHING_SHADOW_JOURNAL; see shadow). The journal holds real inputs: keep it where such data
may be kept.
--generator runs your command once per round (GO_ANYTHING_SEED and GO_ANYTHING_CASES set) and
reads what it prints as record --inputs reads a file. Every round also explores the states of each
TS/JS and Python class again, as record does, with argument values drawn from the round's seed
(--explore-states, --explore-depth; 0 states explores nothing).`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if explored.States < 0 || explored.Depth < 0 {
				return errors.New("`--explore-states` and `--explore-depth` must be 0 or more")
			}
			opts := fuzz.Options{ModuleDir: measureArg(args), Cases: cases, Generator: generator, Explore: &explored, NodeArgs: nodeArgs, Journal: journal}
			if cmd.Flags().Changed("seed") {
				opts.Seed = &seed
			}
			if cmd.Flags().Changed("time") {
				if secs != secs || secs < 0 || math.IsInf(secs, 1) {
					return fmt.Errorf("`--time` must be 0 or more seconds (0 runs one round), not %v", secs)
				}
				// A value a time.Duration cannot hold is an error, as the reference's
				// Duration::try_from_secs_f64 refusal is.
				if secs >= float64(math.MaxInt64)/float64(time.Second) {
					return errors.New("`--time` is too large")
				}
				d := time.Duration(secs * float64(time.Second))
				opts.Time = &d
			}
			if cmd.Flags().Changed("keep") {
				switch keep {
				case "", "mismatches":
					opts.Keep = fuzz.KeepMismatches
				case "all":
					opts.Keep = fuzz.KeepAll
				default:
					return fmt.Errorf("`--keep` is `--keep` (the mismatches) or `--keep=all`, not `--keep=%s`", keep)
				}
			}
			ctx, err := withResolveFrom(cmd.Context(), resolve)
			if err != nil {
				return err
			}
			if sandbox {
				// The original only: the port's side is never sandboxed.
				if ctx, err = harness.Sandboxed(ctx); err != nil {
					return err
				}
			}
			ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
			defer stop()
			out, err := fuzz.Run(ctx, opts)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				err = measureJSON(w, out)
			} else {
				_, err = io.WriteString(w, out.Text())
			}
			if err != nil {
				return err
			}
			if out.Failed > 0 {
				return Verdict("%d of %d fresh cases differ from the original", out.Failed, out.Cases)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.IntVar(&cases, "cases", 200, "fresh cases per function in each round")
	f.Uint64Var(&seed, "seed", 0, "seed of the first round; random (and printed) when omitted; later rounds count up")
	f.Float64Var(&secs, "time", 0, "keep running new rounds until this many seconds have passed (one round otherwise)")
	f.StringVar(&keep, "keep", "", "append the mismatching cases (--keep) or every fresh case (--keep=all) to cases.jsonl")
	f.Lookup("keep").NoOptDefVal = "mismatches"
	f.StringVar(&generator, "generator", "", "command that prints each round's inputs in `record --inputs` format, in place of the built-in generator")
	f.StringVar(&journal, "journal", "", "a shadow module's mismatch journal (the file GO_ANYTHING_SHADOW_JOURNAL named): replay its calls in place of generated inputs; each runs twice through the original and counts only when both answers agree; --keep appends the ones the port still gets wrong")
	cmd.MarkFlagsMutuallyExclusive("journal", "generator")
	cmd.MarkFlagsMutuallyExclusive("journal", "seed")
	cmd.MarkFlagsMutuallyExclusive("journal", "time")
	f.IntVar(&explored.States, "explore-states", 100, "explore the states of each TS/JS and Python class in every round, as record does, with argument values drawn from the round's seed, up to N distinct states a class; every transition is run followed by the calls that tell the state it reaches from the others; 0 explores nothing")
	f.IntVar(&explored.Depth, "explore-depth", 8, "the longest call sequence state exploration follows")
	f.BoolVar(&sandbox, "sandbox", false, "run the original with no network, its repository read-only and a CPU limit, as record --sandbox does; fails when the sandbox tool is missing")
	f.StringArrayVar(&nodeArgs, "node-arg", nil, "an extra argument for node, e.g. --node-arg=--import=tsx (repeatable)")
	f.BoolVar(&asJSON, "json", false, "print the outcome as JSON")
	resolveFromFlag(f, &resolve)
	return cmd
}

func newReportCmd() *cobra.Command {
	var out, resolve string
	var asJSON bool
	var minMs int
	var nodeArgs []string
	cmd := &cobra.Command{
		Use:   "report [module]",
		Short: "Write a unit's result for a pull request or README: REPORT.md and card.svg",
		Long: `Writes report/REPORT.md, report/card.svg and report/report.json in the port module: the
recorded cases matched (diff), the speedup from bench, the fallback rate, whether the unit is
switched on, and the machine with its core count. Builds first; every number comes from this run,
except the speedup, which is read from the result bench saved (.go-anything/bench.json): with no
bench result, or one older than the port's code, the card says "not measured" and claims no speed.
A recording that is stale or was edited is refused.

--min-ms runs bench first, with that many milliseconds per function and side, and reports its
fresh result. --node-arg and --resolve-from reach the original in the diff the report runs, and in
that bench.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts := report.Options{ModuleDir: measureArg(args), Out: out, NodeArgs: nodeArgs}
			if cmd.Flags().Changed("min-ms") {
				if minMs < 1 {
					return errors.New("`--min-ms` must be at least 1")
				}
				opts.MinMs = minMs
			}
			ctx, err := withResolveFrom(cmd.Context(), resolve)
			if err != nil {
				return err
			}
			c, err := report.Run(ctx, opts)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				return measureJSON(w, c)
			}
			if _, err := io.WriteString(w, c.Markdown()); err != nil {
				return err
			}
			_, err = fmt.Fprintf(w, "\nWrote %s and %s\n", c.MarkdownPath, c.SVGPath)
			return err
		},
	}
	f := cmd.Flags()
	f.StringVarP(&out, "out", "o", "", "output folder; defaults to <module>/report")
	f.IntVar(&minMs, "min-ms", 200, "time the port first, with at least this many milliseconds per function and side, instead of reading the saved bench result")
	f.StringArrayVar(&nodeArgs, "node-arg", nil, "an extra argument for node, e.g. --node-arg=--import=tsx (repeatable)")
	resolveFromFlag(f, &resolve)
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

func newMapCmd() *cobra.Command {
	var modules []string
	var write, check, asJSON bool
	cmd := &cobra.Command{
		Use:   "map [repo]",
		Short: "Map the port: every unit, its port module, its cases and last diff, its last switch",
		Long: `Maps the port: every unit of the original, the port module that ports it, its cases and last
diff, its last switch from go/audit.jsonl, and which recordings the original has changed past
since they were made. Commit the map (--write) to see upstream changes in it.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// The reference's clap wording for two flags that exclude each other.
			if write && asJSON {
				return errors.New("the argument '--write' cannot be used with '--json'")
			}
			repo := measureArg(args)
			m, err := portmap.Map(repo, modules)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			switch {
			case asJSON:
				if err := measureJSON(w, m); err != nil {
					return err
				}
			case write:
				path := filepath.Join(m.Root, filepath.FromSlash(portmap.MapFile))
				if m.Empty() {
					kept := "nothing was written"
					if _, err := os.Stat(path); err == nil {
						kept = "the map written before was left as it was"
					}
					return fmt.Errorf("nothing to map in %s: no source of a supported language and no port; %s", m.Root, kept)
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(path, []byte(m.Markdown(repo, true)), 0o644); err != nil {
					return err
				}
				fmt.Fprintf(w, "Wrote %s\n", path)
			default:
				if _, err := io.WriteString(w, m.Markdown(repo, false)); err != nil {
					return err
				}
			}
			if check && (m.Changed() > 0 || m.Untrusted() > 0) {
				return fmt.Errorf("%d changed upstream since recorded, %d recordings cannot be trusted", m.Changed(), m.Untrusted())
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringArrayVar(&modules, "modules", nil, "also look for port modules in this folder (modules kept outside the repository)")
	f.BoolVar(&write, "write", false, "write the map to go/PORT_MAP.md in the repository instead of printing it")
	f.BoolVar(&check, "check", false, "exit 1 when the original changed since any port was recorded, or a recording cannot be trusted")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

func newCleanCmd() *cobra.Command {
	var dryRun, goCache, force, asJSON bool
	cmd := &cobra.Command{
		Use:   "clean [repo]",
		Short: "Remove what port modules build and the tool keeps for them (build/, node_modules, .go-anything/ scratch)",
		Long: `Removes, in every port module under the repository (or in the module named), the built
shared library (build/), the node_modules a TS/JS wrapper installed koffi into, and the scratch
state in .go-anything/ (left-out.json, bench.json, leftovers of a killed run). The next build,
record or bench makes them again. gate's baseline (.go-anything/tests.json) and its last verdict
(last-gate.json) are never removed: deleting the baseline would let a port pass by shrinking its
tests or its recording.

Go keeps one build cache (GOCACHE) for every module on the machine, so there is no cache folder
of go-anything's own. --go-cache removes that one too (go clean -cache), which every Go project
here shares, so it also needs --force. --dry-run prints what would go, and its size.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := cache.Clean(cache.Options{Path: measureArg(args), DryRun: dryRun, Cache: goCache, Force: force})
			if err != nil {
				return err
			}
			if asJSON {
				return measureJSON(cmd.OutOrStdout(), c)
			}
			_, err = io.WriteString(cmd.OutOrStdout(), c.Text())
			return err
		},
	}
	f := cmd.Flags()
	f.BoolVar(&dryRun, "dry-run", false, "only print what would be removed and its size")
	f.BoolVar(&goCache, "go-cache", false, "also remove the Go build cache (GOCACHE), with --force")
	f.BoolVar(&force, "force", false, "remove GOCACHE too, which every Go project on this machine shares")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}
