package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/cases"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newCasesCmd()) })
}

func newCasesCmd() *cobra.Command {
	var stats, minimize, write, asJSON bool
	cmd := &cobra.Command{
		Use:   "cases [module]",
		Short: "What the recording holds: cases per function, how many threw, and what they threw",
		Long: `Reads cases.jsonl of a port module (default: the current folder) and prints, per function or
class, its cases, how many threw, the errors thrown most (first line, cut at 120 characters) and
where the cases came from when the recording says so. It prints kinds and counts, never the
argument or result values. Read-only, except --minimize --write.

  --stats     also the kinds of each argument and result, error classes and codec markers
  --minimize  list the cases that repeat an earlier one exactly; with --write, drop them from
              cases.jsonl and refresh the hash in recorded-from.json so diff and gate still trust it`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			if minimize && stats {
				return fmt.Errorf("--stats and --minimize cannot be used together")
			}
			if write && !minimize {
				return fmt.Errorf("--write needs --minimize")
			}
			out := cmd.OutOrStdout()
			if minimize {
				m, err := cases.Minimize(dir, write)
				if err != nil {
					return err
				}
				if asJSON {
					return printJSON(out, m)
				}
				_, err = fmt.Fprint(out, cases.MinimizeText(m))
				return err
			}
			cs, err := cases.Read(dir)
			if err != nil {
				return err
			}
			r := cases.Build(cs, stats)
			if asJSON {
				return printJSON(out, r)
			}
			noun := "cases"
			if r.Cases == 1 {
				noun = "case"
			}
			fmt.Fprintf(out, "%d %s in %s\n", r.Cases, noun, dir)
			lines := cases.SummaryLines(r.Functions)
			if stats {
				lines = cases.StatsLines(r.Stats)
			}
			fmt.Fprintln(out, strings.Join(lines, "\n"))
			for _, w := range r.Warnings {
				fmt.Fprintf(out, "Warning: %s.\n", w)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&stats, "stats", false, "Also count the kinds of each argument and result, error classes and codec markers")
	f.BoolVar(&minimize, "minimize", false, "List the cases that repeat an earlier one exactly")
	f.BoolVar(&write, "write", false, "With --minimize: drop those cases from cases.jsonl")
	f.BoolVar(&asJSON, "json", false, "Print the machine-readable report")
	return cmd
}
