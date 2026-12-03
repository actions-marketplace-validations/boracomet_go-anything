package cli

import (
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/frontdoor"
)

// `app front-door` and `app wire` join the `app` command cmd_app.go builds: this file's init
// runs after that one's (files are initialized in name order), so the command is there.
func init() {
	Register(func(root *cobra.Command) {
		for _, c := range root.Commands() {
			if c.Name() == "app" {
				c.AddCommand(appFrontDoorCmd(), appWireCmd())
				return
			}
		}
	})
}

func appFrontDoorCmd() *cobra.Command {
	var (
		check, noCheck, library, asJSON bool
		commands                        []string
	)
	cmd := &cobra.Command{
		Use:   "front-door [repo]",
		Short: "Scaffold <repo>/go/app, a Go program that owns the entry point and hands every command or request not ported yet to the original; builds it and replays the recorded cases (100% at 100% fallback)",
		Long: `app front-door scaffolds <repo>/go/app from the cases app record saved. For a CLI it is a Go
program with a parser for the recorded commands and flags, where every command runs the original
with the same argv, stdin and environment and passes its output and exit code through. For a
server it starts the original on a port of its own and proxies every request no unit answers.
Each fallback is counted (` + "GO_ANYTHING_FALLBACK_LOG" + `) and journaled (` + "GO_ANYTHING_FALLBACK_JOURNAL" + `), so
replaying the fresh front door gives 100% passed at 100% fallback. It never overwrites go/app:
the code is yours from then on.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			out, err := frontdoor.FrontDoor(frontdoor.Options{Repo: repo, Check: check && !noCheck, Library: library, Commands: commands})
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				if err := printJSON(w, out); err != nil {
					return err
				}
			} else {
				what := "commands: none (one root command)"
				switch {
				case len(out.Routes) > 0:
					what = "requests recorded: " + strings.Join(out.Routes, ", ")
				case len(out.Commands) > 0:
					what = "commands: " + strings.Join(out.Commands, ", ")
				}
				fmt.Fprintf(w, "Created %s (binary `%s`), %s\n", out.Dir, out.Binary, what)
				for _, f := range out.Files {
					fmt.Fprintf(w, "  %s\n", f)
				}
				for _, n := range out.Notes {
					fmt.Fprintf(w, "- %s\n", n)
				}
				if out.Replay != nil {
					sayReplay(w, out.Replay)
				}
				if len(out.Routes) == 0 {
					fmt.Fprintf(w, "Every command runs the original. After a unit passes gate: %s app wire %s <unit> --command <name>\n", core.Name, repo)
				} else {
					fmt.Fprintf(w, "Every request goes to the original. After a unit passes gate: %s app wire %s <unit> --route 'GET /path/{param}'\n", core.Name, repo)
				}
			}
			if out.Replay != nil && len(out.Replay.Failures) > 0 {
				return Verdict("%d of %d cases differ", len(out.Replay.Failures), out.Replay.Total)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&check, "check", true, "build the front door and replay the recorded cases against it")
	f.BoolVar(&noCheck, "no-check", false, "only write the files; skip the build and replay")
	f.BoolVar(&library, "library", false, "treat the repository as a library (not built yet)")
	f.StringSliceVar(&commands, "command", nil, "subcommands for the front door (skips command inference); repeatable or comma-separated")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

func appWireCmd() *cobra.Command {
	var (
		commands, routes                 []string
		skipGate, check, noCheck, asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "wire <repo> <unit>",
		Short: "Hand commands (or routes) to a unit's port after it passes gate: adds the port module to go/app, a glue file to write once, the routing and a kill switch (GO_ANYTHING_UNIT_<NAME>=original), then builds and replays",
		Long: `app wire runs gate on the unit's port module (--skip-gate if it just passed), makes go/app require
it, writes units/<unit>/<unit>.go once for you or your agent to fill in (read the arguments or the
request, call the port, answer what the original answers), routes the commands (--command) or a
server's routes (--route 'GET /users/{id}', '/path' for any method, '*' for everything else) to it,
then builds and replays. ` + frontdoor.KillSwitchPrefix + `<NAME>=original sends a wired unit back to the
original. Wire the app's own name as a command for argv that names no command.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt)
			defer stop()
			out, err := frontdoor.Wire(frontdoor.WireOptions{
				Repo: args[0], Unit: args[1], Commands: commands, Routes: routes,
				SkipGate: skipGate, Check: check && !noCheck, Version: Version, Context: ctx,
			})
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				if err := printJSON(w, out); err != nil {
					return err
				}
			} else {
				what := strings.Join(out.Commands, ", ")
				if len(out.Routes) > 0 {
					what = strings.Join(out.Routes, ", ")
				}
				fmt.Fprintf(w, "Wired %s (%s) to %s; %s=original sends it back to the original\n", out.Unit, out.ModuleDir, what, out.Switch)
				if out.GluePending {
					fmt.Fprintf(w, "Write the glue in %s, then run this again.\n", out.Glue)
				}
				if out.Replay != nil {
					sayReplay(w, out.Replay)
				}
			}
			if out.Replay != nil && len(out.Replay.Failures) > 0 {
				return Verdict("%d of %d cases differ", len(out.Replay.Failures), out.Replay.Total)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringArrayVar(&commands, "command", nil, "a command the unit answers; repeatable; kept from the last wire when omitted")
	f.StringArrayVar(&routes, "route", nil, "servers: a route the unit answers (`GET /users/{id}`, `/path` for any method, `*` for everything else); repeatable; kept from the last wire when omitted")
	f.BoolVar(&skipGate, "skip-gate", false, "do not run gate on the unit first (it just passed)")
	f.BoolVar(&check, "check", true, "build the front door and replay the recorded cases against it")
	f.BoolVar(&noCheck, "no-check", false, "only write the files; skip the build and replay")
	f.BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}
