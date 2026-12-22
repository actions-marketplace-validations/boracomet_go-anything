package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/loop"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(goCmd()) })
}

func goCmd() *cobra.Command {
	var (
		rootFlag, agent, function, language string
		count, rounds, minCases             int
		asJSON, stopOnRepeat                bool
	)
	cmd := &cobra.Command{
		Use:   "go [root] -- <workload>",
		Short: "The hot-path loop in one command: profile, bridge the top portable function, record, port with an agent, check, switch on",
		Long: `go profiles the workload, picks the outermost portable hot function, bridges it into
go/<function>-go, records generated cases plus the calls the workload makes, writes TASK.md and
hands the port to --agent (claude, codex, or any command that reads the prompt on stdin), then
builds, diffs, gates and benches it, and switches it on with enable only when every case
matches, gate passes and the port is not slower as its callers call it.

Without --agent it writes TASK.md and stops: port port/port.go as it says and run the same
command again; every finished step is kept.

With --agent claude or --agent codex, the tokens each turn took are kept in go/agent-runs.jsonl,
next to the audit log: counts and model names, never the prompt or the answer.

  go-anything go . --agent claude -- python3 app.py
  go-anything go . -- node bench.mjs
  go-anything go . -- ruby bench.rb`,
		Args: func(cmd *cobra.Command, args []string) error {
			at := cmd.ArgsLenAtDash()
			if at < 0 {
				return fmt.Errorf("give the workload to run after `--`, e.g. `%s go . -- python3 app.py`", core.Name)
			}
			if at > 1 {
				return fmt.Errorf("`go` takes the repository folder, then the workload after `--`")
			}
			if at == 1 && rootFlag != "" {
				return errors.New("the argument '[root]' cannot be used with '--root <ROOT>'")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if language != "" && !validLang(language) {
				return fmt.Errorf("invalid value %q for '--lang <LANG>' (supported: ts, python, ruby)", language)
			}
			at := cmd.ArgsLenAtDash()
			root := rootFlag
			if at == 1 {
				root = args[0]
			}
			if root == "" {
				root = "."
			}
			command := args[at:]
			if len(command) == 0 {
				return fmt.Errorf("give the workload to run after `--`, e.g. `%s go . -- python3 app.py`", core.Name)
			}
			opts := loop.Options{
				Root: root, Command: command, Lang: core.Lang(language), Agent: strings.TrimSpace(agent),
				Function: function, Count: count, MinCases: minCases, StopOnRepeat: stopOnRepeat, Progress: cmd.ErrOrStderr(), Version: Version,
			}
			if cmd.Flags().Changed("rounds") {
				opts.Rounds = &rounds
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			out, err := loop.Run(ctx, opts)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				data, err := json.MarshalIndent(out, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(w, string(data))
			} else {
				for _, p := range out.FailedChecks {
					fmt.Fprintf(w, "%s\n\n", p)
				}
				fmt.Fprintln(w, out.Next)
			}
			if out.Stage.Verdict() {
				return Verdict("go stopped at %s", out.Stage)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&rootFlag, "root", "", "the repository root (the same as the [root] argument)")
	f.StringVar(&agent, "agent", "", "claude, codex, or any command that reads a prompt on stdin; without it, go writes the port module's TASK.md and stops")
	f.StringVar(&function, "function", "", "port this function instead of the profile's pick")
	f.StringVar(&language, "lang", "", "source language: ts, python or ruby; detected from the repository when omitted. Any other language stops with the profiler to use")
	f.IntVar(&count, "count", 200, "generated cases per function, on top of the calls the workload makes")
	f.IntVar(&rounds, "rounds", loop.DefaultRounds, "agent turns: the port, then one more per failing diff or gate")
	f.BoolVar(&stopOnRepeat, "stop-on-repeat", false, "with --agent, stop at two consecutive complete failed comparisons with identical mismatches, port source and built library; the stage stays mismatch and the unit stays off")
	f.IntVar(&minCases, "min-cases", loop.DefaultMinCases, "recorded cases that did not throw in the original, at least, before the port goes to an agent or is switched on; lower it for a function with few possible inputs")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable outcome as JSON")
	return cmd
}
