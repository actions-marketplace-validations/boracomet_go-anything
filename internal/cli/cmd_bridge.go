package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/boracomet/go-anything/internal/android"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/boracomet/go-anything/internal/boundaries"
	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/explore"
	"github.com/boracomet/go-anything/internal/fromtests"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/knownfail"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/pin"
	"github.com/boracomet/go-anything/internal/process"
	"github.com/boracomet/go-anything/internal/recording"
)

func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(bridgeCmd(), refreshCmd(), buildCmd(), recordCmd(), diffCmd(), benchCmd())
	})
}

// shownMismatches is how many mismatches `diff` prints in full.
const shownMismatches = 20

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func bridgeCmd() *cobra.Command {
	var opts bridge.Options
	var lang, exports, endState string
	cmd := &cobra.Command{
		Use:   "bridge <repo> <unit>",
		Short: "Write the port module of a unit: stubs to port, the cgo side and the wrapper callers load",
		Long: `<repo> is the repository root; <unit> is a unit id from analyze,
or a source file inside a unit to bridge on its own.

bridge writes <repo>/go/<unit>-go/: go.mod, go-anything.json, port/port.go with one typed
stub per export (the only file you write), the generated cgo side (main.go, wire.go) and the
wrapper the original's runtime loads (python/<name>/__init__.py with ctypes, or index.cjs with
koffi), which keeps the original's names, parameters, defaults and exception classes.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.Root, opts.Unit, opts.Lang = args[0], args[1], core.Lang(lang)
			if cmd.Flags().Changed("end-state") && !slices.Contains(core.EndStates, endState) {
				return fmt.Errorf("`--end-state` must be replace, bindings or scaffold, not %s", endState)
			}
			var out *bridge.Outcome
			var err error
			if exports != "" {
				ux, rerr := bridge.ReadExports(exports)
				if rerr != nil {
					return rerr
				}
				out, err = bridge.Scaffold(opts, ux)
			} else {
				out, err = bridge.Bridge(opts)
			}
			if err != nil {
				return err
			}
			if endState != "" {
				if err := bridge.SetEndState(out.ModuleDir, endState); err != nil {
					return err
				}
			}
			w := cmd.OutOrStdout()
			m := out.Manifest
			fmt.Fprintf(w, "Bridged %s (%s) into %s\n", m.Unit, m.Language.DisplayName(), out.ModuleDir)
			var names []string
			for _, e := range m.Exports {
				names = append(names, e.Name)
			}
			for _, c := range m.Classes {
				names = append(names, "class "+c.Name)
			}
			fmt.Fprintf(w, "Port these in %s: %s\n", core.PortFile, strings.Join(names, ", "))
			for _, k := range m.Kept {
				fmt.Fprintf(w, "Stays in the original: %s\n", bridge.KeptLine(k))
			}
			for _, n := range out.Notes {
				fmt.Fprintf(w, "Note: %s\n", n)
			}
			fmt.Fprintf(w, "Next: %s record %s\n", core.Name, out.ModuleDir)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&lang, "lang", "", "source language (python or ts); detected when left out")
	f.StringVarP(&opts.Out, "out", "o", "", "the port module's folder (default <repo>/go/<unit>-go)")
	f.StringVar(&opts.Name, "name", "", "the module name (default <unit>-go)")
	f.StringVar((*string)(&opts.Kind), "kind", "", "TS/JS units: `cshared` (the C shared library, loaded with koffi; the default) or `wasm` (a WebAssembly module, GOOS=wasip1, that Node runs with no package)")
	f.BoolVar(&opts.Force, "force", false, "write the generated files of an existing port module again (port/port.go is kept)")
	f.StringVar(&exports, "exports", "", `read the unit's exports from this JSON file instead of the language plugin: {"files", "exports", "classes", "kept"}`)
	f.StringArrayVar(&opts.Keep, "keep", nil, "keep an export in the original: `name` or `name: reason` (repeatable)")
	f.StringArrayVar(&opts.Batch, "batch", nil, "add a batch class: `function:param` runs function over many param values kept in Go, on all cores (repeatable)")
	f.StringVar(&endState, "end-state", "", "what the bindings are for once the port is done: `replace` (the original is deleted after cut-over), `bindings` (callers keep importing it: public API) or `scaffold` (the bindings are deleted at cut-over); kept in go-anything.json")
	f.StringArrayVar(&opts.AsJSON, "as-json", nil, "TypeScript/JavaScript only: bridge a type parameter as JSON values (`T`) when the app only fills it with data, instead of keeping the generic export in the original (repeatable)")
	return cmd
}

func refreshCmd() *cobra.Command {
	var batches []string
	cmd := &cobra.Command{
		Use:   "refresh [module]",
		Short: "Regenerate the cgo side and the wrapper from the signatures in port/port.go",
		Long: `refresh reads the signatures in port/port.go and regenerates main.go, wire.go, goany/ and the
wrapper the original's callers load (python/<name>/__init__.py or index.cjs) to match them,
updating go-anything.json: a parameter the port now takes by pointer is changed in place and
written back to the caller's object, a last parameter stdout *strings.Builder prints through the
caller, and a changed type is read back into the manifest. port/port.go is never written.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := bridge.AddBatches(moduleArg(args), batches)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			for _, c := range r.Changes {
				fmt.Fprintf(w, "Changed: %s\n", c)
			}
			fmt.Fprintf(w, "Regenerated %s for %s\n", strings.Join(r.Files, ", "), strings.Join(r.Functions, ", "))
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&batches, "batch", nil, "add a batch class: `function:param` runs function over many param values kept in Go, on all cores (repeatable)")
	return cmd
}

func buildCmd() *cobra.Command {
	var profile, ndk, jniLibs string
	var abis []string
	var api int
	cmd := &cobra.Command{
		Use:   "build [module]",
		Short: "Build the port module's C shared library (go build -buildmode=c-shared), or with --profile android the JNI library for Android ABIs into jniLibs/",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := moduleArg(args)
			if err := checkProfile(profile); err != nil {
				return err
			}
			if profile == "host" {
				if len(abis) > 0 || cmd.Flags().Changed("api") || ndk != "" || jniLibs != "" {
					return errors.New("`--abi`, `--api`, `--ndk` and `--jni-libs` need `--profile android`")
				}
				lib, err := build.Build(cmd.Context(), dir)
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Built %s\n", filepath.Join(dir, build.Dir, filepath.Base(lib)))
				return nil
			}
			report, err := android.Build(cmd.Context(), dir, android.Options{ABIs: abis, API: api, NDK: ndk, Out: jniLibs})
			if err != nil {
				return err
			}
			for _, l := range report.Libraries {
				fmt.Fprintf(cmd.OutOrStdout(), "Built %s (%d JNI entry points checked, API %d)\n", l.Path, l.EntryPoints, report.API)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&profile, "profile", "host", "target: `host` (this machine) or `android` (needs the Android NDK; Java and Kotlin units)")
	f.StringArrayVar(&abis, "abi", nil, "Android ABI to build; repeatable. Defaults to arm64-v8a, armeabi-v7a and x86_64")
	f.IntVar(&api, "api", android.DefaultAPI, "Android API level the libraries target (at least 26)")
	f.StringVar(&ndk, "ndk", "", "Android NDK root; found from ANDROID_NDK_HOME or the SDK when omitted")
	f.StringVar(&jniLibs, "jni-libs", "", "where to install the Android libraries; defaults to <module>/jniLibs")
	return cmd
}

// checkProfile refuses a --profile other than host and android.
func checkProfile(profile string) error {
	if profile != "host" && profile != "android" {
		return fmt.Errorf("invalid --profile %q: use host or android", profile)
	}
	return nil
}

func moduleArg(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return "."
}

// boolPair reads a `--x`/`--no-x` pair: nil when neither was given, the last one given wins.
func boolPair(cmd *cobra.Command, name string) *bool {
	on, off := cmd.Flags().Changed(name), cmd.Flags().Changed("no-"+name)
	if !on && !off {
		return nil
	}
	v, _ := cmd.Flags().GetBool(name)
	if off {
		no, _ := cmd.Flags().GetBool("no-" + name)
		if no && !(on && v) {
			v = false
		}
	}
	return &v
}

func recordCmd() *cobra.Command {
	var opts harness.RecordOptions
	var tolerance float64
	var resolveFrom, module string
	var fromTests, pinClock, noPinClock bool
	var profile, device string
	explored := explore.DefaultBounds()
	cmd := &cobra.Command{
		Use:   "record [module] [-- test command]",
		Short: "Run the original on generated and given inputs and save what each call did",
		Long: `record runs the original in its own runtime on generated inputs (edge cases per type and
the semantic traps) and on --inputs, and writes cases.jsonl: what each call returned or threw,
its arguments after the call when they changed, and what it printed. It also writes
recorded-from.json, and saves the comparison settings in go-anything.json for diff and gate.

--from-tests -- <command> also records every call the original's own test suite makes to the
unit's functions (` + "`-- npx jest`" + ` or any runner for TS/JS, ` + "`-- pytest`" + ` for Python); the calls are kept
in test-inputs.jsonl. --pin-clock fixes the clock and random numbers on both sides for this and
every later run (pinned.json), and writes pinned/pinned.go for the port to read them from.
--sandbox runs the original with no network, its repository read-only and a CPU limit.

Each TS/JS and Python class is explored as a model checker explores a spec: from each
constructor, every method is called on small shared arguments in every state found, breadth
first; every transition is recorded followed by the calls that tell the state it reaches from
every other state, so a port that answers each call right but keeps the wrong state fails diff.
--explore-states and --explore-depth bound it (0 states explores nothing); explore.json in the
module sets arguments, fields to ignore and bounds per class.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if dash := cmd.ArgsLenAtDash(); dash >= 0 {
				args = args[:dash]
			}
			return cobra.MaximumNArgs(1)(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			var testCommand []string
			if dash := cmd.ArgsLenAtDash(); dash >= 0 {
				args, testCommand = args[:dash], args[dash:]
			}
			dir := moduleArg(args)
			switch {
			case opts.Sandbox && fromTests:
				return errors.New(fromtests.NotSandboxed)
			case !fromTests && len(testCommand) > 0:
				return errors.New("a command after `--` is the test suite for `--from-tests`; add the flag")
			case fromTests && len(testCommand) == 0:
				return errors.New("--from-tests needs the test command after `--`, e.g. `-- npx jest` or `-- pytest`")
			case pinClock && noPinClock:
				return errors.New("--pin-clock and --no-pin-clock cannot be used together")
			}
			if err := checkProfile(profile); err != nil {
				return err
			}
			ctx := cmd.Context()
			switch {
			case profile == "host" && device != "":
				return errors.New("`--device` needs `--profile android`")
			case profile == "android" && opts.Sandbox:
				return errors.New("`--sandbox` runs the original on this machine; it does not apply to `--profile android`")
			case profile == "android" && fromTests:
				return errors.New("`--from-tests` runs the original's tests on this machine; it does not apply to `--profile android`")
			case profile == "android":
				dev, err := androidDevice(dir, device, "")
				if err != nil {
					return err
				}
				defer dev.Close()
				ctx = harness.OnDevice(ctx, dev)
			}
			if pinClock || noPinClock {
				opts.PinClock = &pinClock
			}
			if explored.States < 0 || explored.Depth < 0 {
				return errors.New("`--explore-states` and `--explore-depth` must be 0 or more")
			}
			opts.Explore = &explored
			if cmd.Flags().Changed("float-tolerance") {
				if err := mismatch.CheckTolerance(tolerance); err != nil {
					return err
				}
				opts.FloatTolerance = &tolerance
			}
			if cmd.Flags().Changed("count") && !cmd.Flags().Changed("cases") {
				opts.Cases, _ = cmd.Flags().GetInt("count")
			}
			opts.IgnoreKeyOrder = boolPair(cmd, "ignore-key-order")
			opts.Messages = boolPair(cmd, "messages")
			w := cmd.OutOrStdout()
			if fromTests {
				c, err := fromtests.Run(dir, testCommand)
				if err != nil {
					return err
				}
				defer c.Remove()
				failed := ""
				if !c.TestsPassed {
					failed = " (the test command failed; calls made before that are kept)"
				}
				fmt.Fprintf(w, "Captured %s from the tests%s:\n", plural(c.Calls(), "call"), failed)
				names := make([]string, 0, len(c.PerFunction))
				for n := range c.PerFunction {
					names = append(names, n)
				}
				sort.Strings(names)
				for _, n := range names {
					fmt.Fprintf(w, "  %s: %d\n", n, c.PerFunction[n])
				}
				for _, s := range c.Skipped {
					fmt.Fprintf(w, "  not captured: %s\n", s)
				}
				if notice := c.CappedNotice(); notice != "" {
					fmt.Fprintf(w, "  %s\n", notice)
				}
				combined, err := fromtests.WithOwnInputs(dir, opts.Inputs, c.Inputs)
				if err != nil {
					return err
				}
				if combined != c.Inputs {
					defer os.Remove(combined)
				}
				if err := fromtests.Publish(dir, c.Inputs); err != nil {
					return err
				}
				opts.Inputs = combined
			}
			ctx, err := withResolveFrom(ctx, resolveFrom)
			if err != nil {
				return err
			}
			if module != "" {
				if ctx, err = harness.WithModule(ctx, module); err != nil {
					return err
				}
			}
			out, err := harness.Record(ctx, dir, opts)
			if err != nil {
				return err
			}
			if out.Helper != "" {
				fmt.Fprintf(w, "Wrote %s: import %q in %s and call pinned.NowMs() (or NowSecs()) and pinned.Random() where the original reads the clock or draws a number\n",
					out.Helper, pin.ImportPath(dir), core.PortFile)
			}
			fmt.Fprintf(w, "Recorded %s (%d threw) in %s\n", plural(out.Cases, "case"), out.Errors, filepath.Join(dir, core.CasesFile))
			m, err := core.ReadManifest(dir)
			if err == nil {
				for _, e := range m.Exports {
					fmt.Fprintf(w, "  %s: %d\n", e.Name, out.PerFunction[e.Name])
				}
				for _, c := range m.Classes {
					fmt.Fprintf(w, "  class %s: %s\n", c.Name, plural(out.PerFunction[c.Name], "scenario"))
				}
			}
			for _, s := range out.Explored {
				fmt.Fprintf(w, "Explored the states of %s\n", explore.SummaryLine(s))
			}
			if out.ExploreSkipped != "" {
				fmt.Fprintf(w, "Not explored: %s\n", out.ExploreSkipped)
			}
			fmt.Fprintf(w, "%s from the semantic traps, %s from --inputs\n", plural(out.Traps, "case"), plural(out.FromFile, "case"))
			if out.Boundaries > 0 {
				fmt.Fprintf(w, "%s at the constants the original compares with (each one and its neighbours)\n", plural(out.Boundaries, "case"))
			}
			if out.BoundariesOver > 0 {
				fmt.Fprintf(w, "%s more left out: at most %d per function are tried\n", plural(out.BoundariesOver, "compared constant"), boundaries.MaxPerFunction)
			}
			if len(out.BoundariesMissed) > 0 {
				fmt.Fprintln(w, "No recorded case hits these constants the original compares with (add a call with --inputs):")
				for _, u := range out.BoundariesMissed {
					fmt.Fprintf(w, "  %s\n", u)
				}
			}
			if warning := out.MostlyThrew(); warning != "" {
				fmt.Fprintf(w, "Warning: %s.\n", warning)
			}
			if out.PersonalData != nil {
				fmt.Fprintf(w, "Warning: %s.\n", out.PersonalData.Warning)
			}
			if len(out.Instances) > 0 {
				fmt.Fprintf(w, "Warning: `gate` and `enable` refuse what returned an instance of a class, unless it is on already:\n%s\n%s.\n",
					gate.InstancesDetail(out.Instances), gate.InstancesFix(out.Instances))
			}
			if len(out.RegexFunctions) > 0 {
				fmt.Fprintf(w, "Regex traps (non-ASCII \\w, \\b and case folding) added for: %s\n", strings.Join(out.RegexFunctions, ", "))
			}
			if len(out.TimedOut) > 0 {
				fmt.Fprintf(w, "Left out %s the original ran too long on (over %s seconds, 10 by default). The original does this itself, so the port need not match it there:\n", plural(len(out.TimedOut), "input"), harness.EnvCaseTimeout)
				for _, l := range out.TimedOut {
					fmt.Fprintf(w, "  %s(%s)\n", l.Fn, l.Args)
				}
			}
			if len(out.Dropped) > 0 {
				fmt.Fprintf(w, "Left out %d of %d generated inputs the original could not be recorded on (allowed with --allow-dropped; gate refuses a recording that dropped any):\n", len(out.Dropped), out.Generated)
				for _, l := range out.Dropped {
					fmt.Fprintf(w, "  %s: %s (input %s)\n", l.Fn, firstLine(l.Why), l.Input)
				}
			}
			if out.Pinned != nil {
				fmt.Fprintf(w, "Clock pinned at %d ms (UTC), random numbers from seed %d (%s)\n", out.Pinned.NowMs, out.Pinned.Seed, pin.File)
			}
			if err == nil {
				fmt.Fprintln(w, comparisonLine(mismatch.Options{FloatTolerance: m.FloatTolerance, IgnoreKeyOrder: m.IgnoreKeyOrder, Messages: m.Messages}, 0))
			}
			// How much of the original the recorded cases ran (rust-anything's record measures it
			// and prints `Coverage:`); a harness that cannot measure leaves the line out.
			if err == nil && out.Cases > 0 {
				if sources, serr := (gate.SourceOriginal{}).SourceFiles(m, dir); serr == nil {
					if cov, cerr := harness.Coverage(cmd.Context(), dir, sources, opts.NodeArgs); cerr == nil {
						if line := gate.CoverageLine(cov); line != "" {
							fmt.Fprintf(w, "Coverage: %s\n", line)
						}
					}
				}
			}
			if len(out.Decoded) > 0 {
				fmt.Fprintf(w, "Decoded inside: %s: %s\n", strings.Join(out.Decoded, ", "), lang.DecodedInputAdvice)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.IntVar(&opts.Cases, "cases", 200, "generated cases per function")
	f.Int("count", 200, "the same as --cases (rust-anything's name)")
	_ = f.MarkHidden("count")
	f.StringVar(&opts.Inputs, "inputs", "", `extra cases: JSONL of {"fn": name, "args": [...]}, plus "kwargs": {...} for Python`)
	f.Float64Var(&tolerance, "float-tolerance", 0, "floats match within this share of the larger magnitude, e.g. 1e-9 for numeric code; saved for diff and gate, 0 removes it")
	f.BoolVar(&opts.AllowLargeTolerance, "allow-large-tolerance", false, "allow a --float-tolerance above 1e-6, which forgives differences that are not rounding")
	f.Bool("ignore-key-order", false, "compare objects regardless of key order, now and in every later diff and gate")
	f.Bool("no-ignore-key-order", false, `save "keep the original's key order", undoing an earlier --ignore-key-order`)
	f.Bool("messages", false, "compare error messages as well as error classes, now and in every later diff and gate")
	f.Bool("no-messages", false, `save "compare errors by class only", undoing an earlier --messages`)
	f.IntVar(&opts.AllowDropped, "allow-dropped", 0, "leave out up to N generated inputs the original could not be recorded on (it ended the run); without it record fails and keeps the old recording")
	f.StringArrayVar(&opts.NodeArgs, "node-arg", nil, "an extra argument for node, e.g. --node-arg=--experimental-transform-types (repeatable)")
	f.BoolVar(&fromTests, "from-tests", false, "also record every call the original's own test suite makes to the unit's functions: --from-tests -- npx jest (TS/JS, any runner) or -- pytest (Python)")
	f.BoolVar(&pinClock, "pin-clock", false, "pin the clock and random numbers (TZ=UTC, Date.now, new Date, Math.random; time.time, datetime.now, date.today, random) on both sides, now and in every later run, saved in pinned.json; writes pinned/pinned.go for the port")
	f.BoolVar(&noPinClock, "no-pin-clock", false, "stop pinning the clock and random numbers")
	f.IntVar(&explored.States, "explore-states", explored.States, "explore the states of each class (TS/JS and Python), up to N distinct states a class: every method is called in every state reached, and each transition is recorded followed by the calls that tell the state it reaches from every other state, so a port that answers right but lands in the wrong state fails diff; 0 explores nothing")
	f.IntVar(&explored.Depth, "explore-depth", explored.Depth, "the longest call sequence state exploration follows")
	f.StringVar(&profile, "profile", "host", "target: `host` (this machine) or `android` (the original runs under ART on a connected device; Java and Kotlin units)")
	f.StringVar(&device, "device", "", "Android device serial; picked automatically when only one is connected")
	resolveFromFlag(f, &resolveFrom)
	f.StringVar(&module, "module", "", "TS/JS: import the original from this JS module (the built output, e.g. dist/score.js) instead of the TypeScript source")
	f.BoolVar(&opts.Sandbox, "sandbox", false, "run the original with no network, its repository read-only and a CPU limit ("+process.EnvSandboxCPU+" seconds, 600 by default; "+process.EnvSandboxMemoryMB+", 4096, Linux only): bubblewrap on Linux, sandbox-exec on macOS; fails when the tool is missing")
	return cmd
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// comparisonLine is `comparison: exact`, or what was loosened.
func comparisonLine(o mismatch.Options, known int) string {
	var parts []string
	if o.FloatTolerance != 0 {
		parts = append(parts, fmt.Sprintf("float tolerance %v", o.FloatTolerance))
	}
	if o.IgnoreKeyOrder {
		parts = append(parts, "key order ignored")
	}
	if known > 0 {
		parts = append(parts, fmt.Sprintf("%s in %s", plural(known, "known difference"), core.KnownDiffsFile))
	}
	line := "comparison: exact"
	if len(parts) > 0 {
		line = "comparison loosened: " + strings.Join(parts, ", ")
	}
	if o.Messages {
		line += "; error messages compared"
	} else {
		line += "; errors compared by class (record --messages compares messages too)"
	}
	return line
}

func diffCmd() *cobra.Command {
	var profile, device, jniLibs string
	var nodeArgs []string
	var asJSON, redact, all bool
	var tolerance float64
	var allowLarge bool
	var writeKnown, pruneKnown bool
	var group string
	var show int
	cmd := &cobra.Command{
		Use:   "diff [module]",
		Short: "Replay every recorded case against the built port, called as the original's callers call it",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := moduleArg(args)
			var o core.DiffOptions
			if cmd.Flags().Changed("show") && group == "" {
				return errors.New("the argument '--show' requires '--group'")
			}
			if show < 1 {
				return errors.New("`--show` must be at least 1")
			}
			if cmd.Flags().Changed("float-tolerance") {
				if err := mismatch.CheckTolerance(tolerance); err != nil {
					return err
				}
				if tolerance > mismatch.LargeTolerance && !allowLarge {
					return fmt.Errorf("--float-tolerance %v is above %v: pass --allow-large-tolerance if you mean it", tolerance, mismatch.LargeTolerance)
				}
				o.FloatTolerance = &tolerance
			}
			o.IgnoreKeyOrder = boolPair(cmd, "ignore-key-order")
			o.NodeArgs = nodeArgs
			if err := checkProfile(profile); err != nil {
				return err
			}
			ctx := cmd.Context()
			if profile == "host" && (device != "" || jniLibs != "") {
				return errors.New("`--device` and `--jni-libs` need `--profile android`")
			}
			if profile == "android" {
				dev, err := androidDevice(dir, device, jniLibs)
				if err != nil {
					return err
				}
				defer dev.Close()
				ctx = harness.OnDevice(ctx, dev)
			}
			update := harness.KnownFailuresRead
			switch {
			case writeKnown && group != "":
				return errors.New("`--write-known-failures` compares every case: leave out `--group`")
			case writeKnown:
				update = harness.KnownFailuresWrite
			case pruneKnown:
				update = harness.KnownFailuresPrune
			}
			d, err := harness.Diff(ctx, dir, o)
			if err != nil {
				return err
			}
			if err := harness.ApplyKnownFailures(dir, d, update); err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			limit := shownMismatches
			shown := d
			if group != "" {
				if shown, err = onlyGroup(d, group); err != nil {
					return err
				}
				limit = show
			}
			if all {
				limit = len(d.Mismatches) // no case or batch mismatch is cut
				for _, b := range d.Batches {
					limit += len(b.Mismatches)
				}
			}
			if asJSON {
				if err := printDiffJSON(w, shown, redact, limit); err != nil {
					return err
				}
			} else {
				more := "--all lists them"
				if group != "" {
					more = "--show N lists more"
				}
				printDiffMore(w, shown, redact, limit, more)
			}
			if d.Failed > 0 || len(d.Problems) > 0 {
				return Verdict("%d of %d cases differ%s%s", d.Failed, d.Total, harness.BatchFailureSuffix(d.Batches), problemSuffix(d))
			}
			if d.BatchesFailed() {
				return Verdict("%d/%d cases match, but a batch index does not%s", d.Passed, d.Total, harness.BatchFailureSuffix(d.Batches))
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&asJSON, "json", false, "print the outcome as JSON")
	f.BoolVar(&all, "all", false, "list every mismatch, not only the first 20 (the distinct differences always count them all)")
	f.StringVar(&group, "group", "", "print the mismatches of one distinct difference, by the id the grouped output shows; the verdict stays the whole diff's")
	f.IntVar(&show, "show", 5, "how many mismatches of --group to print")
	cmd.MarkFlagsMutuallyExclusive("group", "all")
	f.BoolVar(&writeKnown, "write-known-failures", false, "list every case that fails now in known-failures.txt, replacing it, while the port is under way. A listed case is reported as a known failure, never as a match: gate still fails on it unless run with --accept-known-failures N")
	f.BoolVar(&pruneKnown, "prune-known-failures", false, "delete the entries of known-failures.txt that no longer fail")
	cmd.MarkFlagsMutuallyExclusive("write-known-failures", "prune-known-failures")
	cmd.MarkFlagsMutuallyExclusive("prune-known-failures", "group")
	f.BoolVar(&redact, "redact", false, "print mismatches as shapes only: types, lengths and unsalted FNV-64 hashes, no values (a hash of a short or guessable value can be found by trying candidates)")
	f.Bool("ignore-key-order", false, "compare objects regardless of key order for this run")
	f.Bool("no-ignore-key-order", false, "compare key order for this run, whatever record saved")
	f.Float64Var(&tolerance, "float-tolerance", 0, "floats match within this share of the larger magnitude for this run")
	f.BoolVar(&allowLarge, "allow-large-tolerance", false, "allow a --float-tolerance above 1e-6")
	f.StringArrayVar(&nodeArgs, "node-arg", nil, "an extra argument for node, e.g. --node-arg=--experimental-transform-types (repeatable)")
	f.StringVar(&profile, "profile", "host", "target: `host` (this machine) or `android` (the port's library for the device's ABI, under ART on a connected device; Java and Kotlin units)")
	f.StringVar(&device, "device", "", "Android device serial; picked automatically when only one is connected")
	f.StringVar(&jniLibs, "jni-libs", "", "Android libraries folder to diff; defaults to <module>/jniLibs")
	return cmd
}

// androidDevice refuses a unit that does not run on ART before it connects to the device (with
// its scratch folder made; Close removes it).
func androidDevice(dir, serial, jniLibs string) (*android.Device, error) {
	m, err := core.ReadManifest(dir)
	if err != nil {
		return nil, err
	}
	if err := harness.CheckAndroid(m); err != nil {
		return nil, err
	}
	return android.Connect(serial, jniLibs)
}

func problemSuffix(d *harness.Outcome) string {
	if len(d.Problems) == 0 {
		return ""
	}
	return ", and the recording cannot be trusted"
}

func printDiff(w io.Writer, d *harness.Outcome, redact bool, limit int) {
	printDiffMore(w, d, redact, limit, "--all lists them")
}

// printDiffMore is printDiff with the words that say how to see the mismatches left out.
func printDiffMore(w io.Writer, d *harness.Outcome, redact bool, limit int, more string) {
	fmt.Fprintln(w, comparisonLine(d.Options, d.KnownEntries))
	if d.UncheckedMessages > 0 {
		fmt.Fprintf(w, "error messages not compared: %s checked by class only (`record --messages` compares the text too)\n", plural(d.UncheckedMessages, "recorded error"))
	}
	for _, n := range d.Notes {
		fmt.Fprintf(w, "Note: %s\n", n)
	}
	for _, p := range d.Problems {
		fmt.Fprintf(w, "Recording problem: %s\n", p)
	}
	if d.Accepted > 0 {
		fmt.Fprintf(w, "%d/%d cases match exactly, %d more accepted as known differences (%s)\n", d.Passed-d.Accepted, d.Total, d.Accepted, core.KnownDiffsFile)
	} else {
		fmt.Fprintf(w, "%d/%d cases match\n", d.Passed, d.Total)
	}
	if k := d.KnownFailures; k != nil {
		if k.Said != "" {
			fmt.Fprintf(w, "known failures: %s\n", k.Said)
		}
		fmt.Fprintf(w, "known failures (%s, %d listed): passing %d, known-failing %d, failing %d of %d cases; a listed case that fails still counts as a difference here\n",
			knownfail.File, k.Listed, d.Passed, k.KnownFailing, k.Failing, d.Total)
		for _, f := range k.Fixed {
			if redact {
				f = f.Redacted()
			}
			fmt.Fprintf(w, "Known failure no longer fails: %s\n", f.Message())
		}
	}
	for _, b := range d.Batches {
		fmt.Fprintln(w, b.Line())
		for i, m := range b.Mismatches {
			if i == limit {
				break
			}
			if redact {
				m = harness.RedactBatchMismatch(m)
			}
			fmt.Fprintf(w, "  %s\n", harness.BatchMismatchLine(m))
		}
	}
	if t := d.Trend; t != nil && t.Stalled {
		shown := make([]string, len(t.Passed))
		for i, p := range t.Passed {
			shown[i] = strconv.Itoa(p)
		}
		fmt.Fprintf(w, "Stalled: the last %d changes to %s gained no matching case (%s of %d). Stop and look at the remaining mismatches with a person, or keep these functions in the original for now.\n",
			harness.StallAfter, core.PortFile, strings.Join(shown, ", "), t.Total)
	}
	for _, e := range d.StaleKnown {
		fmt.Fprintf(w, "Known diff no longer happens, remove it from %s: %s\n", core.KnownDiffsFile, recording.EntryLabel(e))
	}
	if len(d.Missing) > 0 {
		fmt.Fprintf(w, "Missing exports: %s\n", strings.Join(d.Missing, ", "))
	}
	if len(d.Groups) > 0 {
		fmt.Fprintf(w, "%s in %s:\n", plural(len(d.Groups), "distinct difference"), plural(d.Failed, "case"))
		for _, g := range d.Groups {
			if redact && g.Path != nil {
				p := mismatch.RedactPath(*g.Path)
				g.Path = &p
			}
			fmt.Fprintf(w, "  %4d  %s  %s\n", g.Cases, g.ID, g.Label())
		}
	}
	for i, m := range d.Mismatches {
		if i == limit {
			fmt.Fprintf(w, "- ... and %d more (%s)\n", len(d.Mismatches)-limit, more)
			break
		}
		if redact {
			fmt.Fprintf(w, "- %s (case %s)\n", m.Fn, mismatch.Hash(m.Args))
			at := m.At
			at.Context = nil
			if at.Path != nil {
				p := mismatch.RedactPath(*at.Path)
				at.Path = &p
			}
			fmt.Fprintf(w, "  at %s\n", at.Shape())
			continue
		}
		var args []string
		for _, a := range m.Args.Items() {
			args = append(args, a.String())
		}
		fmt.Fprintf(w, "- %s(%s): expected %s, got %s\n", m.Fn, strings.Join(args, ", "), m.Expected, m.Actual)
		fmt.Fprintf(w, "  %s\n", m.At.Describe())
	}
}

func printDiffJSON(w io.Writer, d *harness.Outcome, redact bool, limit int) error {
	var mismatches, groups, stale []jsonv.Value
	for i, m := range d.Mismatches {
		if i == limit {
			break
		}
		if redact {
			mismatches = append(mismatches, mismatch.RedactMismatch(m.Fn, m.Args, m.Expected, m.Actual, m.At))
		} else {
			mismatches = append(mismatches, m.Value())
		}
	}
	for _, g := range d.Groups {
		data, err := json.Marshal(g)
		if err != nil {
			return err
		}
		v, err := jsonv.Parse(data)
		if err != nil {
			return err
		}
		if redact {
			ex := d.Mismatches[g.First]
			members := v.Members()
			for k := range members {
				switch members[k].Key {
				case "example":
					members[k].Value = mismatch.RedactMismatch(ex.Fn, ex.Args, ex.Expected, ex.Actual, ex.At)
				case "path":
					members[k].Value = jsonv.StringValue(mismatch.RedactPath(members[k].Value.Str()))
				}
			}
		}
		groups = append(groups, v)
	}
	for _, e := range d.StaleKnown {
		fn, _ := e.Get("fn")
		reason, _ := e.Get("reason")
		members := []jsonv.Member{{Key: "fn", Value: fn}}
		if when, ok := e.Get("when"); ok {
			members = append(members, jsonv.Member{Key: "when", Value: when})
		} else {
			args, _ := e.Get("args")
			if redact {
				members = append(members, jsonv.Member{Key: "case", Value: jsonv.StringValue(mismatch.Hash(args))})
			} else {
				members = append(members, jsonv.Member{Key: "args", Value: args})
			}
		}
		if !redact {
			members = append(members, jsonv.Member{Key: "reason", Value: reason})
		}
		stale = append(stale, jsonv.ObjectValue(members...))
	}
	missing := make([]jsonv.Value, len(d.Missing))
	for i, n := range d.Missing {
		missing[i] = jsonv.StringValue(n)
	}
	problems := make([]jsonv.Value, len(d.Problems))
	for i, p := range d.Problems {
		problems[i] = jsonv.StringValue(p)
	}
	notes := make([]jsonv.Value, len(d.Notes))
	for i, n := range d.Notes {
		notes[i] = jsonv.StringValue(n)
	}
	tolerance := jsonv.NullValue()
	if d.Options.FloatTolerance != 0 {
		tolerance, _ = jsonv.FloatValue(d.Options.FloatTolerance)
	}
	out := jsonv.ObjectValue(
		jsonv.Member{Key: "schema", Value: jsonv.StringValue(d.Stamp.Schema)},
		jsonv.Member{Key: "at", Value: jsonv.StringValue(d.Stamp.At)},
		jsonv.Member{Key: "port", Value: jsonv.StringValue(d.Stamp.Port)},
		jsonv.Member{Key: "total", Value: jsonv.IntValue(int64(d.Total))},
		jsonv.Member{Key: "passed", Value: jsonv.IntValue(int64(d.Passed))},
		jsonv.Member{Key: "failed", Value: jsonv.IntValue(int64(d.Failed))},
		jsonv.Member{Key: "missing", Value: jsonv.ArrayValue(missing...)},
		jsonv.Member{Key: "mismatches", Value: jsonv.ArrayValue(mismatches...)},
		jsonv.Member{Key: "accepted", Value: jsonv.IntValue(int64(d.Accepted))},
		jsonv.Member{Key: "stale_known", Value: jsonv.ArrayValue(stale...)},
		jsonv.Member{Key: "groups", Value: jsonv.ArrayValue(groups...)},
		jsonv.Member{Key: "legacy_cases", Value: jsonv.IntValue(int64(d.Legacy))},
		jsonv.Member{Key: "untyped_errors", Value: jsonv.IntValue(int64(d.UntypedErrors))},
		jsonv.Member{Key: "notes", Value: jsonv.ArrayValue(notes...)},
		jsonv.Member{Key: "comparison", Value: jsonv.ObjectValue(
			jsonv.Member{Key: "float_tolerance", Value: tolerance},
			jsonv.Member{Key: "ignore_key_order", Value: jsonv.BoolValue(d.Options.IgnoreKeyOrder)},
			jsonv.Member{Key: "messages", Value: jsonv.BoolValue(d.Options.Messages)},
			jsonv.Member{Key: "unchecked_messages", Value: jsonv.IntValue(int64(d.UncheckedMessages))},
		)},
		jsonv.Member{Key: "recording", Value: jsonv.ObjectValue(jsonv.Member{Key: "problems", Value: jsonv.ArrayValue(problems...)})},
	)
	if k := d.KnownFailures; k != nil {
		view := *k
		if redact {
			view.Fixed = nil
			for _, f := range k.Fixed {
				view.Fixed = append(view.Fixed, f.Redacted())
			}
		}
		data, err := json.Marshal(view)
		if err != nil {
			return err
		}
		v, err := jsonv.Parse(data)
		if err != nil {
			return err
		}
		out = jsonv.ObjectValue(append(out.Members(), jsonv.Member{Key: "known_failures", Value: v})...)
	}
	if len(d.Batches) > 0 {
		batches := make([]jsonv.Value, len(d.Batches))
		for i, b := range d.Batches {
			batches[i] = b.Value(redact)
		}
		out = jsonv.ObjectValue(append(out.Members(), jsonv.Member{Key: "batches", Value: jsonv.ArrayValue(batches...)})...)
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, out.Append(nil), "", "  "); err != nil {
		return err
	}
	buf.WriteByte('\n')
	_, err := w.Write(buf.Bytes())
	return err
}

func benchCmd() *cobra.Command {
	var opts core.BenchOptions
	var asJSON bool
	var resolveFrom string
	var compare []string
	var explain, baseline bool
	var sweep, sweepSizes string
	cmd := &cobra.Command{
		Use:   "bench [module]",
		Short: "Time the recorded cases on the original and on the Go port, bridge included",
		Long: `bench times every recorded case on the original and on the Go port, called the way the
original's callers call it, so the crossing is part of the time: per function, whole passes over
its recorded arguments until --min-ms has passed on each side; per class, whole scenarios. A
function whose recorded cases do not all match is timed but left out of the verdict.

With --compare before.json after.json, compares two saved bench --json reports offline without
running either program.

--baseline times the original alone, before there is a port (TS/JS; nothing is built and no bench
result is saved). --batch-sweep <function> times a batched function over batch sizes
(--batch-sizes 1,2,5,10, up to 16; by default 1, 2, 5 and their tens up to the recording): the
original called once per item against the port's batch class, in paired trials, and the smallest
batch size that keeps winning (TS/JS).`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("compare") {
				for _, conflict := range []string{"min-ms", "node-arg", "resolve-from", "explain", "baseline", "batch-sweep", "batch-sizes"} {
					if cmd.Flags().Changed(conflict) {
						return fmt.Errorf("--compare cannot be used with --%s", conflict)
					}
				}
				paths := append(append([]string(nil), compare...), args...)
				if len(paths) != 2 {
					return fmt.Errorf("--compare takes two bench --json files (before.json after.json), got %d", len(paths))
				}
				rows, err := harness.CompareBenchFiles(paths[0], paths[1])
				if err != nil {
					return err
				}
				w := cmd.OutOrStdout()
				if asJSON {
					if rows == nil {
						rows = []harness.BenchComparison{}
					}
					data, err := json.MarshalIndent(rows, "", "  ")
					if err != nil {
						return err
					}
					_, err = fmt.Fprintf(w, "%s\n", data)
					return err
				}
				for _, r := range rows {
					fmt.Fprintln(w, r.Line())
				}
				return nil
			}
			dir := moduleArg(args)
			ctx, err := withResolveFrom(cmd.Context(), resolveFrom)
			if err != nil {
				return err
			}
			if baseline {
				return benchBaseline(cmd, ctx, dir, opts, asJSON)
			}
			if sweep != "" {
				return benchSweep(cmd, ctx, dir, sweep, sweepSizes, opts, asJSON)
			}
			rows, err := harness.Bench(ctx, dir, opts)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			var lang core.Lang
			if m, err := core.ReadManifest(dir); err == nil {
				lang = m.Language
			}
			if asJSON {
				if rows == nil {
					rows = []core.BenchRow{}
				}
				var out any = rows
				if explain {
					// An object only when asked: the plain output stays the array of rows.
					out = struct {
						Rows    []core.BenchRow `json:"rows"`
						Explain []string        `json:"explain"`
					}{rows, append([]string{}, harness.ExplainLines(rows, lang)...)}
				}
				data, err := json.MarshalIndent(out, "", "  ")
				if err != nil {
					return err
				}
				_, err = fmt.Fprintf(w, "%s\n", data)
				return err
			}
			fmt.Fprintf(w, "%-24s %6s %12s %12s %12s\n", "function", "cases", "orig ns/call", "Go ns/call", "speedup")
			for _, r := range rows {
				mark := ""
				if r.Failing {
					mark = "  cases do not match"
				}
				fmt.Fprintf(w, "%-24s %6d %12.0f %12.0f %12s%s\n", r.Fn, r.Cases, r.OriginalNs, r.GoNs, harness.SpeedPhrase(r.Speedup), mark)
			}
			for _, line := range harness.BenchSummary(rows, harness.VerdictOf(rows, lang)) {
				fmt.Fprintln(w, line)
			}
			if explain {
				fmt.Fprintln(w)
				for _, line := range harness.ExplainLines(rows, lang) {
					fmt.Fprintln(w, line)
				}
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.IntVar(&opts.MinMs, "min-ms", 200, "minimum measured time per function and side, in milliseconds")
	f.BoolVar(&asJSON, "json", false, "print the rows as JSON")
	f.StringArrayVar(&opts.NodeArgs, "node-arg", nil, "an extra argument for node, e.g. --node-arg=--import=tsx (repeatable)")
	f.BoolVar(&explain, "explain", false, "say per function what the numbers allow to conclude and what to do about it")
	f.BoolVar(&baseline, "baseline", false, "time the original alone, before there is a port (TS/JS; nothing is built)")
	f.StringVar(&sweep, "batch-sweep", "", "time this batched function over batch sizes and find the smallest batch that keeps beating the original's loop (TS/JS)")
	f.StringVar(&sweepSizes, "batch-sizes", "", "up to 16 comma-separated sizes for --batch-sweep, e.g. 1,2,5,10 (default: 1, 2, 5 and their tens up to the recording)")
	cmd.MarkFlagsMutuallyExclusive("baseline", "explain")
	cmd.MarkFlagsMutuallyExclusive("baseline", "batch-sweep")
	cmd.MarkFlagsMutuallyExclusive("batch-sweep", "explain")
	f.StringArrayVar(&compare, "compare", nil, "compare two saved bench --json reports without running either program (--compare before.json after.json)")
	resolveFromFlag(f, &resolveFrom)
	return cmd
}

// resolveFromFlag is `--resolve-from` of record, bench and fuzz (rust-anything's flag of the
// same name).
func resolveFromFlag(f *pflag.FlagSet, dir *string) {
	f.StringVar(dir, "resolve-from", "", "TS/JS: resolve npm packages the original imports from this folder's node_modules when its own tree has none installed")
}

// withResolveFrom is ctx with --resolve-from applied, when it was given.
func withResolveFrom(ctx context.Context, dir string) (context.Context, error) {
	if dir == "" {
		return ctx, nil
	}
	return harness.ResolveFrom(ctx, dir)
}

// benchBaseline is `bench --baseline`.
func benchBaseline(cmd *cobra.Command, ctx context.Context, dir string, opts core.BenchOptions, asJSON bool) error {
	rows, err := harness.Baseline(ctx, dir, opts)
	if err != nil {
		return err
	}
	w := cmd.OutOrStdout()
	if asJSON {
		if rows == nil {
			rows = []harness.BaselineRow{}
		}
		data, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s\n", data)
		return err
	}
	for _, line := range harness.BaselineLines(rows, dir) {
		fmt.Fprintln(w, line)
	}
	return nil
}

// benchSweep is `bench --batch-sweep`.
func benchSweep(cmd *cobra.Command, ctx context.Context, dir, function, sizes string, opts core.BenchOptions, asJSON bool) error {
	res, err := harness.BatchSweep(ctx, dir, function, sizes, opts)
	if err != nil {
		return err
	}
	w := cmd.OutOrStdout()
	if asJSON {
		data, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s\n", data)
		return err
	}
	for _, line := range harness.SweepLines(res) {
		fmt.Fprintln(w, line)
	}
	return nil
}
