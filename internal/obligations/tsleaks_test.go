package obligations_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// Ports of the reference's tests/obligations_ts_leaks.rs (tracked objects that pass from one file
// to another, end to end) and the TS tests of tests/obligations_surface.rs that need more than
// one detector.

const tsPackageModule = `{"name":"t","version":"1.0.0","type":"module"}`

// siteFiles is the sorted, de-duplicated files of the unenumerated sites of a family.
func siteFiles(l *obligations.Ledger, f obligations.Family) []string {
	seen := map[string]bool{}
	var out []string
	for _, u := range l.Unresolved {
		if u.Family != f {
			continue
		}
		file, _, _ := strings.Cut(u.Site, ":")
		if !seen[file] {
			seen[file] = true
			out = append(out, file)
		}
	}
	sort.Strings(out)
	return out
}

func reasonsOf(l *obligations.Ledger, f obligations.Family) []string {
	var out []string
	for _, u := range l.Unresolved {
		if u.Family == f {
			out = append(out, u.Reason)
		}
	}
	return out
}

func siteList(l *obligations.Ledger, f obligations.Family) [][2]string {
	var out [][2]string
	for _, u := range l.Unresolved {
		if u.Family == f {
			out = append(out, [2]string{u.Site, u.Reason})
		}
	}
	return out
}

func TestAnExportedProgramIsNamedInTheFileThatExtendsItAndFlaggedOnBothSides(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json":   tsPackageModule,
		"src/program.js": "import { Command } from \"commander\";\nexport const program = new Command();\nprogram.option(\"--root-flag\");\n",
		"src/cli.js":     "import { program } from \"./program.js\";\nprogram.command(\"build\").option(\"--watch\");\nprogram.parse();\n",
	}), core.LangTS)
	eqIDs(t, ids(l, obligations.Command), []string{"command:src/cli.js#build"}, "commands")
	eqIDs(t, ids(l, obligations.Flag), []string{"flag:src/cli.js#build/--watch", "flag:src/program.js#--root-flag"}, "flags")
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag} {
		eqIDs(t, siteFiles(l, f), []string{"src/cli.js", "src/program.js"}, string(f)+" site files")
		if !state(l, f).IsOpen() {
			t.Errorf("%s is %s", f, state(l, f))
		}
	}
}

func TestAProgramPassedToARegisterFunctionIsNamedWhereItIsExtended(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json": tsPackageModule,
		"src/cli.js":   "import { Command } from \"commander\";\nimport { register } from \"./sub.js\";\nconst program = new Command();\nregister(program);\nprogram.parse();\n",
		"src/sub.js":   "export function register(p) {\n  p.command(\"deploy\").option(\"--force\");\n}\n",
	}), core.LangTS)
	eqIDs(t, ids(l, obligations.Command), []string{"command:src/sub.js#deploy"}, "commands")
	eqIDs(t, ids(l, obligations.Flag), []string{"flag:src/sub.js#deploy/--force"}, "flags")
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag} {
		eqIDs(t, siteFiles(l, f), []string{"src/cli.js", "src/sub.js"}, string(f)+" site files")
		if !state(l, f).IsOpen() {
			t.Errorf("%s is %s", f, state(l, f))
		}
	}
}

func TestAnExportedEnvironmentIsASiteWhereItIsExportedAndNothingIsInventedElsewhere(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json":  tsPackageModule,
		"src/config.js": "export const env = process.env;\n",
		"src/alias.js":  "const e = process.env;\nexport { e };\n",
		"src/main.js":   "import { env } from \"./config.js\";\nimport { e } from \"./alias.js\";\nconsole.log(env.CROSS_FILE, e.OTHER);\n",
	}), core.LangTS)
	if got := ids(l, obligations.Env); len(got) != 0 {
		t.Errorf("env ids %v", got)
	}
	eqIDs(t, siteFiles(l, obligations.Env), []string{"src/alias.js", "src/config.js"}, "env site files")
	if !state(l, obligations.Env).IsOpen() {
		t.Errorf("env is %s", state(l, obligations.Env))
	}
}

func TestProcessHandedToAnotherModuleKeepsEnvCommandAndFlagOpen(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json": tsPackageModule,
		"src/main.js":  "import { boot } from \"./boot.js\";\nboot(process);\n",
		"src/boot.js":  "export function boot(p) { return p.env.HIDDEN + p.argv[2]; }\n",
	}), core.LangTS)
	for _, f := range []obligations.Family{obligations.Env, obligations.Command, obligations.Flag} {
		eqIDs(t, siteFiles(l, f), []string{"src/main.js"}, string(f)+" site files")
		if !state(l, f).IsOpen() {
			t.Errorf("%s is %s", f, state(l, f))
		}
	}
}

func TestAClientFromAnotherPackageIsNeverARoute(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json": tsPackageModule,
		"src/client.js": "import memjs from \"memjs\";\n" +
			"export function fetchUser(client, id) {\n" +
			"  client.get(\"/users/\" + id, (err, v) => v);\n" +
			"  client.get(\"/cache\", (err, v) => v);\n" +
			"}\n" +
			"export const shared = memjs.createClient();\n" +
			"shared.get(\"/session\", (err, v) => v);\n",
		"src/api.js": "import axios from \"axios\";\nexport const load = () => axios.get(\"/api\");\n",
	}), core.LangTS)
	if got := ids(l, obligations.Route); len(got) != 0 {
		t.Errorf("routes %v", got)
	}
	eqIDs(t, siteFiles(l, obligations.Route), []string{"src/client.js"}, "route site files")
	// The computed path may be a route: it stays a site, like the two literal paths. The fourth is
	// the memjs package itself, which the detector cannot classify.
	reasons := reasonsOf(l, obligations.Route)
	if len(reasons) != 4 {
		t.Errorf("want 4 reasons: %q", reasons)
	}
	if !anyHasPrefix(reasons, "package memjs is not one go-anything knows") {
		t.Errorf("reasons %q", reasons)
	}
	if !state(l, obligations.Route).IsOpen() {
		t.Errorf("route is %s", state(l, obligations.Route))
	}
}

func anyHasPrefix(list []string, prefix string) bool {
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func TestARouteOnARouterRequiredFromAnotherModuleIsListed(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json":  `{"name":"t","version":"1.0.0"}`,
		"src/router.js": "const express = require('express');\nmodule.exports = express.Router();\n",
		"src/routes.js": "const router = require('./router');\nrouter.delete('/items/:id', (req, res) => res.end());\n",
		"src/app.js": "const express = require('express');\nconst app = express();\nrequire('./routes');\n" +
			"app.get('/health', (req, res) => res.end());\napp.use(require('./router'));\napp.listen(3000);\n",
	}), core.LangTS)
	eqIDs(t, ids(l, obligations.Route), []string{"route:src/app.js#GET /health", "route:src/routes.js#DELETE /items/:id"}, "routes")
}

func TestAFileBasedRouteIsASiteAndTheFamilyApplies(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json":           `{"name":"t","version":"1.0.0"}`,
		"app/api/users/route.ts": "export async function GET() { return Response.json([]); }\n",
	}), core.LangTS)
	if got := ids(l, obligations.Route); len(got) != 0 {
		t.Errorf("routes %v", got)
	}
	if state(l, obligations.Route) != obligations.Unknown {
		t.Errorf("route is %s", state(l, obligations.Route))
	}
	got := siteList(l, obligations.Route)
	if len(got) != 1 || got[0][0] != "app/api/users/route.ts:1" || !strings.HasPrefix(got[0][1], "file-based route (") {
		t.Errorf("sites %v", got)
	}
}

func TestAPathMatchedByHandInAMiddlewareIsASite(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json": `{"name":"t","version":"1.0.0"}`,
		"src/server.js": "const Koa = require('koa');\nconst app = new Koa();\napp.use((ctx) => {\n" +
			"  if (ctx.path === '/ping') ctx.body = 'pong';\n});\napp.listen(3000);\n",
	}), core.LangTS)
	if !state(l, obligations.Route).IsOpen() {
		t.Errorf("route is %s", state(l, obligations.Route))
	}
	found := false
	for _, s := range siteList(l, obligations.Route) {
		if s == [2]string{"src/server.js:4", "the path is matched by hand"} {
			found = true
		}
	}
	if !found {
		t.Errorf("sites %v", siteList(l, obligations.Route))
	}
}

func TestAUIComponentOfAFileRoutedFrameworkIsNotARouteSite(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json": `{"name":"t","version":"1.0.0"}`,
		"src/links.ts": "import Link from 'next/link';\nexport const HomeLink = Link;\n",
	}), core.LangTS)
	if got := siteList(l, obligations.Route); len(got) != 0 {
		t.Errorf("sites %v", got)
	}
}
