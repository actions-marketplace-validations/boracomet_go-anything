package obligations_test

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// Port of the reference's tests/obligations_ts.rs: the TS/JS surface detector end to end, commands,
// flags, routes and environment variables read in example repositories.

func tsLedger(t *testing.T, name string) *obligations.Ledger {
	t.Helper()
	return build(t, fixture(name), core.LangTS)
}

func obligationOf(t *testing.T, l *obligations.Ledger, id string) obligations.Obligation {
	t.Helper()
	for _, o := range l.Obligations {
		if o.ID == id {
			return o
		}
	}
	t.Fatalf("no obligation %s in %v", id, ids(l, obligations.Command))
	return obligations.Obligation{}
}

func detailOf(o obligations.Obligation) string {
	if o.Detail == nil {
		return ""
	}
	return *o.Detail
}

func state(l *obligations.Ledger, f obligations.Family) obligations.Completeness {
	return family(l, f).Completeness
}

func sitePairs(l *obligations.Ledger, f obligations.Family) []string {
	var out []string
	for _, u := range l.Unresolved {
		if u.Family == f {
			out = append(out, u.Site+" | "+u.Reason)
		}
	}
	return out
}

func eqIDs(t *testing.T, got, want []string, what string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestACommanderAppListsEveryCommandFlagAndVariable(t *testing.T) {
	l := tsLedger(t, "ts-cli")
	if l.Shape != "cli" {
		t.Errorf("shape %s", l.Shape)
	}
	eqIDs(t, ids(l, obligations.Command), []string{"command:src/cli.ts#build", "command:src/cli.ts#serve"}, "commands")
	eqIDs(t, ids(l, obligations.Flag), []string{
		"flag:src/cli.ts#--no-color", "flag:src/cli.ts#--verbose",
		"flag:src/cli.ts#build/--out", "flag:src/cli.ts#build/--watch",
		"flag:src/cli.ts#serve/--host", "flag:src/cli.ts#serve/--port",
		// A positional is a flag named with its angle brackets.
		"flag:src/cli.ts#serve/<dir>",
	}, "flags")
	if d := detailOf(obligationOf(t, l, "flag:src/cli.ts#serve/<dir>")); d != "positional" {
		t.Errorf("positional detail %q", d)
	}
	eqIDs(t, ids(l, obligations.Env), []string{"env:NODE_ENV", "env:PORT", "env:TOOL_HOST"}, "env")
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Env} {
		if state(l, f) != obligations.Enumerated {
			t.Errorf("%s is %s", f, state(l, f))
		}
	}
	if len(l.Unresolved) != 0 {
		t.Errorf("sites: %v", l.Unresolved)
	}
}

func TestCommanderObligationsCarryTheirSiteAndDetail(t *testing.T) {
	l := tsLedger(t, "ts-cli")
	serve := obligationOf(t, l, "command:src/cli.ts#serve")
	if serve.Site != "src/cli.ts:11" || detailOf(serve) != "<dir>; alias s" {
		t.Errorf("serve: %s %q", serve.Site, detailOf(serve))
	}
	port := obligationOf(t, l, "flag:src/cli.ts#serve/--port")
	if port.Name != "--port" || port.Site != "src/cli.ts:14" || detailOf(port) != "-p <number>" {
		t.Errorf("port: %+v", port)
	}
	for id, site := range map[string]string{"flag:src/cli.ts#--verbose": "src/cli.ts:7", "flag:src/cli.ts#build/--watch": "src/cli.ts:21", "env:TOOL_HOST": "src/cli.ts:15"} {
		if got := obligationOf(t, l, id).Site; got != site {
			t.Errorf("%s at %s, want %s", id, got, site)
		}
	}
}

func TestACLIHasNoRoutesToList(t *testing.T) {
	l := tsLedger(t, "ts-cli")
	if len(ids(l, obligations.Route)) != 0 || state(l, obligations.Route) != obligations.NoneFound {
		t.Errorf("routes: %v %s", ids(l, obligations.Route), state(l, obligations.Route))
	}
}

func TestAnExpressAppWithADynamicPathIsPartialAndNamesTheSite(t *testing.T) {
	l := tsLedger(t, "ts-server")
	if l.Shape != "server" {
		t.Errorf("shape %s", l.Shape)
	}
	eqIDs(t, ids(l, obligations.Route), []string{
		"route:src/server.ts#DELETE /users/:id", "route:src/server.ts#GET /health",
		"route:src/server.ts#GET /users/:id", "route:src/server.ts#POST /users",
	}, "routes")
	if state(l, obligations.Route) != obligations.Partial {
		t.Errorf("route is %s", state(l, obligations.Route))
	}
	eqIDs(t, sitePairs(l, obligations.Route), []string{"src/server.ts:10 | route path is not a string literal"}, "route sites")
	param := obligationOf(t, l, "route:src/server.ts#GET /users/:id")
	if param.Site != "src/server.ts:7" || detailOf(param) != "getUser" {
		t.Errorf("param: %s %q", param.Site, detailOf(param))
	}
}

func TestAServerReadsItsEnvironmentAndHasNoCLISurface(t *testing.T) {
	l := tsLedger(t, "ts-server")
	eqIDs(t, ids(l, obligations.Env), []string{"env:API_PREFIX", "env:PORT", "env:STATUS_TEXT"}, "env")
	if state(l, obligations.Env) != obligations.Enumerated || state(l, obligations.Command) != obligations.NoneFound {
		t.Errorf("env %s, command %s", state(l, obligations.Env), state(l, obligations.Command))
	}
}

func TestRawArgvAndARawHTTPServerLeaveTheFamiliesUnknown(t *testing.T) {
	l := tsLedger(t, "ts-raw")
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Route} {
		if state(l, f) != obligations.Unknown {
			t.Errorf("%s is %s", f, state(l, f))
		}
	}
	eqIDs(t, sitePairs(l, obligations.Flag), []string{"src/main.js:3 | process.argv is read directly"}, "flag sites")
	eqIDs(t, sitePairs(l, obligations.Command), []string{"src/main.js:3 | process.argv is read directly"}, "command sites")
	eqIDs(t, sitePairs(l, obligations.Route), []string{
		"src/main.js:7 | requests are handled by a raw http server; routes cannot be enumerated",
		// `req.url === "/ping"` in the handler.
		"src/main.js:8 | the path is matched by hand",
	}, "route sites")
	if len(ids(l, obligations.Route)) != 0 {
		t.Errorf("routes: %v", ids(l, obligations.Route))
	}
}

func TestTheCLIFixtureReadsArgvByHandSoItsSurfaceIsUnknown(t *testing.T) {
	l := tsLedger(t, "ts-cli-argv")
	if l.Shape != "cli" || state(l, obligations.Flag) != obligations.Unknown || state(l, obligations.Command) != obligations.Unknown {
		t.Errorf("shape %s flag %s command %s", l.Shape, state(l, obligations.Flag), state(l, obligations.Command))
	}
	eqIDs(t, sitePairs(l, obligations.Flag), []string{"tcli.js:51 | process.argv is read directly"}, "flag sites")
	if len(ids(l, obligations.Command)) != 0 {
		t.Errorf("commands: %v", ids(l, obligations.Command))
	}
}

func TestTheHTTPFixtureIsARawServerThatReadsPort(t *testing.T) {
	l := tsLedger(t, "ts-http-raw")
	if l.Shape != "server" || state(l, obligations.Route) != obligations.Unknown {
		t.Errorf("shape %s route %s", l.Shape, state(l, obligations.Route))
	}
	eqIDs(t, sitePairs(l, obligations.Route), []string{"server.js:43 | requests are handled by a raw http server; routes cannot be enumerated"}, "route sites")
	eqIDs(t, ids(l, obligations.Env), []string{"env:PORT"}, "env")
	if obligationOf(t, l, "env:PORT").Site != "server.js:4" || state(l, obligations.Env) != obligations.Enumerated {
		t.Errorf("PORT: %s %s", obligationOf(t, l, "env:PORT").Site, state(l, obligations.Env))
	}
}

func TestRoutesMountedUnderAConstantOrAnArrayPrefixLeaveSites(t *testing.T) {
	// The finding: `GET /users` alone, no site, while the route is served under `/api/v1`,
	// `/admin` and `/staff`. The variables read by the shell and by a dynamically imported
	// `process` are obligations.
	l := tsLedger(t, "ts-mount")
	eqIDs(t, ids(l, obligations.Route), []string{"route:src/users.js#GET /users"}, "routes")
	// The router is mounted in another file: its path stays relative, and says so.
	if d := detailOf(obligationOf(t, l, "route:src/users.js#GET /users")); d != "relative to a mount prefix that was not read" {
		t.Errorf("detail %q", d)
	}
	if !state(l, obligations.Route).IsOpen() {
		t.Errorf("route is %s", state(l, obligations.Route))
	}
	eqIDs(t, sitePairs(l, obligations.Route), []string{
		`src/app.js:7 | routes are mounted under a prefix "/api/v1"; listed paths under it are relative`,
		`src/app.js:8 | routes are mounted under the prefixes "/admin", "/staff"; listed paths under them are relative`,
	}, "route sites")
	eqIDs(t, ids(l, obligations.Env), []string{"env:DATABASE_URL", "env:PORT"}, "env")
	if d := detailOf(obligationOf(t, l, "env:DATABASE_URL")); d != "expanded by a shell command" {
		t.Errorf("DATABASE_URL detail %q", d)
	}
	if got := sitePairs(l, obligations.Env); len(got) != 0 {
		t.Errorf("env sites: %v", got)
	}
}

func TestALocalClassExportedAsDefaultListsItsMethods(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json": `{"name":"d","main":"src/index.js"}`,
		"src/index.js": "class Client { get() {} put() {} }\nexport default Client;\n",
	}), core.LangTS)
	got := ids(l, obligations.Export)
	for _, id := range []string{"export:src/index.js#default", "export:src/index.js#default.get", "export:src/index.js#default.put"} {
		if !contains(got, id) {
			t.Errorf("%s: %v", id, got)
		}
	}
	if state(l, obligations.Export) != obligations.Complete {
		t.Errorf("export is %s", state(l, obligations.Export))
	}
}

func TestAClassAssignedToModuleExportsAndEvalLeaveTheExportsPartial(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json": `{"name":"c","main":"src/cjs.js"}`,
		"src/cjs.js":   "class Svc { run() {} }\nmodule.exports = Svc;\neval(\"exports.ev = 1\");\n",
	}), core.LangTS)
	if state(l, obligations.Export) != obligations.Partial {
		t.Errorf("export is %s", state(l, obligations.Export))
	}
	sites := sitePairs(l, obligations.Export)
	if !anyContains(sites, "`Svc` is exported by assignment") || !anyContains(sites, "evaluated from a string") {
		t.Errorf("sites: %v", sites)
	}
}
