package cli

import (
	"fmt"
	"os"
	"os/signal"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/contract"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newContractCmd()) })
}

func newContractCmd() *cobra.Command {
	var check string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "contract [module]",
		Short: "Validate a unit's recording and print its SHA-256; --check tests the built Go bridge against it",
		Long: `The recording is the contract the original and its port share. Without --check, validate the
recording (it is unaltered, matches the original's source, holds cases) and print a SHA-256 over the
bridge manifest, cases.jsonl, recorded-from.json and pinned.json. Hand that digest to a second job
or machine: with --check <sha256>, the folder must hash to it, and every recorded case is run
against the built Go bridge, with no accepted differences (known-diffs.jsonl is not read) and no
state written. Exit status 1 when the check does not pass.

  go-anything contract ./go/textkit
  go-anything contract ./go/textkit --check <sha256>`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			r, err := contract.Check(ctx, dir, check)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				if err := printJSON(out, r); err != nil {
					return err
				}
			} else {
				fmt.Fprintf(out, "%s via %s (%d functions, %d classes)\n", r.Language, r.Bridge, len(r.Functions), len(r.Classes))
				if r.Matched != nil {
					fmt.Fprintf(out, "%d/%d direct bridge cases match\n", *r.Matched, r.Cases)
				} else {
					fmt.Fprintf(out, "%d recorded cases verified against the original source fingerprint\n", r.Cases)
				}
				for _, n := range r.Missing {
					fmt.Fprintf(out, "Missing export %s\n", n)
				}
				for _, n := range r.Notes {
					fmt.Fprintln(out, n)
				}
				fmt.Fprintf(out, "SHA-256 %s\n", r.SHA256)
			}
			if !r.Passed {
				exit(1)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&check, "check", "", "Digest from the original-side check; runs the built Go bridge against the recording")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the digest and validation results as JSON")
	return cmd
}
