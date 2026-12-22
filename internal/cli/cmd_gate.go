package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/knownfail"
	"github.com/boracomet/go-anything/internal/selftest"
)

func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newGateCmd(), newSelftestCmd(), newLogCmd())
	})
}

// exit ends the process with a status. A verdict that says no (a failed gate, a selftest that let
// a bug through) is not an error to print: it is the answer, and the exit status carries it.
// Tests replace it.
var exit = os.Exit

func printJSON(w io.Writer, v any) error {
	// Markup is not escaped: a path or a message with `<` or `&` reads as written.
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func newGateCmd() *cobra.Command {
	var (
		asJSON, jsonEvents bool
		junitPath          string
		junitFrom          string
		summaryPath        string
		heldOutCases       int
		heldOutSeed        uint64
		acceptKnown        int
		acceptFailures     int
		history            bool
		acceptSmaller      bool
		acceptDropped      uint64
		nodeArgs           []string
		review             gateReview
	)
	cmd := &cobra.Command{
		Use:   "gate [module]",
		Short: "5. Check the definition of done for a port",
		Long: `Runs every check a port must pass before it ships: gofmt, go vet (and staticcheck when
installed), go test, the unsafe audit, nothing unported, a recorded failing case for every error
path of the original, no panic and no dropped error where the original returns one, build, API,
behavior (every recorded case matches), canary (up to 8 recorded calls per function, 200 in all,
replayed with a changed expected answer: a port that matches one returns what the replay expects
instead of computing it), held-out inputs, a recording that is not stale, altered,
missing its recorded-from.json or smaller than at the last passing gate, coverage (every export has
a recorded case, and how much of the original the cases ran), accepted diffs, runtime, spawns, size,
and the cheat guard. A recorded result that is a function fails too: nothing compares it.

Warnings do not fail the gate. They name a missing go.sum, govulncheck findings, and what the
recording did not compare: each error path of the original that no recorded call reached, with an
input line for ` + "`record --inputs`" + `; each direct call that changes a file, uses the network or starts
a program (TypeScript, JavaScript and Python); and recorded results that hold a function.

--summary-file appends the result as Markdown to a file outside the module, such as GitHub's
$GITHUB_STEP_SUMMARY: counts and check names, no input and no result.

Every gate, passed or failed, appends a line to go/audit.jsonl in the original's repository.
The exit status is 0 when every check passes and 1 when one fails.

known-failures.txt (see ` + "`diff --write-known-failures`" + `) lists recorded cases the port does not match yet.
Without --accept-known-failures it is left out and any mismatch fails. With it, listed cases
that fail do not fail the gate, but the verdict then reads "passed with N known failures" (exit
status 0, JSON passed false): it is never a clean pass, and ` + "`enable`" + ` and ` + "`app lift`" + ` refuse it.
A new mismatch outside the list fails; so does a listed case that now passes, until its line
is deleted. --history prints the counts of the last gate runs.

What a passing gate saved to compare the next one with (.go-anything/tests.json) is not committed,
so a fresh clone or a CI checkout has nothing to notice a deleted test with. --base <ref> compares
with a commit instead: it fails on fewer recorded cases, tests, assertions or exports, a test that a
plain ` + "`go test`" + ` may leave out, a larger tolerance, a new known difference, known failure or
waiver, and a changed original, dependency (go.mod, go.sum, go.work, vendor/) or build setting. It
prints the list with its SHA-256; --accept-trust-changes <SHA-256> accepts that list and no other.
In a folder where the last gate had that file, a missing one fails until it is restored or
--accept-missing-baseline "<reason>" accepts it.

A port written by hand, a Go module at go/ with no go-anything.json and recorded cases in
go/app-cases, is gated with ` + "`gate <repo> --build \"<command>\"`" + `: the Go checks, every recorded case
replayed against that build, and ` + "`obligations --check`" + ` when the repository keeps obligations.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("junit-from") {
				if len(args) > 0 {
					return fmt.Errorf("--junit-from cannot be used with a module path")
				}
				for _, conflict := range append([]string{"json", "json-events", "held-out-cases", "held-out-seed", "accept-known-diffs", "accept-smaller-recording", "accept-dropped", "node-arg", "summary-file"}, gateReviewFlags...) {
					if cmd.Flags().Changed(conflict) {
						return fmt.Errorf("--junit-from cannot be used with --%s", conflict)
					}
				}
				if junitPath != "" {
					var buf bytes.Buffer
					if err := gate.WriteJUnitFromFile(&buf, junitFrom); err != nil {
						return fmt.Errorf("converting %s: %w", junitFrom, err)
					}
					if dir := filepath.Dir(junitPath); dir != "" && dir != "." {
						if err := os.MkdirAll(dir, 0o755); err != nil {
							return err
						}
					}
					return os.WriteFile(junitPath, buf.Bytes(), 0o644)
				}
				if err := gate.WriteJUnitFromFile(cmd.OutOrStdout(), junitFrom); err != nil {
					return fmt.Errorf("converting %s: %w", junitFrom, err)
				}
				return nil
			}
			moduleDir := "."
			if len(args) == 1 {
				moduleDir = args[0]
			}
			if history {
				for _, conflict := range append([]string{"json-events", "junit", "held-out-cases", "held-out-seed", "accept-known-diffs", "accept-known-failures", "accept-smaller-recording", "accept-dropped", "node-arg", "summary-file"}, gateReviewFlags...) {
					if cmd.Flags().Changed(conflict) {
						return fmt.Errorf("--history only prints earlier runs and cannot be used with --%s", conflict)
					}
				}
				return printHistory(cmd.OutOrStdout(), moduleDir, asJSON)
			}
			if asJSON && jsonEvents {
				return fmt.Errorf("--json and --json-events cannot be used together")
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			out := cmd.OutOrStdout()
			opts := gate.DefaultOptions()
			opts.Version = Version
			opts.HeldOutCases = heldOutCases
			if cmd.Flags().Changed("held-out-seed") {
				opts.HeldOutSeed = &heldOutSeed
			}
			if cmd.Flags().Changed("accept-known-diffs") {
				opts.AcceptKnownDiffs = &acceptKnown
			}
			if cmd.Flags().Changed("accept-known-failures") {
				if acceptFailures < 0 {
					return fmt.Errorf("--accept-known-failures takes the number of entries added to %s since the last passing gate", knownfail.File)
				}
				opts.AcceptKnownFailures = &acceptFailures
			}
			if cmd.Flags().Changed("accept-dropped") {
				opts.AcceptDropped = &acceptDropped
			}
			opts.AcceptSmallerRecording = acceptSmaller
			opts.NodeArgs = nodeArgs
			if err := review.apply(cmd, &opts); err != nil {
				return err
			}
			if jsonEvents {
				opts.OnCheck = func(c gate.Check) {
					line, _ := json.Marshal(c)
					var event map[string]any
					_ = json.Unmarshal(line, &event)
					event["event"] = "check"
					delete(event, "fix")
					b, _ := json.Marshal(event)
					fmt.Fprintln(out, string(b))
				}
			}
			var summary *gate.Summary
			if summaryPath != "" {
				var err error
				if summary, err = gate.OpenSummary(summaryPath, moduleDir); err != nil {
					return err
				}
			}
			outcome, err := gate.Run(ctx, moduleDir, opts, gate.DefaultDeps())
			var summaryErr error // reported after the result, which it must not hide
			if summary != nil {
				summaryErr = summary.Write(moduleDir, outcome)
			}
			if err != nil {
				return errors.Join(err, summaryErr)
			}
			switch {
			case jsonEvents:
				data, _ := json.Marshal(outcome)
				var line map[string]any
				_ = json.Unmarshal(data, &line)
				line["event"] = "result"
				b, _ := json.Marshal(line)
				fmt.Fprintln(out, string(b))
			case asJSON:
				if err := printJSON(out, outcome); err != nil {
					return err
				}
			default:
				fmt.Fprint(out, gate.Text(outcome))
			}
			if junitPath != "" {
				if err := gate.WriteJUnitFile(junitPath, outcome); err != nil {
					return err
				}
			}
			if summaryErr != nil {
				return summaryErr
			}
			// A gate that passed with known failures is not a clean pass, but it is not a failed
			// gate: the caller asked for it by name and the verdict says so.
			if !outcome.Passed && !strings.HasPrefix(outcome.Result, "passed with ") {
				exit(1)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	f.BoolVar(&jsonEvents, "json-events", false, "print each check as a JSON line as soon as it is known, then a result line")
	f.StringVar(&junitPath, "junit", "", "write JUnit XML (check names and outcomes only, no raw inputs) to this file")
	f.StringVar(&junitFrom, "junit-from", "", "convert a saved `gate --json` file to JUnit XML without running the gate")
	f.StringVar(&summaryPath, "summary-file", "", "append the result as Markdown (counts and check names, no input and no result) to this file outside the module, e.g. $GITHUB_STEP_SUMMARY")
	f.IntVar(&heldOutCases, "held-out-cases", gate.HeldOutCases, "fresh inputs per function (and as many perturbed recorded ones) the held-out check runs after behavior passes; 0 turns it off")
	f.Uint64Var(&heldOutSeed, "held-out-seed", 0, "draw the held-out inputs from this seed, to replay a failing run")
	f.IntVar(&acceptKnown, "accept-known-diffs", 0, "you have read the entries of known-diffs.jsonl (this many): cases they accept count as matches")
	f.IntVar(&acceptFailures, "accept-known-failures", 0, "you have read known-failures.txt: this many entries were added to it since the last passing gate (all of them when there is none). Listed cases that fail then count as known failures and the verdict reads `passed with N known failures`, never a clean pass; without the flag any mismatch fails")
	f.BoolVar(&history, "history", false, "print the passing, known-failing and failing counts of the last gate runs instead of running the gate")
	f.Uint64Var(&acceptDropped, "accept-dropped", 0, "record could not record this many generated cases, and you have looked at them")
	f.StringArrayVar(&nodeArgs, "node-arg", nil, "extra arguments for node, e.g. --node-arg=--import=tsx")
	review.register(cmd)
	f.BoolVar(&acceptSmaller, "accept-smaller-recording", false, "the recording has fewer cases than at the last passing gate, and that is meant")
	return cmd
}

func newSelftestCmd() *cobra.Command {
	var (
		langs  []string
		keep   bool
		strict bool
		only   []string
		asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "selftest",
		Short: "Check the checking: plant wrong ports and tamper with the recording, and require diff or gate to refuse each",
		Long: `Plants deliberately wrong ports (and tampers with the recording) against a tiny built-in
original in a scratch folder, and requires diff or gate to refuse each one and to pass one
correct port. Prints each planted bug and whether it was caught.

The rows that replay cases against the built port need the record and diff harness; without it
they are reported as not judged and the selftest fails, saying so.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var ls []core.Lang
			for _, l := range langs {
				ls = append(ls, core.Lang(l))
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			errw := cmd.ErrOrStderr()
			report, err := selftest.Run(ctx, selftest.Options{
				Langs: ls, Keep: keep, Strict: strict, Only: only, Version: Version,
				Progress: func(line string) { fmt.Fprintf(errw, "selftest: %s\n", line) },
			})
			if err != nil {
				return err
			}
			if asJSON {
				if err := printJSON(cmd.OutOrStdout(), report); err != nil {
					return err
				}
			} else {
				fmt.Fprint(cmd.OutOrStdout(), selftest.Text(report))
			}
			if !report.Passed {
				exit(1)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringSliceVar(&langs, "lang", nil, "languages to test (python, ts); every one with a built-in original when omitted")
	f.BoolVar(&keep, "keep", false, "leave the scratch folder in place and print where it is")
	f.BoolVar(&strict, "strict", false, "fail on a documented known gap too, not only on a bug that should have been caught")
	f.StringSliceVar(&only, "only", nil, "run only the planted bugs with these ids (hard-coded-table, delete-cases, ...)")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

func newLogCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "log [repo]",
		Short: "Show the audit log: every switch and every gate, newest last",
		Long: `Prints go/audit.jsonl of the repository (a port module folder reads its original's
repository): the time in UTC, the command, the port module, what changed, the go-anything version
and the repository's commit. The file is only ever appended to; it holds no user name, email
address or absolute path, so it can be committed with the port.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			abs, err := filepath.Abs(repo)
			if err != nil {
				return err
			}
			log, err := audit.Read(abs)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(cmd.OutOrStdout(), log)
			}
			fmt.Fprint(cmd.OutOrStdout(), audit.Text(log))
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the log as JSON")
	return cmd
}

// printHistory prints the counts of the last gate runs of a port module, oldest first.
func printHistory(w io.Writer, moduleDir string, asJSON bool) error {
	runs, err := knownfail.ReadHistory(moduleDir)
	if err != nil {
		return err
	}
	if runs == nil {
		runs = []knownfail.Run{}
	}
	if asJSON {
		return printJSON(w, map[string]any{"schema": "go-anything/gate-history@1", "runs": runs})
	}
	if len(runs) == 0 {
		fmt.Fprintf(w, "no gate run is recorded in %s yet\n", filepath.Join(moduleDir, filepath.FromSlash(knownfail.History)))
		return nil
	}
	for _, r := range runs {
		commit := ""
		if r.Commit != "" {
			commit = " " + r.Commit[:min(len(r.Commit), 8)]
		}
		fmt.Fprintf(w, "%s%s  %s  (%s)\n", r.At, commit, r.Line(), r.Result)
	}
	return nil
}
