package cli

import (
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/hotpath"
	"github.com/boracomet/go-anything/internal/profile"

	// The source languages `profile` reads exports through. Each registers its plugin from init.
	_ "github.com/boracomet/go-anything/internal/languages"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newProfileCmd()) })
}

func newProfileCmd() *cobra.Command {
	var (
		asJSON      bool
		language    string
		pprofPath   string
		stripPrefix string
		inPort      bool
	)
	cmd := &cobra.Command{
		Use:   "profile <root> (-- <workload> | --pprof <file> | --hotpath)",
		Short: "0. Run a real workload under the language's profiler (or import a pprof CPU profile) and say what to port",
		Long: `Runs the workload under the language's own profiler (node's CPU profiler for TS/JS, cProfile
for Python, a call tracer for Ruby) and says what to port: hot functions by inclusive time with the callers that spend
it, loops to batch, functions already compiled (numba, Cython, JAX) where a port gains little,
and time spent waiting (child processes; in Python sleeps, sockets, locks, queues, thread joins),
which porting does not shorten. It says how long the run was and warns when it is short; a
function under 5% of the run, or any function of a run under 100 ms, is not advised as "port it".

  go-anything profile <repo> -- node bench.mjs
  go-anything profile <repo> -- python3 bench.py
  go-anything profile <repo> -- ruby bench.rb
  go-anything profile <repo> --pprof cpu.pb.gz --strip-prefix /app
  go-anything profile go/slug-go --hotpath

With --pprof, import a local symbolized CPU profile exported by Pyroscope or Go (protobuf,
optionally gzip; use - for stdin) instead of running a workload.

With --hotpath, <root> is a finished port module, and the profile is of the functions inside the
port: the recorded cases run through a private copy of it, without the bridge, under Go's own
CPU and memory profilers. Use it to find what to make faster in a port that already passes. It
gives shares of the port's time, not a comparison with the original.

Any other language stops with the profiler to use instead. The workload's own output goes to
stderr, so --json stays clean on stdout.`,
		Args: func(cmd *cobra.Command, args []string) error {
			at := cmd.ArgsLenAtDash()
			if at < 0 {
				at = len(args)
			}
			if at != 1 {
				if inPort {
					return fmt.Errorf("`profile --hotpath` takes one port module, e.g. `go-anything profile go/slug-go --hotpath`")
				}
				return fmt.Errorf("`profile` takes the repository folder, then `--pprof <file>` or the workload after `--`, " +
					"e.g. `go-anything profile . -- node bench.mjs`")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if language != "" && !validLang(language) {
				return fmt.Errorf("invalid value %q for '--lang <LANG>' (supported: ts, python, ruby)", language)
			}
			var command []string
			hasDash := cmd.ArgsLenAtDash() >= 0
			if hasDash {
				command = args[cmd.ArgsLenAtDash():]
			}
			if inPort {
				if hasDash || pprofPath != "" || stripPrefix != "" || language != "" {
					return fmt.Errorf("`--hotpath` profiles a finished port on its recorded cases: it takes no workload, `--pprof`, `--strip-prefix` or `--lang`")
				}
				ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
				defer stop()
				report, err := hotpath.Run(ctx, args[0])
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(cmd.OutOrStdout(), report)
				}
				_, err = fmt.Fprint(cmd.OutOrStdout(), report.Markdown())
				return err
			}
			if pprofPath != "" {
				if hasDash || len(command) > 0 {
					return fmt.Errorf("`--pprof` cannot be combined with a workload command")
				}
				report, err := profile.ImportPprof(args[0], pprofPath, core.Lang(language), stripPrefix, cmd.InOrStdin())
				if err != nil {
					return err
				}
				return writeProfile(cmd.OutOrStdout(), report, asJSON)
			}
			if stripPrefix != "" {
				return fmt.Errorf("`--strip-prefix` requires `--pprof`")
			}
			if len(command) == 0 {
				return fmt.Errorf("give `--pprof <file>` or the workload to run after `--`, e.g. `%s profile . -- node bench.mjs`", core.Name)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			report, err := profile.Profile(ctx, args[0], command, core.Lang(language))
			if err != nil {
				return err
			}
			return writeProfile(cmd.OutOrStdout(), report, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the machine-readable report (schema `"+profile.Schema+"`) instead of Markdown")
	cmd.Flags().StringVar(&language, "lang", "", "Source language: ts, python or ruby for live profiling (any supported language with --pprof); detected when omitted")
	cmd.Flags().StringVar(&pprofPath, "pprof", "", "Import a symbolized pprof CPU profile from Pyroscope or Go (protobuf, optionally gzip). Use - for stdin")
	cmd.Flags().BoolVar(&inPort, "hotpath", false, "Profile the functions inside the finished port module given as <root>, on its recorded cases and without the bridge")
	cmd.Flags().StringVar(&stripPrefix, "strip-prefix", "", "Map a profile source directory such as /app to this repository root (only with --pprof)")
	return cmd
}

func writeProfile(w io.Writer, r *profile.Report, asJSON bool) error {
	if asJSON {
		data, err := r.JSON()
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	_, err := fmt.Fprintln(w, r.Markdown())
	return err
}
