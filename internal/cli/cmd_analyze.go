package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/walk"

	// The source languages `analyze` reads. Each registers its plugin from init.
	_ "github.com/boracomet/go-anything/internal/languages"
)

func init() {
	Register(func(root *cobra.Command) {
		var (
			asJSON   bool
			asSARIF  bool
			wholeApp bool
			out      string
			language string
			detail   string
			packages []string
			include  []string
			exclude  []string
		)
		cmd := &cobra.Command{
			Use:   "analyze [root]",
			Short: "1. Map a repository and write a ranked, ordered migration plan",
			Args:  cobra.MaximumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				dir := "."
				if len(args) == 1 {
					dir = args[0]
				}
				// Said here, not under "analyzing X", so the path is named once.
				if _, err := os.Stat(dir); err != nil {
					if os.IsNotExist(err) {
						return fmt.Errorf("no folder %s", dir)
					}
					return fmt.Errorf("reading %s: %w", dir, err)
				}
				if language != "" && !validLang(language) {
					return fmt.Errorf("invalid value %q for '--lang <LANG>' (possible values: %s)", language, langNames())
				}
				if err := checkDetail(detail, asJSON); err != nil {
					return err
				}
				report, err := analyze.Run(dir, analyze.Options{Lang: core.Lang(language), WholeApp: wholeApp,
					Scope: analyze.Scope{Packages: packages, Include: include, Exclude: exclude}})
				if err != nil {
					return fmt.Errorf("analyzing %s: %w", dir, err)
				}
				var text []byte
				if asSARIF {
					text, err = sarif(cmd, dir, report)
					if err != nil {
						return err
					}
				} else if asJSON {
					text, err = report.JSON()
					if err != nil {
						return err
					}
					if text, err = deliverJSON("analyze", text, detail); err != nil {
						return err
					}
				} else {
					title := dir
					if abs, err := walk.ResolveRoot(dir); err == nil {
						title = filepath.Base(abs)
					}
					text = []byte(report.Markdown(title))
				}
				if out != "" {
					if err := os.WriteFile(out, text, 0o644); err != nil {
						return fmt.Errorf("writing %s: %w", out, err)
					}
					return nil
				}
				_, err = cmd.OutOrStdout().Write(text)
				return err
			},
		}
		cmd.Flags().BoolVar(&asJSON, "json", false, "Print the machine-readable report (schema `"+analyze.Schema+"`) instead of Markdown")
		cmd.Flags().BoolVar(&asSARIF, "sarif", false, "Print the risks as SARIF 2.1.0 notes for code scanning: paths from the repository's root, no source text")
		cmd.Flags().StringVar(&detail, "detail", "", detailUsage)
		cmd.Flags().StringVarP(&out, "out", "o", "", "Write to this file instead of stdout")
		cmd.Flags().StringVar(&language, "lang", "", "Source language (python, ts); detected from the repository when omitted")
		cmd.Flags().BoolVar(&wholeApp, "whole-app", false, "Plan a whole-app port: entry points and shape, every dependency (imported or declared) with its Go fit, pieces in port order, and decisions for the user")
		cmd.Flags().StringArrayVar(&packages, "package", nil, "Plan only this package (its name or folder); repeat for more. The plan says what it left out")
		cmd.Flags().StringArrayVar(&include, "include", nil, "Plan only files matching this gitignore-style pattern; repeat for more (`**` plans everything)")
		cmd.Flags().StringArrayVar(&exclude, "exclude", nil, "Leave out files matching this gitignore-style pattern; repeat for more")
		cmd.MarkFlagsMutuallyExclusive("sarif", "json")
		cmd.MarkFlagsMutuallyExclusive("sarif", "whole-app")
		root.AddCommand(cmd)
	})
}

// sarif is the report as SARIF. What analyze warns of goes to stderr in full, and into the file
// without what it says of the repository.
func sarif(cmd *cobra.Command, dir string, report *analyze.Report) ([]byte, error) {
	prefix, unplaced := analyze.RepositoryPrefix(dir)
	var said []string
	for _, w := range report.Warnings {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", w)
		said = append(said, analyze.SARIFNotification(w))
	}
	if unplaced != "" {
		fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", unplaced)
		said = append(said, unplaced)
	}
	return report.SARIF(Version, prefix, said)
}

// sourceLangs are the values `--lang` accepts: every language the tool will read, as the
// reference does, whether or not its plugin exists yet (an absent plugin answers
// core.ErrNotImplemented).
var sourceLangs = core.Langs

func validLang(s string) bool {
	for _, l := range sourceLangs {
		if string(l) == s {
			return true
		}
	}
	return false
}

func langNames() string {
	names := make([]string, len(sourceLangs))
	for i, l := range sourceLangs {
		names[i] = string(l)
	}
	return strings.Join(names, ", ")
}
