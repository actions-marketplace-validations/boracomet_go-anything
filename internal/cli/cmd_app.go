package cli

import (
	"errors"
	"fmt"
	fx "github.com/boracomet/go-anything/internal/effects"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/app"
	// Servers (`app record --http`) register themselves with internal/app.
	_ "github.com/boracomet/go-anything/internal/apphttp"
	"github.com/boracomet/go-anything/internal/core"
)

func init() {
	Register(func(root *cobra.Command) {
		cmd := &cobra.Command{
			Use:   "app",
			Short: "Whole apps: record what the original does from the outside, and replay it against any build",
		}
		cmd.AddCommand(appRecordCmd(), appReplayCmd())
		root.AddCommand(cmd)
	})
}

// counted is `1 case` or `3 cases`.
func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// repoAndRun splits `[repo] [-- command...]`.
func repoAndRun(cmd *cobra.Command, args []string) (string, []string, error) {
	dash := cmd.ArgsLenAtDash()
	before, after := args, []string(nil)
	if dash >= 0 {
		before, after = args[:dash], args[dash:]
	}
	if len(before) > 1 {
		return "", nil, fmt.Errorf("one repository at most, then `--` and the command: got %s", strings.Join(before, " "))
	}
	repo := "."
	if len(before) == 1 {
		repo = before[0]
	}
	return repo, after, nil
}

func appRecordCmd() *cobra.Command {
	var (
		inputs, name, ready, dbReset, dbDump     string
		normalize, serverArgs, fresh, floatFiles []string
		effects, effectEnv, effectResponse       []string
		traps, noTraps, httpFlag, noHTTP, noArgs bool
		noFresh, noDumped                        bool
		dumped                                   []string
		allowLarge, sandbox, asJSON              bool
		timeout                                  uint64
		port                                     int
		pace, readyTimeout                       uint64
		tolerance                                float64
		stderrMode, errorBodies                  string
	)
	cmd := &cobra.Command{
		Use:   "record [repo] -- <command that runs the original>",
		Short: "Run the original CLI or server on cases (its own examples, --inputs, semantic traps), twice each, and store them in <repo>/go/app-cases/: trycmd files for a CLI, HTTP cases in `http/` for a server",
		Long: `app record runs the original CLI or server on the examples in its own docs (` + "`$ tool ...`" + `
lines in its Markdown and shell files), the --inputs JSONL lines and the semantic traps, twice each, and
stores what each run did as trycmd files in <repo>/go/app-cases/: the exit code, stdout,
stderr, the files it wrote and removed. With --http the original is a server and the cases are
requests, stored as HTTP cases in ` + "`http/`" + `: status, headers and body. What differs between
the two runs becomes a ` + "`[..]`" + ` wildcard (or ` + "`...`" + ` for a different number of lines);
--normalize names what changes on purpose.
` + "`" + core.Name + ` app record . -- python3 cli.py` + "`",
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, run, err := repoAndRun(cmd, args)
			if err != nil {
				return err
			}
			f := cmd.Flags()
			opts := app.RecordOptions{Repo: repo, Run: run, Inputs: inputs, Normalize: normalize, Name: name, Traps: traps && !noTraps, AllowLarge: allowLarge}
			if f.Changed("timeout") {
				opts.TimeoutSecs = &timeout
			}
			switch {
			case httpFlag:
				opts.HTTP = new(bool)
				*opts.HTTP = true
			case noHTTP:
				opts.HTTP = new(bool)
			}
			if f.Changed("port") {
				opts.Port = &port
			}
			if f.Changed("pace") {
				opts.PaceMS = &pace
			}
			if f.Changed("ready-timeout") {
				opts.ReadySecs = &readyTimeout
			}
			opts.ReadyReq = ready
			opts.NoArgs = noArgs
			if len(serverArgs) > 0 {
				opts.ServerArgs = serverArgs
			}
			opts.ServerOnly = f.Changed("port") || len(serverArgs) > 0 || f.Changed("pace") || f.Changed("ready-timeout") || ready != ""
			switch {
			case noFresh:
				opts.Fresh = []string{}
			case len(fresh) > 0:
				opts.Fresh = fresh
			}
			if f.Changed("float-tolerance") {
				opts.Tolerance = &tolerance
			}
			opts.FloatFiles = floatFiles
			if opts.Effects, err = fx.FromArgs(effects, effectEnv, effectResponse, repo, dbReset, dbDump); err != nil {
				return err
			}
			if noDumped || len(dumped) > 0 {
				paths, err := app.ParseDumped(dumped)
				if err != nil {
					return err
				}
				opts.Effects = fx.WithDumped(opts.Effects, paths)
			}
			opts.Sandbox = sandbox
			if f.Changed("stderr") {
				opts.Stderr = &stderrMode
			}
			if f.Changed("error-bodies") {
				opts.ErrorBodies = &errorBodies
			}
			out, err := app.Record(opts)
			if err != nil {
				return err
			}
			if n := len(out.SkippedExamples); n > 0 {
				it, they := "it", "s"
				if n == 1 {
					they = ""
				} else {
					it = "they"
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "skipped %d curl example%s the recorder cannot read (an option it does not know, or a shell operator), so nothing checks what %s show: %s\n",
					n, they, it, strings.Join(out.SkippedExamples, "  |  "))
			}
			w := cmd.OutOrStdout()
			if asJSON {
				return printJSON(w, out)
			}
			parts := fmt.Sprintf("%d from examples, %d from inputs", out.Examples, out.Inputs)
			if len(out.DuplicateInputs) > 0 {
				parts += fmt.Sprintf(", %s skipped", counted(len(out.DuplicateInputs), "duplicate input"))
			}
			if out.NoArgs > 0 {
				parts += fmt.Sprintf(", %s with no arguments", counted(out.NoArgs, "run"))
			}
			head := fmt.Sprintf("Recorded %s in %s (%s, %s", counted(out.Cases, "case"), out.Dir, parts, counted(out.Traps, "trap"))
			if out.TrapsDropped > 0 {
				head += fmt.Sprintf(", %s dropped", counted(out.TrapsDropped, "trap"))
			}
			fmt.Fprintln(w, head+")")
			for _, line := range out.Saved {
				fmt.Fprintln(w, line)
			}
			for _, d := range out.Dumped {
				for _, line := range d.Lines() {
					fmt.Fprintln(w, line)
				}
			}
			if len(out.DuplicateInputs) > 0 {
				fmt.Fprintf(w, "Duplicate inputs (the same arguments, stdin, environment and files as the case in parentheses; not recorded again): %s\n", strings.Join(out.DuplicateInputs, ", "))
			}
			if out.PersonalData != nil {
				fmt.Fprintf(w, "Warning: %s.\n", out.PersonalData.Warning)
			}
			if out.SameFailure != "" {
				fmt.Fprintf(w, "Warning: every case failed with the same exit code and the same error, which ends `%s`: the original may never have run. Check the command (a missing module, a wrong path) before porting against this recording.\n", out.SameFailure)
			}
			for _, k := range []struct {
				kind app.NoiseKind
				what string
			}{
				{app.NoiseLines, "Lines (a different number of lines between two runs; now `...`, which matches anything: check these first)"},
				{app.NoiseOrder, "Order (the same lines in another order between two runs; replay compares them in any order)"},
				{app.NoiseValues, "Values (parts of lines differed between two runs; now `[..]` wildcards)"},
			} {
				var hits []string
				for _, n := range out.Noise {
					if n.Kind == k.kind {
						hits = append(hits, fmt.Sprintf("%s (%s)", n.Case, n.Field))
					}
				}
				if len(hits) > 0 {
					fmt.Fprintf(w, "Noise, %s: %s\n", k.what, strings.Join(hits, ", "))
				}
			}
			if len(out.Unstable) > 0 {
				fmt.Fprintf(w, "Unstable (exit code or files differed between runs; check them): %s\n", strings.Join(out.Unstable, ", "))
			}
			if len(out.TimedOut) > 0 {
				fmt.Fprintf(w, "Timed out, not recorded: %s\n", strings.Join(out.TimedOut, ", "))
			}
			if len(out.Stale) > 0 {
				fmt.Fprintf(w, "Removed, recorded before but not now: %s\n", strings.Join(out.Stale, ", "))
			}
			if len(out.Kept) > 0 {
				fmt.Fprintf(w, "Kept, not from a recording (written by hand, or recorded before %s listed its cases; delete them if they no longer apply): %s\n", core.Name, strings.Join(out.Kept, ", "))
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&inputs, "inputs", "", `extra cases: JSONL of {"name", "args": [...], "stdin", "env": {...}, "files": {path: text}, "remove": [paths]}; "remove" deletes paths from the --fresh copy before the case runs`)
	f.StringArrayVar(&normalize, "normalize", nil, "normalizer: timestamps, uuids, key-order, or name=regex for your own; repeatable; saved with the cases")
	f.StringVar(&name, "name", "", "the name the app is invoked by in its docs (found from the command and manifests when omitted)")
	f.BoolVar(&traps, "traps", true, "add the semantic-trap cases (non-ASCII, negative division, overflow, float extremes, map order)")
	f.BoolVar(&noTraps, "no-traps", false, "leave out the semantic-trap cases")
	f.Uint64Var(&timeout, "timeout", 0, "seconds before a run is killed (default 30)")
	f.BoolVar(&httpFlag, "http", false, "the app is a server: the command starts it, taking its port from PORT or {port}")
	f.BoolVar(&noHTTP, "no-http", false, "drop a saved server recording and record as a CLI again")
	f.IntVar(&port, "port", 0, "a port the server always listens on (implies --http); 0 removes a saved port")
	f.StringArrayVar(&serverArgs, "arg", nil, "an argument every server start gets after its command (implies --http); repeatable")
	f.BoolVar(&noArgs, "no-args", false, "clear the saved --arg server arguments")
	f.StringArrayVar(&fresh, "fresh", nil, "a file or folder of the repository the app reads or writes, snapshotted into files/ and copied into a fresh working directory before every case; repeatable; saved with the cases")
	f.BoolVar(&noFresh, "no-fresh", false, "clear the saved --fresh paths and remove the saved snapshot")
	f.Uint64Var(&pace, "pace", 0, "servers: milliseconds to wait after each response (implies --http)")
	f.Uint64Var(&readyTimeout, "ready-timeout", 0, "servers: seconds to wait for the server to accept connections (implies --http)")
	f.StringVar(&ready, "ready", "", "servers: a request that says the server is ready once it answers 2xx, e.g. `GET /health` (implies --http)")
	f.Float64Var(&tolerance, "float-tolerance", 0, "numbers in the output match when they differ by at most this times the larger magnitude, e.g. 1e-9; saved with the cases; 0 removes it")
	f.BoolVar(&allowLarge, "allow-large-tolerance", false, "allow a --float-tolerance above 1e-6, which forgives differences that are not rounding")
	f.StringArrayVar(&floatFiles, "float-file", nil, "a written file of raw floats, compared value by value within --float-tolerance: PATH=f32le or PATH=f64le; repeatable; saved with the cases")
	f.StringArrayVar(&effects, "effects", nil, "record what leaves the process too, per case: http (a local HTTP sink set as the proxy), smtp (a local mail server at SMTP_HOST/SMTP_PORT), smtp-raw (mail as raw DATA); comma-separated or repeated; saved with the cases")
	f.StringArrayVar(&effectEnv, "effect-env", nil, "point one of the app's own settings at a sink: VAR=http-url, VAR=smtp-host, VAR=smtp-port or VAR=smtp-url; repeatable")
	f.StringArrayVar(&effectResponse, "effect-response", nil, "make the HTTP sink answer matching requests: 'METHOD /path=STATUS [BODY|@FILE]', `*` a wildcard; repeatable, replaces the saved rules")
	f.StringVar(&dbReset, "db-reset", "", "a shell command that puts the database in a known state before each case (each server start), run where the case runs")
	f.StringVar(&dbDump, "db-dump", "", "a shell command that prints the database's state after each case (each request, for servers), recorded with the effects, e.g. \"sqlite3 app.db .dump\"")
	f.StringArrayVar(&dumped, "dumped", nil, "CLIs: a SQLite file the cases write (data/app.db, relative to the folder the case runs in), compared by what --db-dump prints instead of byte for byte, since another SQLite version writes another header for the same rows; needs --db-dump, and is refused when that does not show what the cases changed in the file; repeatable; saved with the cases")
	f.BoolVar(&noDumped, "no-dumped", false, "clear the saved --dumped files, so they are compared byte for byte again")
	f.BoolVar(&sandbox, "sandbox", false, "run the original with no network, the repository read-only and a CPU limit and, on Linux only, a memory limit, as `record --sandbox` does; on macOS loopback stays open for --http and the effect sinks, on Linux they do not combine with it")
	f.StringVar(&stderrMode, "stderr", "", "CLIs: how standard error is compared when a case fails with the exit code the original failed with: `exact` (the default) byte for byte, `status-only` only that the build prints some error text where the original did (and none where it did not); saved with the cases")
	f.StringVar(&errorBodies, "error-bodies", "", "servers: how the body of an answer with status 400 or above is compared when the build answers with the same status: `exact` (the default) byte for byte, `status-only` only that there is a body where the original sent one; saved with the cases")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable outcome as JSON")
	cmd.MarkFlagsMutuallyExclusive("http", "no-http")
	cmd.MarkFlagsMutuallyExclusive("traps", "no-traps")
	cmd.MarkFlagsMutuallyExclusive("fresh", "no-fresh")
	cmd.MarkFlagsMutuallyExclusive("arg", "no-args")
	cmd.MarkFlagsMutuallyExclusive("dumped", "no-dumped")
	return cmd
}

func appReplayCmd() *cobra.Command {
	var (
		build, caseName string
		timeout         uint64
		port            int
		redact, asJSON  bool
		httpFlag        bool
	)
	cmd := &cobra.Command{
		Use:   "replay [repo] [-- command that starts the build]",
		Short: "Run a build against <repo>/go/app-cases/, print passed/total, write a report with a diff per failing case; exits 1 on any mismatch",
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, command, err := repoAndRun(cmd, args)
			if err != nil {
				return err
			}
			if build != "" && len(command) > 0 {
				return errors.New("give the build once: --build or `-- <command>`, not both")
			}
			opts := app.ReplayOptions{Repo: repo, Build: build, Command: command, Port: port, Case: caseName, HTTP: httpFlag}
			if cmd.Flags().Changed("timeout") {
				opts.TimeoutSecs = &timeout
			}
			out, err := app.Replay(opts)
			if err != nil {
				return err
			}
			if redact {
				if err := app.Redacted(out); err != nil {
					return err
				}
			}
			w := cmd.OutOrStdout()
			for _, note := range out.Notes {
				fmt.Fprintln(cmd.ErrOrStderr(), note)
			}
			if asJSON {
				if err := printJSON(w, out); err != nil {
					return err
				}
			} else {
				sayReplay(w, out)
			}
			if len(out.Failures) > 0 {
				return Verdict("%d of %d cases differ", len(out.Failures), out.Total)
			}
			if saved := app.SavePassingBuild(opts, out); saved != "" {
				fmt.Fprintf(cmd.ErrOrStderr(), "Saved this build for `%s gate` without --build: %s\n", core.Name, saved)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&build, "build", "", "command line of the build to test (the original, the front door, the final binary); the original when omitted")
	f.Uint64Var(&timeout, "timeout", 0, "seconds before a run is killed (default: the one saved by app record, 30 unless it was changed)")
	f.IntVar(&port, "port", 0, "servers: the port the build always listens on; otherwise it gets a free one through PORT and {port}")
	f.BoolVar(&httpFlag, "http", false, "the recording must be a server's (`app record --http`): the build is started once and sent every request")
	f.StringVar(&caseName, "case", "", "replay only this case, by the name the report gives it")
	f.BoolVar(&redact, "redact", false, "write the report and print mismatches as shapes only (no outputs or arguments)")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

func sayReplay(w io.Writer, out *app.ReplayOutcome) {
	fmt.Fprintf(w, "%d/%d cases passed\n", out.Passed, out.Total)
	if out.Selection != nil {
		fmt.Fprintf(w, "%s (--case).\n", out.Selection)
	}
	if out.Fallback != nil {
		fmt.Fprintf(w, "Fallback rate: %.1f%% (%d/%d)\n", out.Fallback.Rate*100, out.Fallback.Cases, out.Fallback.Total)
		if routes := out.Fallback.Routes; len(routes) > 0 && out.Fallback.Cases > 0 {
			ported := 0
			for _, r := range routes {
				if r.FellBack == 0 {
					ported++
				}
			}
			fmt.Fprintf(w, "Routes answered in Go: %d/%d; still falling back:\n", ported, len(routes))
			for _, r := range routes {
				if r.FellBack > 0 {
					fmt.Fprintf(w, "  %s  %d/%d cases\n", r.Route, r.FellBack, r.Cases)
				}
			}
		}
	}
	if line := app.DumpedReplayLine(out.Dumped); line != "" {
		fmt.Fprintln(w, line)
	}
	if len(out.Groups) > 0 {
		fmt.Fprintf(w, "%s in %s:\n", counted(len(out.Groups), "distinct difference"), counted(len(out.Failures), "case"))
		for _, g := range out.Groups {
			fmt.Fprintf(w, "  %4d  %s  %s\n", g.Cases, g.ID, g.Label())
		}
	}
	for i, f := range out.Failures {
		if i == 20 {
			fmt.Fprintf(w, "- ... and %d more\n", len(out.Failures)-20)
			break
		}
		var fields []string
		for _, p := range f.Problems {
			if p.At != nil {
				label := p.At.Channel
				if p.At.Path != nil {
					label += " " + *p.At.Path
				}
				fields = append(fields, label+" ("+p.At.Kind+")")
			} else {
				fields = append(fields, p.Field)
			}
		}
		fmt.Fprintf(w, "- %s: %s\n", f.Case, strings.Join(fields, ", "))
	}
	fmt.Fprintf(w, "Report: %s\n", out.Report)
}
