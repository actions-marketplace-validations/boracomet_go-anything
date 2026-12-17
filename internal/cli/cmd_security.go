package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/security"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(securityCmd()) })
}

func securityCmd() *cobra.Command {
	var (
		action   string
		check    string
		planPath string
		original string
		port     string
		strict   bool
		asJSON   bool
	)

	cmd := &cobra.Command{
		Use:   "security",
		Short: "Defensive local security parity checks comparing your original build against your Go port on loopback",
		Long: `security compares two builds of your own application (original and Go port) on
loopback to report where the port is weaker.

` + security.StateWarning + `

Subcommands:
  security list                                     List all 11 defensive parity checks
  security init <check|all> [--out dir]             Write editable TOML check plan(s)
  security run <plan> --original <url> --port <url> Run a plan against loopback builds
  security demo [check]                             Run checks on built-in synthetic servers`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if action == "" {
				return cmd.Help()
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			switch action {
			case "list":
				return execSecurityList(cmd.OutOrStdout(), asJSON)
			case "demo":
				return execSecurityDemo(ctx, cmd.OutOrStdout(), check, asJSON)
			case "run":
				if planPath == "" {
					return fmt.Errorf("`plan` is required when action is \"run\"")
				}
				return execSecurityRun(ctx, cmd.OutOrStdout(), planPath, original, port, strict, asJSON)
			default:
				return fmt.Errorf("unknown action %q (expected list, demo, or run)", action)
			}
		},
	}

	f := cmd.Flags()
	f.StringVar(&action, "action", "", "action to run directly: list, demo, or run (used by the MCP tool)")
	f.StringVar(&check, "check", "", "check name for --action=demo (omit or \"all\" to run all 11)")
	f.StringVar(&planPath, "plan", "", "path to a TOML security plan for --action=run")
	f.StringVar(&original, "original", "", "loopback base URL of the original build for --action=run")
	f.StringVar(&port, "port", "", "loopback base URL of the Go port build for --action=run")
	f.BoolVar(&strict, "strict", false, "treat stricter port behavior as a failure")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")

	cmd.AddCommand(
		securityListCmd(),
		securityInitCmd(),
		securityRunCmd(),
		securityDemoCmd(),
	)
	return cmd
}

func securityListCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List all 11 defensive security parity checks",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return execSecurityList(cmd.OutOrStdout(), asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the check catalog as JSON")
	return cmd
}

func securityInitCmd() *cobra.Command {
	var (
		outDir string
		asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "init <check|all>",
		Short: "Write editable TOML security plan template(s) for one check or all 11",
		Long: `Write editable TOML security plan template(s). Secret headers are configured
via environment variable names (headers_env) so tokens are never saved in plans.

` + security.StateWarning,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			files, err := security.InitPlans(args[0], outDir)
			if err != nil {
				return err
			}
			rep := &security.InitReport{
				Schema:  security.InitSchema,
				Warning: security.StateWarning,
				OutDir:  outDir,
				Files:   files,
			}
			if asJSON {
				return printJSON(cmd.OutOrStdout(), rep)
			}
			security.FormatInit(cmd.OutOrStdout(), rep)
			return nil
		},
	}
	cmd.Flags().StringVar(&outDir, "out", ".", "directory to write TOML plan file(s) into")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the written paths as JSON")
	return cmd
}

func securityRunCmd() *cobra.Command {
	var (
		original string
		port     string
		strict   bool
		asJSON   bool
	)
	cmd := &cobra.Command{
		Use:   "run <plan>",
		Short: "Run a TOML security parity plan against loopback original and port builds",
		Long: `Run a TOML security parity plan against two loopback builds of your own app.
Only loopback hosts (localhost, 127.0.0.0/8, ::1) are allowed; non-loopback URLs
and redirects off loopback are refused.

` + security.StateWarning + `

Reports never include raw HTTP response bodies, cookies, or secret tokens.
Exits non-zero on any security regression (or stricter difference with --strict).`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			return execSecurityRun(ctx, cmd.OutOrStdout(), args[0], original, port, strict, asJSON)
		},
	}
	f := cmd.Flags()
	f.StringVar(&original, "original", "", "loopback base URL of the original build (e.g. http://127.0.0.1:8080)")
	f.StringVar(&port, "port", "", "loopback base URL of the Go port build (e.g. http://127.0.0.1:8081)")
	f.BoolVar(&strict, "strict", false, "treat stricter port behavior as a failure instead of an informational difference")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

func securityDemoCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "demo [check]",
		Short: "Run security checks against built-in synthetic original, broken port, and fixed port servers",
		Long: `Run one check (or all 11 when omitted) against local synthetic Go HTTP servers
and temporary fixtures to verify each check refuses the broken port and passes the fixed port.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			check := ""
			if len(args) == 1 {
				check = args[0]
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			return execSecurityDemo(ctx, cmd.OutOrStdout(), check, asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the demo report as JSON")
	return cmd
}

func execSecurityList(w io.Writer, asJSON bool) error {
	rep := &security.ListReport{
		Schema:  security.ListSchema,
		Warning: security.StateWarning,
		Checks:  security.CheckCatalog(),
	}
	if asJSON {
		return printJSON(w, rep)
	}
	security.FormatList(w, rep)
	return nil
}

func execSecurityRun(ctx context.Context, w io.Writer, planPath, original, port string, strict, asJSON bool) error {
	plan, err := security.LoadPlan(planPath)
	if err != nil {
		return err
	}
	rep, err := security.RunPlan(ctx, plan, security.RunOptions{
		OriginalURL: original,
		PortURL:     port,
		Strict:      strict,
	})
	if err != nil {
		return err
	}
	if asJSON {
		if err := printJSON(w, rep); err != nil {
			return err
		}
	} else {
		security.FormatReport(w, rep)
	}
	if rep.HasFailure {
		return Verdict("security check failed: %d regression(s), %d stricter (strict=%t)",
			rep.Summary.Regression, rep.Summary.Stricter, rep.Strict)
	}
	// A check that could not run proves nothing: exit non-zero, or CI reads it as a pass.
	if n := rep.Summary.NotChecked; n > 0 || rep.Summary.Total == 0 {
		return Verdict("security check incomplete: %d of %d check(s) not checked", n, rep.Summary.Total)
	}
	return nil
}

func execSecurityDemo(ctx context.Context, w io.Writer, check string, asJSON bool) error {
	rep, err := security.RunDemo(ctx, check)
	if err != nil {
		return err
	}
	if asJSON {
		if err := printJSON(w, rep); err != nil {
			return err
		}
	} else {
		security.FormatDemo(w, rep)
	}
	if !rep.Passed {
		return Verdict("security demo failed on one or more synthetic checks")
	}
	return nil
}
