package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/projects"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newProjectsCmd()) })
}

func newProjectsCmd() *cobra.Command {
	var (
		opts   projects.Options
		asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "projects <folder>...",
		Short: "List the projects in a folder and how many of their units can be ported",
		Long: `Lists the projects in the folders given: the language, the unit counts of analyze, the best
first port, up to 10 commands found in the project's files and the next step. Reads only: no
project code runs and nothing is written.

A project is a folder with .git or a project file such as package.json; nothing inside it is
listed apart. Links are not followed, and hidden folders, node_modules, vendor and build output
are not looked in. A home folder is never one project, whatever it holds. At most 20,000 folders
are looked in and 200 projects analyzed, none with more than 20,000 files: what a limit leaves
out is named.

  go-anything projects ~/work
  go-anything projects ~/work ~/clients --depth 2 --json`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.Folders = args
			list, err := projects.Find(opts)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(cmd.OutOrStdout(), list)
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), list.Text())
			return err
		},
	}
	f := cmd.Flags()
	f.IntVar(&opts.Depth, "depth", projects.DefaultDepth, "levels of folders to look in below each folder given")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable list (schema `"+projects.Schema+"`)")
	return cmd
}
