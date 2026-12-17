package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/deps"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newDepsCmd()) })
}

func newDepsCmd() *cobra.Command {
	var (
		ecosystem string
		listAll   bool
		asJSON    bool
	)
	cmd := &cobra.Command{
		Use:   "deps [target]",
		Short: "Offline Go package lookup for npm and PyPI dependencies, with porting behavior differences",
		Long: `Looks up what to use in Go for an npm or PyPI package (standard library first),
or scans a repository's package.json, requirements.txt, and pyproject.toml for its direct
dependencies (dev dependencies marked, unknown packages listed as unknown).

  go-anything deps axios
  go-anything deps requests --ecosystem pypi
  go-anything deps .
  go-anything deps --list

Behavior differences state their evidence level plainly: "run" when a test in this
repository demonstrates the Go side, or "unverified" otherwise.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if ecosystem != "" {
				if _, err := deps.ParseEcosystem(ecosystem); err != nil {
					return err
				}
			}
			var (
				report *deps.Report
				err    error
			)
			switch {
			case listAll:
				if len(args) > 0 {
					return fmt.Errorf("`--list` does not take a target argument")
				}
				report, err = deps.ListReport(ecosystem)
			case len(args) == 0:
				return fmt.Errorf("give a package name, a repository folder, or `--list`, e.g. `go-anything deps axios` or `go-anything deps .`")
			case deps.IsDirTarget(args[0]):
				report, err = deps.ScanReport(args[0], ecosystem)
			default:
				report, err = deps.LookupReport(args[0], ecosystem)
			}
			if err != nil {
				return err
			}
			return writeDeps(cmd.OutOrStdout(), report, asJSON)
		},
	}
	cmd.Flags().StringVar(&ecosystem, "ecosystem", "", "Package ecosystem: npm or pypi (auto-detected or both when omitted)")
	cmd.Flags().BoolVar(&listAll, "list", false, "List every package in the offline catalog")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the machine-readable report (schema `"+deps.Schema+"`) instead of Markdown")
	return cmd
}

func writeDeps(w io.Writer, r *deps.Report, asJSON bool) error {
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
