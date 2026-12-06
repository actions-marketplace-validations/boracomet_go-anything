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
		check, noCheck, library, asJSON, laravelGo, springApp bool
		commands                                              []string
	)
	cmd := &cobra.Command{
		Use:   "front-door [repo]",
		Short: "Scaffold <repo>/go/app, the Go entry point for a CLI, server or library, that hands every command, request or export not ported yet to the original; builds it and replays the recorded cases (100% at 100% fallback)",
		Long: `app front-door scaffolds <repo>/go/app, the Go entry point for a CLI, server or library. A CLI
gets a Go program with a parser for the recorded commands and flags, where every command runs the
original with the same argv, stdin and environment and passes its output and exit code through; a
server gets a net/http server that starts the original on a port of its own and proxies every
request no unit answers; a library gets a module for its public API, unit by unit (a library is
found when nothing is recorded and there is no main and no server, or with --library). Each
fallback is counted (` + "GO_ANYTHING_FALLBACK_LOG" + `) and journaled (` + "GO_ANYTHING_FALLBACK_JOURNAL" + `), so
replaying the fresh front door gives 100% passed at 100% fallback. It never overwrites go/app:
the code is yours from then on.

--laravel-go makes a server's front door a Laravel Go application (go.laravel.com, module app):
its router answers the routes ported to Go in routes/web.go and routes/api.go, its fallback
hands every other request, untouched by Laravel Go's middleware, to the original (php artisan
serve), and the routes of the Laravel app still to port are listed in those files. app replay --build reports the fallback per route,
and app lift refuses while any recorded case falls back.

--spring makes a recorded Spring Boot server's front door a plain Go server on the standard
library (net/http, no new dependency): the http.ServeMux built in routes/routes.go answers the
routes ported to Go, every request it has no pattern for goes to the original jar, and the
routes of the Spring app still to port are listed there as Go patterns. Fallbacks are counted and
replayed as with --laravel-go, and app lift removes the fallback once none is left.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			out, err := frontdoor.FrontDoor(frontdoor.Options{Repo: repo, Check: check && !noCheck, Library: library, Commands: commands, LaravelGo: laravelGo, Spring: springApp})
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if asJSON {
				if err := printJSON(w, out); err != nil {
					return err
				}
			} else {
				what, kind := "commands: none (one root command)", "binary"
				switch {
				case len(out.API) > 0:
					kind = "module"
					parts := make([]string, len(out.API))
					for i, a := range out.API {
						parts[i] = fmt.Sprintf("%s (%s)", a.Unit, counted(len(a.Exports), "export"))
					}
					what = "a library; public API: " + strings.Join(parts, ", ")
				case len(out.Routes) > 0:
					what = "requests recorded: " + strings.Join(out.Routes, ", ")
				case len(out.Commands) > 0:
					what = "commands: " + strings.Join(out.Commands, ", ")
				}
				fmt.Fprintf(w, "Created %s (%s `%s`), %s\n", out.Dir, kind, out.Binary, what)
				for _, f := range out.Files {
					fmt.Fprintf(w, "  %s\n", f)
				}
				for _, n := range out.Notes {
					fmt.Fprintf(w, "- %s\n", n)
				}
				if out.Replay != nil {
					sayReplay(w, out.Replay)
				}
				switch {
				case len(out.API) > 0:
					fmt.Fprintf(w, "Every export is still only in the original (wiring a library's units is not built yet).\n")
				case out.Kind == string(frontdoor.LaravelGo):
					fmt.Fprintf(w, "A Laravel Go app; every request goes to the original. Port a route: a handler in go/app/handlers, a line in go/app/routes/api.go or web.go, `go build -o bin/%s .` in go/app, then %s app replay %s --build go/app/bin/%s (see go/app/AGENTS.md)\n", out.Binary, core.Name, repo, out.Binary)
				case out.Kind == string(frontdoor.Spring):
					fmt.Fprintf(w, "A Go server on net/http; every request goes to the original jar. Port a route: a handler and a line in go/app/routes/routes.go, `go build -o bin/%s .` in go/app, then %s app replay %s --build go/app/bin/%s (see go/app/AGENTS.md)\n", out.Binary, core.Name, repo, out.Binary)
				case len(out.Routes) == 0:
					fmt.Fprintf(w, "Every command runs the original. After a unit passes gate: %s app wire %s <unit> --command <name>\n", core.Name, repo)
				default:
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
	f.BoolVar(&library, "library", false, "treat the repository as a library even if it has a main: the front door is a Go module with the public API (found by default when nothing is recorded and there is no main and no server)")
	f.BoolVar(&laravelGo, "laravel-go", false, "for a recorded server: make go/app a Laravel Go application (go.laravel.com) whose router answers the ported routes and proxies the rest to the original")
	f.BoolVar(&springApp, "spring", false, "for a recorded Spring Boot server: make go/app a net/http server whose http.ServeMux answers the ported routes and proxies the rest to the original jar")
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
