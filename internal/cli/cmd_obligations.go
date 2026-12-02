package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"

	// The detectors of the registry: each registers itself from init.
	_ "github.com/boracomet/go-anything/internal/obligations/python"
	_ "github.com/boracomet/go-anything/internal/obligations/ts"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newObligationsCmd()) })
}

func newObligationsCmd() *cobra.Command {
	var (
		language string
		write    bool
		asJSON   bool
	)
	cmd := &cobra.Command{
		Use:   "obligations [repo]",
		Short: "List what the original offers: exports, commands, flags, routes, environment variables, error paths",
		Long: `Lists what the original offers, read from its source: exports, commands, flags, routes,
environment variables and the places where it fails on purpose. A family that could not be
listed in full says so, and only exports are ever called complete: commands, flags, routes and
environment variables list what the detectors recognise, for a person to attest; a family no
detector reads is unknown, never none-found. Inventory only: the exit status is 0.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			if asJSON && write {
				return fmt.Errorf("--json and --write cannot be used together")
			}
			if language != "" && !validLang(language) {
				return fmt.Errorf("invalid value %q for '--lang <LANG>' (possible values: %s)", language, langNames())
			}
			if _, err := os.Stat(repo); err != nil {
				if os.IsNotExist(err) {
					return fmt.Errorf("no folder %s", repo)
				}
				return fmt.Errorf("reading %s: %w", repo, err)
			}
			ledger, err := obligations.Build(repo, obligations.Options{Lang: core.Lang(language)})
			if err != nil {
				return fmt.Errorf("listing the obligations of %s: %w", repo, err)
			}
			out := cmd.OutOrStdout()
			switch {
			case asJSON:
				data, err := ledger.JSON()
				if err != nil {
					return err
				}
				_, err = out.Write(data)
				return err
			case write:
				target, err := obligations.Write(repo, ledger)
				if err != nil {
					return err
				}
				fmt.Fprintf(out, "Wrote %s\n", target)
				return nil
			}
			_, err = fmt.Fprint(out, obligations.Text(ledger))
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&language, "lang", "", "Source language (python, ts); detected from the repository when omitted")
	f.BoolVar(&write, "write", false, "Write the ledger to "+obligations.LedgerFile+" in the repository instead of printing it")
	f.BoolVar(&asJSON, "json", false, "Print the machine-readable ledger (schema `"+obligations.Schema+"`)")
	return cmd
}
