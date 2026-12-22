package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/setup"
	"github.com/boracomet/go-anything/skills"
)

// Free migration skills: list them (`skills`), inspect one (`skills show <name>`), or install them
// into each coding agent's skills folder or a chosen directory (`skills install`).
func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newSkillsCmd())
	})
}

func skillsPrintJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func newSkillsCmd() *cobra.Command {
	var (
		action string
		name   string
		asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "skills",
		Short: "List, read and install go-anything's free migration skills for coding agents",
		Long: `List go-anything's embedded migration skills (original task guides for porting services,
CLIs, databases, streams, queues, schedules and verifying ports), read one with ` + "`skills show <name>`" + `,
or install them into your coding agents' skills folders with ` + "`skills install`" + `.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			act := action
			if act == "" {
				act = "list"
			}
			out := cmd.OutOrStdout()
			switch act {
			case "list":
				if name != "" {
					return fmt.Errorf("--name is only used with --action get")
				}
				cat := skills.Catalog()
				if asJSON {
					return skillsPrintJSON(out, struct {
						Skills []skills.Entry `json:"skills"`
					}{Skills: cat})
				}
				width := 0
				for _, e := range cat {
					width = max(width, len(e.Name))
				}
				for _, e := range cat {
					fmt.Fprintf(out, "%-*s  %s\n", width, e.Name, e.Description)
				}
				return nil
			case "get":
				if name == "" {
					return fmt.Errorf("--name is required with --action get")
				}
				return printSkillDoc(out, name, asJSON)
			default:
				return fmt.Errorf("invalid value %q for --action (use list or get)", act)
			}
		},
	}
	f := cmd.Flags()
	f.StringVar(&action, "action", "", "what to do: list (default) or get (with --name)")
	f.StringVar(&name, "name", "", "skill name to fetch when --action get is set")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable output as JSON")

	cmd.AddCommand(newSkillsShowCmd(), newSkillsInstallCmd())
	return cmd
}

func printSkillDoc(out io.Writer, name string, asJSON bool) error {
	doc, ok := skills.Get(name)
	if !ok {
		return fmt.Errorf("unknown skill %q; available skills: %s", name, strings.Join(skills.Names(), ", "))
	}
	if asJSON {
		return skillsPrintJSON(out, doc)
	}
	_, err := io.WriteString(out, doc.Content)
	return err
}

func newSkillsShowCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show <name>",
		Short: "Print the full SKILL.md of one embedded migration skill",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return printSkillDoc(cmd.OutOrStdout(), args[0], asJSON)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the skill as JSON")
	return cmd
}

func newSkillsInstallCmd() *cobra.Command {
	var (
		agentNames []string
		dir        string
		dryRun     bool
		force      bool
		asJSON     bool
	)
	cmd := &cobra.Command{
		Use:   "install [name...]",
		Short: "Install migration skills into coding agents' skills folders or --dir",
		Long: `Install the named migration skills (or all of them when no names are given) into each
detected skill-capable coding agent (claude, codex, opencode, vscode), the agents named with --agent,
or a custom directory with --dir. Existing files that differ from the embedded skill are never
overwritten unless --force is passed.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			var agents []setup.Agent
			for _, a := range agentNames {
				parsed, err := setup.ParseAgent(a)
				if err != nil {
					return err
				}
				agents = append(agents, parsed)
			}
			var home string
			if dir == "" || len(agents) > 0 {
				var err error
				home, err = setup.Home()
				if err != nil {
					return err
				}
			}
			rep, err := setup.InstallSkills(setup.InstallSkillsOptions{
				Home:        home,
				CopilotHome: copilotHome(),
				Agents:      agents,
				Dir:         dir,
				Names:       args,
				DryRun:      dryRun,
				Force:       force,
			})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return skillsPrintJSON(out, rep)
			}
			_, err = io.WriteString(out, setup.SkillsInstallText(rep))
			return err
		},
	}
	f := cmd.Flags()
	f.StringArrayVar(&agentNames, "agent", nil, "agent to install skills for (claude, codex, opencode, vscode; repeatable); every present skill-capable agent by default")
	f.StringVar(&dir, "dir", "", "install skills directly into this directory (<dir>/<name>/SKILL.md)")
	f.BoolVar(&dryRun, "dry-run", false, "show what would change without writing any files")
	f.BoolVar(&force, "force", false, "overwrite existing skill files that differ from the embedded copy")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}
