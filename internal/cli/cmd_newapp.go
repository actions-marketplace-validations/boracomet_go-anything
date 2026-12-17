package cli

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/newapp"
)

// `new` and `spec` (rust-anything's `New` and `Spec` commands, `spec.rs`): an app started in Go,
// spec first.
func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newCmd(), specCmd())
	})
}

func newCmd() *cobra.Command {
	var (
		name   string
		asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "new <dir>",
		Short: "Start a new app in Go, spec first: a Go module with spec/ (SPEC.md, cases the app must pass) and a main that fails them until the app is written",
		Long: "Start a new app in Go, spec first: a Go module with spec/ (SPEC.md, cases the app must pass) and a\n" +
			"main that fails them until the app is written.\n`" + core.Name + " new my-tool`",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			out, err := newapp.New(dir, name)
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				return printJSON(w, out)
			}
			fmt.Fprintf(w, "Made %s in %s:\n", out.Name, out.Dir)
			for _, f := range out.Files {
				fmt.Fprintf(w, "  %s\n", f)
			}
			// The paths and the command name the folder, so they work from where `new` ran (upstream #1358).
			fmt.Fprintf(w, "Next: write what the app does in %s and its cases in %s (hello is an example to replace), then approve them with `%s spec approve %s`.\n",
				filepath.ToSlash(filepath.Join(args[0], "spec", "SPEC.md")), filepath.ToSlash(filepath.Join(args[0], "spec", "cases")), core.Name, miscShellQuote(args[0]))
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "module and binary name; defaults to the folder's name")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

func specCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "spec",
		Short: "A new app's spec: the user approves its cases, and `check` says whether the app is done",
	}
	cmd.AddCommand(specApproveCmd(), specCheckCmd())
	return cmd
}

func dirArg(args []string) (string, error) {
	if len(args) == 0 {
		return filepath.Abs(".")
	}
	return filepath.Abs(args[0])
}

func specApproveCmd() *cobra.Command {
	var (
		cases  []string
		asJSON bool
	)
	cmd := &cobra.Command{
		Use: "approve [dir]",
		Short: "The user's step: approve the cases in spec/cases (all, or those named with --case). An approved case counts toward done; " +
			"editing it later fails `spec check` until it is approved again. Not an MCP tool, so the approval stays with the user",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := dirArg(args)
			if err != nil {
				return err
			}
			out, err := newapp.Approve(dir, cases)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(cmd.OutOrStdout(), out)
			}
			fmt.Fprint(cmd.OutOrStdout(), newapp.ApproveText(out))
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&cases, "case", nil, "approve only this case (repeatable)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

func specCheckCmd() *cobra.Command {
	var (
		caseName string
		asJSON   bool
	)
	cmd := &cobra.Command{
		Use: "check [dir]",
		Short: "Build the app, run every case in spec/cases against it, run gofmt, go vet, go test and a placeholder scan, and say " +
			"whether it is done: every case approved and passing, none changed or removed since, no open question. Exits 1 until done",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			out, err := newapp.Check(dir, caseName)
			if err != nil {
				return err
			}
			if asJSON {
				if err := printJSON(cmd.OutOrStdout(), out); err != nil {
					return err
				}
			} else {
				fmt.Fprint(cmd.OutOrStdout(), newapp.Text(out))
			}
			if !out.Done {
				return Verdict("%s is not done", out.App)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&caseName, "case", "", "run only this case")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}
