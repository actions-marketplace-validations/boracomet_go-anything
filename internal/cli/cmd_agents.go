package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mcp"
	"github.com/boracomet/go-anything/internal/setup"
)

// The agents' commands: `mcp` serves every step as MCP tools and `setup` registers that server and
// the workflow skill with the coding agents. The logic lives in internal/mcp and internal/setup.
func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newMCPCmd(root), newSetupCmd())
	})
}

func newMCPCmd(root *cobra.Command) *cobra.Command {
	var allowLoosening bool
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Serve every step as MCP tools over stdio",
		Long: `Serve every step (analyze, bridge, record, diff, gate, ...) as an MCP tool over stdio, with the
workflow skill as prompts and resources. Each tool runs the command of the same name, so the
tools and the command line cannot disagree. ` + mcp.EnvCommandTimeout + ` (seconds) stops a call that runs longer.

An argument that goes past a check (force of bridge and enable, accept_* of gate) is refused with
the code owner_decision_required, so the agent asks you. --allow-loosening lets the agent decide.
The same options on the command line are not limited.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			exe, err := os.Executable()
			if err != nil {
				return fmt.Errorf("finding the %s executable: %w", core.Name, err)
			}
			timeout := mcp.DefaultTimeout
			if v := os.Getenv(mcp.EnvCommandTimeout); v != "" {
				secs, err := strconv.Atoi(v)
				if err != nil || secs < 1 {
					return fmt.Errorf("%s must be a whole number of seconds, not %q", mcp.EnvCommandTimeout, v)
				}
				timeout = time.Duration(secs) * time.Second
			}
			server := mcp.New(mcp.Config{
				Exe:            exe,
				Version:        Version,
				HasCommand:     commandExists(root),
				AllowLoosening: allowLoosening,
				Timeout:        timeout,
			})
			return server.Serve(cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&allowLoosening, "allow-loosening", false, "let an agent pass force and accept_* by itself, instead of being told to ask you")
	return cmd
}

// commandExists says whether a command path is registered on the root.
func commandExists(root *cobra.Command) func([]string) bool {
	return func(path []string) bool {
		c, rest, err := root.Find(path)
		return err == nil && c != root && len(rest) == 0
	}
}

// copilotHome is COPILOT_HOME, the folder GitHub Copilot reads instead of ~/.copilot, or "".
func copilotHome() string {
	dir := os.Getenv("COPILOT_HOME")
	if dir == "" {
		return ""
	}
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

func newSetupCmd() *cobra.Command {
	var agentNames []string
	var remove, dryRun, noBackup, asJSON bool
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Register go-anything with your coding agents (Claude Code, Codex, Cursor, Gemini CLI, OpenCode, VS Code)",
		Long: `Register the MCP server and, where the agent reads skills, the workflow skill with each coding agent
found on this machine (or the ones named with --agent). Your other settings are kept: only the
go-anything entries are added or replaced, a changed file is saved as <file>.go-anything.bak first,
and a file that does not parse is left alone with an error. Run it again any time; --remove takes
the entries out.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			var agents []setup.Agent
			for _, name := range agentNames {
				a, err := setup.ParseAgent(name)
				if err != nil {
					return err
				}
				agents = append(agents, a)
			}
			home, err := setup.Home()
			if err != nil {
				return err
			}
			exe, err := os.Executable()
			if err == nil {
				exe, err = filepath.EvalSymlinks(exe)
			}
			if err != nil {
				return fmt.Errorf("finding the %s executable: %w", core.Name, err)
			}
			if !remove && !dryRun && strings.Contains(filepath.ToSlash(exe), "/go-build") {
				return fmt.Errorf("%s is a temporary build made by `go run`: build it first (go build -o %s ./cmd/go-anything) or install it (go install github.com/boracomet/go-anything/cmd/go-anything@latest) and run setup from there", exe, core.Name)
			}
			wd, _ := os.Getwd()
			report, err := setup.Setup(setup.Options{
				Home: home, CopilotHome: copilotHome(), Agents: agents, Command: exe, Remove: remove, DryRun: dryRun, Backup: !noBackup, Version: Version, Dir: wd,
			})
			out := cmd.OutOrStdout()
			if report == nil {
				return err
			}
			// A failing agent does not stop the others: the report is printed, then the failure
			// is the exit status (upstream #2226).
			if asJSON {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				if encErr := enc.Encode(report); encErr != nil {
					return encErr
				}
				return err
			}
			fmt.Fprint(out, setup.Text(report))
			return err
		},
	}
	f := cmd.Flags()
	f.StringArrayVar(&agentNames, "agent", nil, "agent to set up (claude, codex, cursor, gemini, opencode, vscode; repeatable); every agent found by default")
	f.BoolVar(&remove, "remove", false, "take the go-anything entries out again")
	f.BoolVar(&dryRun, "dry-run", false, "show what would change, write nothing")
	f.BoolVar(&noBackup, "no-backup", false, "change settings files in place without saving a .go-anything.bak copy first")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}
