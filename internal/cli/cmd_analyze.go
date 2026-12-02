package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/walk"

	// The source languages `analyze` reads. Each registers its plugin from init.
	_ "github.com/boracomet/go-anything/internal/lang/python"
	_ "github.com/boracomet/go-anything/internal/lang/ts"
)

func init() {
	Register(func(root *cobra.Command) {
		var (
			asJSON   bool
			out      string
			language string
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
				report, err := analyze.Run(dir, analyze.Options{Lang: core.Lang(language)})
				if err != nil {
					return fmt.Errorf("analyzing %s: %w", dir, err)
				}
				var text []byte
				if asJSON {
					text, err = report.JSON()
					if err != nil {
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
		cmd.Flags().StringVarP(&out, "out", "o", "", "Write to this file instead of stdout")
		cmd.Flags().StringVar(&language, "lang", "", "Source language (python, ts); detected from the repository when omitted")
		root.AddCommand(cmd)
	})
}
