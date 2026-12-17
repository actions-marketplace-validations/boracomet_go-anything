package cli

import (
	"fmt"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/pack"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newPackageCmd()) })
}

func newPackageCmd() *cobra.Command {
	var opts pack.Options
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "package [module]",
		Short: "6. Lay out installable packages and a CI workflow for every platform; never publishes",
		Long: `Turns a port that passes gate into the package the original's users install. A port module
is a C shared library plus the wrapper the original's callers load, so a package is the wrapper and
one library per platform:

  TypeScript/JavaScript  an npm package: a main package whose loader picks <name>-<platform> from
                         its optionalDependencies, one package per platform holding that platform's
                         library, and the original as the fallback when it is one plain JS file.
  Python                 a wheel (py3-none-<platform>) importable under the original's module name,
                         written by the package's own build_wheel.py from one built library.

It writes files, builds the wheel for this machine when the module is built, and replays the
recorded cases through what it wrote (the wheel unpacked, the npm package with
` + core.EnvMode + `=new so the loader cannot fall back to the original), failing on a case that differs. It
never builds for another platform, since cgo needs that platform's C compiler: the generated GitHub
Actions workflow builds each one on a runner of its own. It never publishes. A CLI front door (a
whole app) is not covered.

` + core.EnvMode + `=old runs the original when the package carries it; =new throws where no library fits.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.ModuleDir = "."
			if len(args) == 1 {
				opts.ModuleDir = args[0]
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			outcome, err := pack.Package(ctx, opts)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				return printJSON(w, outcome)
			}
			verb := "Wrote"
			if outcome.DryRun {
				verb = "Would write"
			}
			plural := "s"
			if len(outcome.Files) == 1 {
				plural = ""
			}
			fmt.Fprintf(w, "%s %d file%s for %s@%s in %s:\n", verb, len(outcome.Files), plural, outcome.Name, outcome.Version, outcome.Out)
			for _, f := range outcome.Files {
				fmt.Fprintf(w, "  %s\n", f)
			}
			for _, n := range outcome.Notes {
				fmt.Fprintln(w, n)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&opts.Name, "name", "", "package name on npm or PyPI (default: the module's name, e.g. textkit-go)")
	f.StringVar(&opts.Version, "version", "", "package version (default: the original package's)")
	f.StringVarP(&opts.Out, "out", "o", "", "output folder (default: <module>/build/package, where gate does not read it)")
	f.StringVar(&opts.Fallback, "fallback", "", "npm only: the module loaded where no library fits (default: the original file when it is plain JS)")
	f.BoolVar(&opts.DryRun, "dry-run", false, "list the files, write nothing")
	f.BoolVar(&asJSON, "json", false, "print what was done as JSON")
	return cmd
}
