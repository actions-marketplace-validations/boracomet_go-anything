package cli

import (
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/shadow"
)

func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newEnableCmd(), newDisableCmd(), newShadowCmd())
	})
}

func runs(n int) string {
	if n == 1 {
		return "runs"
	}
	return "run"
}

func newEnableCmd() *cobra.Command {
	var (
		only           []string
		partial, force bool
		asJSON         bool
	)
	cmd := &cobra.Command{
		Use:   "enable <module>",
		Short: "6. Switch a ported unit on for every caller, with one removable block",
		Long: `Puts one marked block in each original source file of the unit (Python or TS/JS). The
block loads the built Go module and rebinds the ported functions, so every caller gets Go and no
import changes. It names the module by a path relative to the file, so it holds no path of your
machine, and it falls back to the original when the module does not load (with
` + core.EnvMode + `=new that is an error instead).

enable builds and diffs first and refuses while a recorded case differs; --partial switches on
the functions whose cases all match, --only the ones you name, and --force goes past a failing
check and says so in the output and in go/audit.jsonl ("forced": true, with the diff it skipped).
It also refuses when the last gate of exactly this port found a wrong answer (behavior, batch,
canary or held-out): fix the port and run gate again. A gate of an older version of the port does
not count.

` + core.EnvUnitPrefix + `<NAME>=original (NAME is the module name without -go, upper case) or
` + core.EnvMode + `=old runs the original for one run. record, diff and gate set the first for
the original's side, so an enabled unit is still measured against the original.
` + "`" + core.Name + " disable` removes exactly what enable added.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			enable.Version = Version
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			on, err := enable.Run(ctx, args[0], enable.RunOptions{Only: only, Partial: partial, Force: force})
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				return printJSON(w, on)
			}
			if m, err := core.ReadManifest(args[0]); err == nil {
				fmt.Fprintln(w, enable.ComparisonLine(m))
			}
			for _, n := range on.Notes {
				fmt.Fprintf(w, "note: %s\n", n)
			}
			if len(on.Files) == 0 {
				// As `disable` says for a unit that was not on: nothing was written.
				fmt.Fprintf(w, "%s was already on; nothing changed\n", on.Module)
			} else {
				fmt.Fprintf(w, "On: %s %s in Go\n", strings.Join(on.Functions, ", "), runs(len(on.Functions)))
			}
			for _, f := range on.Files {
				fmt.Fprintf(w, "  %s\n", f)
			}
			for _, s := range on.Skipped {
				fmt.Fprintf(w, "- %s\n", s)
			}
			fmt.Fprintf(w, "%s=original (or %s=old) runs the original for one run; `%s disable %s` removes the block.\n",
				on.Switch, core.EnvMode, core.Name, args[0])
			return nil
		},
	}
	f := cmd.Flags()
	f.StringSliceVar(&only, "only", nil, "switch on only these functions (each must match every recorded case)")
	f.BoolVar(&partial, "partial", false, "switch on every function whose recorded cases all match, keep the rest in the original")
	f.BoolVar(&force, "force", false, "go past a failing check (recorded in the output and the audit log)")
	f.BoolVar(&asJSON, "json", false, "print what was switched as JSON")
	return cmd
}

func newDisableCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "disable <module>",
		Short: "Switch a unit off: remove exactly what enable added",
		Long: `Removes the block enable put in each original file of the unit, so the files are byte for
byte what they were, and appends a line to go/audit.jsonl.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			enable.Version = Version
			off, err := enable.DisableAndLog(args[0])
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			switch {
			case asJSON:
				return printJSON(w, off)
			case len(off.Files) == 0:
				fmt.Fprintf(w, "%s was not on; nothing changed\n", off.Module)
			default:
				fmt.Fprintf(w, "Off: %s %s in the original again\n", strings.Join(off.Functions, ", "), runs(len(off.Functions)))
				for _, f := range off.Files {
					fmt.Fprintf(w, "  %s\n", f)
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print what was switched as JSON")
	return cmd
}

func newShadowCmd() *cobra.Command {
	var out, until string
	var asJSON bool
	var sample float64
	var sideEffects []string
	cmd := &cobra.Command{
		Use:   "shadow <module>",
		Short: "4. Write a drop-in module that runs the original and the Go port side by side",
		Long: `Writes a module with the original's names (Python: <module>/shadow/<name>_shadow.py, TS/JS:
<module>/shadow/<name>.shadow.ts). Import it where the app imported the original. Every call
returns the original's result; the Go result is compared and mismatches are reported (stderr by
default; on_mismatch / onMismatch replaces the reporter, stats / shadowStats count the calls).

` + core.EnvMode + `=old runs the original only, shadow (the default) returns the original's result and
compares Go, new runs Go only. ` + core.EnvUnitPrefix + `<NAME>=original sends the module back to the
original on its own.

For TS/JS and Python, --sample compares a share of the calls, --until stops comparing after a UTC
day, and --side-effects names exports or classes the port is never called for. With
GO_ANYTHING_SHADOW_JOURNAL=<file> set, the module appends each mismatching function call to that
file in record --inputs format, for fuzz --journal; the file holds real inputs.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			limits := shadow.Limits{Until: until, SideEffects: sideEffects}
			if cmd.Flags().Changed("sample") {
				if sample <= 0 || sample > 1 || sample != sample {
					return fmt.Errorf("`--sample` is a share above 0 and at most 1, not %v", sample)
				}
				limits.Sample = sample
			}
			o, err := shadow.ShadowWith(args[0], out, limits)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(cmd.OutOrStdout(), o)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Wrote %s (%s)\nImport it where the app imported the original; %s=new runs only Go, %s=old only the original.\n",
				o.Path, strings.Join(o.Exports, ", "), core.EnvMode, core.EnvMode)
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "write the shadow module here instead of <module>/shadow/")
	cmd.Flags().Float64Var(&sample, "sample", 0, "TS/JS and Python: compare this share of calls (above 0, at most 1); the rest run the original alone")
	cmd.Flags().StringVar(&until, "until", "", "TS/JS and Python: compare until the end of this UTC day (YYYY-MM-DD); after it the original runs alone")
	cmd.Flags().StringSliceVar(&sideEffects, "side-effects", nil, "TS/JS and Python: exports or classes with side effects, comma-separated or repeated; the original runs alone for them and the port is never called")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print what was written as JSON")
	return cmd
}
