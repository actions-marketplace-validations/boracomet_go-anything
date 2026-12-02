package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
	"github.com/boracomet/go-anything/internal/rules"
)

// The small commands: rules and doctor. Each one's logic lives in its own package.
func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newRulesCmd(), newDoctorCmd())
	})
}

func newRulesCmd() *cobra.Command {
	var add []string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "rules [repo]",
		Short: "Show the port rules, or add one: behavior the port must keep exactly, learned from a correction",
		Long: `Show the port rules every agent prompt includes (go/RULES.md), or add one with --add.
A rule is one "- " bullet in the file; an exact duplicate is skipped.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := "."
			if len(args) == 1 {
				root = args[0]
			}
			outcome, err := rules.Add(root, add)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(outcome)
			}
			for _, rule := range outcome.Added {
				fmt.Fprintf(out, "Added: %s\n", rule)
			}
			for _, rule := range outcome.Skipped {
				fmt.Fprintf(out, "Already a rule: %s\n", rule)
			}
			switch {
			case len(add) > 0:
				fmt.Fprintf(out, "%s has %s.\n", outcome.File, miscCounted(len(outcome.Rules), "rule"))
			case len(outcome.Rules) == 0:
				fmt.Fprintln(out, miscRulesEmptyHint(root, outcome.File))
			default:
				fmt.Fprintf(out, "%s:\n", outcome.File)
				for _, rule := range outcome.Rules {
					fmt.Fprintf(out, "- %s\n", rule)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&add, "add", nil, "append a rule (repeatable); an exact duplicate is skipped")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

func newDoctorCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check the Go toolchain, cgo, and the runtimes the original needs, with the fix for each problem",
		Long: `Check this machine for what go-anything needs: Go 1.25 or newer, gofmt, and a C compiler
that cgo can use (every port module is built with cgo). python3 and node are needed only for the
languages you port, and staticcheck and govulncheck are optional. Each problem comes with the
command that fixes it. The exit code is non-zero only when something required is missing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			report := doctor.Host()
			out := cmd.OutOrStdout()
			if asJSON {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				if err := enc.Encode(report); err != nil {
					return err
				}
			} else {
				fmt.Fprint(out, doctor.Text(report))
			}
			if !report.OK() {
				return errors.New("something required is missing; run the fix commands above")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

// miscCounted writes a count with its noun: "1 rule", "2 rules".
func miscCounted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// miscRulesEmptyHint says how to add the first rule, with the repository named as it was given.
func miscRulesEmptyHint(root, file string) string {
	return fmt.Sprintf("No port rules yet in %s. Add one with `%s rules%s --add \"...\"`.",
		file, core.Name, miscRootArg(root))
}

// miscRootArg is the repository argument as a person would type it after `rules`; nothing for
// the current folder, which is the default.
func miscRootArg(root string) string {
	if root == "." {
		return ""
	}
	if !strings.ContainsAny(root, " \t'\"\\$`") {
		return " " + root
	}
	if runtime.GOOS == "windows" {
		return ` "` + root + `"`
	}
	return " '" + strings.ReplaceAll(root, "'", `'\''`) + "'"
}
