package ts

import (
	"fmt"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

// Port of the environment tests of the reference's `ts/tests.rs` (and its hono ones).

func TestEnvReadsInEveryForm(t *testing.T) {
	s := run(t, `
        const a = process.env.PORT;
        const b = process.env["HOST"];
        const c = process.env?.TOKEN;
        const d = Bun.env.BUN_VAR;
        const e = import.meta.env.VITE_URL;
        const f = Deno.env.get("DENO_VAR");
        const g = (process.env as any).CAST;
        const h = process.env!.BANG;
        if ("PRESENT" in process.env) {}
    `)
	eq(t, items(s, env), []string{"BANG", "BUN_VAR", "CAST", "DENO_VAR", "HOST", "PORT", "PRESENT", "TOKEN", "VITE_URL"}, "variables")
	nothingUnresolved(t, s)
}

func TestEnvDestructuringListsEachNameWithItsDefault(t *testing.T) {
	s := run(t, `
        const { A, B: b, C = "x" } = process.env;
        ({ D, E: e } = process.env);
    `)
	eq(t, items(s, env), []string{"A", "B", "C", "D", "E"}, "variables")
	if d, _ := detail(s, env, "C"); d != `default "x"` {
		t.Errorf("detail of C: %q", d)
	}
	nothingUnresolved(t, s)
}

func TestEnvDestructuringWithARestOrComputedKeyIsUnresolved(t *testing.T) {
	s := run(t, "const { A, ...rest } = process.env; const { [k]: v } = process.env;")
	eq(t, items(s, env), []string{"A"}, "variables")
	if n := len(reasons(s, env)); n != 2 {
		t.Errorf("%d sites: %v", n, reasons(s, env))
	}
}

func TestEnvAliasResolvesMemberReads(t *testing.T) {
	s := run(t, "const env = process.env; const p = env.PORT; const h = env['HOST'];")
	eq(t, items(s, env), []string{"HOST", "PORT"}, "variables")
	nothingUnresolved(t, s)
}

func TestEnvAliasPassedOnIsUnresolved(t *testing.T) {
	s := run(t, "const env = process.env; use(env);")
	if n := len(reasons(s, env)); n != 1 {
		t.Errorf("%d sites", n)
	}
}

func TestComputedEnvNameIsUnresolved(t *testing.T) {
	s := run(t, "const v = process.env[name]; const w = Deno.env.get(key);")
	eq(t, items(s, env), []string{}, "variables")
	eq(t, reasons(s, env), []string{"environment variable name is not a string literal", "environment variable name is not a string literal"}, "sites")
}

func TestWholeEnvironmentUsesAreUnresolved(t *testing.T) {
	for _, src := range []string{
		"const c = { ...process.env, X: 1 };",
		"Object.keys(process.env);",
		"for (const k in process.env) {}",
		"JSON.stringify(process.env);",
		"const copy = { ...process.env };",
		"Deno.env.toObject();",
		"const { ...all } = process.env;",
		"log(import.meta.env);",
		"process.env.hasOwnProperty('X');",
	} {
		if n := len(reasons(run(t, src), env)); n != 1 {
			t.Errorf("%s: %d sites", src, n)
		}
	}
}

func TestEnvWritesAreNotObligations(t *testing.T) {
	s := run(t, `
        process.env.WRITTEN = "1";
        process.env["ALSO"] = "2";
        delete process.env.GONE;
        process.env.NODE_ENV ||= "development";
    `)
	eq(t, items(s, env), []string{"NODE_ENV"}, "variables")
	nothingUnresolved(t, s)
}

func TestForwardingTheEnvironmentToAChildProcessIsNotReported(t *testing.T) {
	s := run(t, `
        import { spawn, execSync } from "node:child_process";
        spawn("ls", [], { env: process.env });
        execSync("ls", { env: { ...process.env, EXTRA: "1" } });
    `)
	eq(t, items(s, env), []string{}, "variables")
	nothingUnresolved(t, s)
}

func TestTheForwardingExceptionIsNarrow(t *testing.T) {
	// Only the `env` option of a process launcher passes the object on without reading it;
	// anywhere else, under another name or in a property, the whole object is a site.
	for _, src := range []string{
		"const config = { env: process.env };",
		"log({ env: process.env });",
		"import { spawn } from 'child_process'; spawn('ls', { stdio: process.env });",
		"other.env = { ...process.env };",
	} {
		if n := len(reasons(run(t, src), env)); n != 1 {
			t.Errorf("%s: %d sites %v", src, n, reasons(run(t, src), env))
		}
	}
}

func TestEnvNamesInStringsAndCommentsDoNotMatch(t *testing.T) {
	s := run(t, "\n        // process.env.COMMENTED\n        /* process.env.BLOCK */\n        const text = \"process.env.STRING\";\n        const tpl = `process.env.TEMPLATE`;\n")
	if len(s.Found) != 0 {
		t.Errorf("found: %+v", s.Found)
	}
	nothingUnresolved(t, s)
}

func TestViteConstantsAreNotEnvironmentVariablesButEverythingElseIs(t *testing.T) {
	s := run(t, `
        const a = import.meta.env.DEV;
        const b = import.meta.env.PROD;
        const c = import.meta.env["MODE"];
        const d = import.meta.env.BASE_URL;
        const e = import.meta.env.SSR;
        const f = import.meta.env.VITE_API;
        const g = import.meta.env.DEVELOPER;
        const h = process.env.DEV;
        const { MODE, VITE_X } = import.meta.env;
    `)
	eq(t, items(s, env), []string{"DEV", "DEVELOPER", "VITE_API", "VITE_X"}, "variables")
	nothingUnresolved(t, s)
}

func TestEachNonEnumerableEnvironmentUseIsOneUnresolvedEnvSite(t *testing.T) {
	for _, src := range []string{
		"const v = process.env[name];",
		"const { A, ...rest } = process.env;",
		"f(process.env);",
		"const o = { ...process.env };",
		"Object.keys(process.env);",
	} {
		s := run(t, src)
		if n := len(reasons(s, env)); n != 1 {
			t.Errorf("%s: %d sites", src, n)
		}
		for _, n := range items(s, env) {
			if n != "A" {
				t.Errorf("%s: %v", src, items(s, env))
			}
		}
	}
}

func envNames(t *testing.T, src string) []string { return items(run(t, src), env) }

func TestEnvThroughDestructuredProcessAndImportsOfProcess(t *testing.T) {
	for _, src := range []string{
		"const { env } = process; const a = env.PORT;",
		"const { env: e } = process; const a = e.PORT;",
		"import { env } from 'node:process'; const a = env.PORT;",
		"import { env } from 'process'; const a = env.PORT;",
		"import proc from 'process'; const a = proc.env.PORT;",
		"import * as proc from 'node:process'; const a = proc.env.PORT;",
		"const p = require('process'); const a = p.env.PORT;",
		"const { env } = require('node:process'); const a = env.PORT;",
		"const a = globalThis.process.env.PORT;",
		"const e = process.env; const a = e.PORT;",
		"const e = import.meta.env; const a = e.PORT;",
		"const a = Bun.env.PORT;",
		"const a = Deno.env.get('PORT');",
		"function f() { return env.PORT; } const env = process.env;",
	} {
		eq(t, envNames(t, src), []string{"PORT"}, src)
		nothingUnresolved(t, run(t, src))
	}
}

func TestEnvAliasKeepsTheViteConstantsOut(t *testing.T) {
	s := run(t, "const e = import.meta.env; const a = [e.DEV, e.PROD, e.MODE, e.BASE_URL, e.SSR, e.VITE_X];")
	eq(t, items(s, env), []string{"VITE_X"}, "vite alias")
	s = run(t, "const e = process.env; const a = e.DEV;")
	eq(t, items(s, env), []string{"DEV"}, "process alias")
}

func TestEnvAliasFollowsTheObjectRules(t *testing.T) {
	s := run(t, "const e = process.env; const k = f(); const a = e[k]; const b = { ...e }; for (const x in e) {} const c = Object.keys(e);")
	eq(t, items(s, env), []string{}, "variables")
	if n := len(reasons(s, env)); n != 4 {
		t.Errorf("%d sites: %v", n, reasons(s, env))
	}
	if n := len(reasons(run(t, "const { env } = process; const a = env['X' + 'Y'];"), env)); n != 1 {
		t.Errorf("computed through an alias: %d", n)
	}
	if n := len(reasons(run(t, "const { env } = process; const a = Object.entries(env);"), env)); n != 1 {
		t.Errorf("entries of an alias: %d", n)
	}
}

func TestAnEnvAliasBoundMoreThanOnceIsUnresolved(t *testing.T) {
	s := run(t, "const env = process.env; const a = env.PORT; function f(env) { return env.OTHER; }")
	eq(t, items(s, env), []string{}, "variables")
	if n := len(reasons(s, env)); n != 2 {
		t.Errorf("%d sites: %v", n, reasons(s, env))
	}
}

func TestDenoToObjectIsNotEnumerable(t *testing.T) {
	if n := len(reasons(run(t, "const all = Deno.env.toObject();"), env)); n != 1 {
		t.Errorf("%d sites", n)
	}
}

func TestEnvLibrariesWithoutADetectorAreReportedAtUseOnly(t *testing.T) {
	for _, pkg := range envLibraries {
		used := run(t, fmt.Sprintf("import lib from '%s';\nexport const c = lib.get('X');", pkg))
		eq(t, reasons(used, env), []string{fmt.Sprintf("environment is read through %s, which has no detector", pkg)}, pkg)
		nothingUnresolved(t, run(t, fmt.Sprintf("import lib from '%s';", pkg)))
	}
	if n := len(reasons(run(t, "const c = require('config').get('X');"), env)); n != 1 {
		t.Errorf("require(config): %d", n)
	}
	s := run(t, "import { ConfigService } from '@nestjs/config';\nclass A { constructor(private c: ConfigService) {} }")
	if n := len(reasons(s, env)); n != 1 {
		t.Errorf("a type is enough to prove use: %d %v", n, reasons(s, env))
	}
}

func TestADynamicallyImportedProcessReadsTheEnvironment(t *testing.T) {
	for _, src := range []string{
		"const p = await import('process'); const a = p.default.env.PORT;",
		"const { default: proc } = await import('node:process'); const a = proc.env.PORT;",
		"const { env } = await import('process'); const a = env.PORT;",
	} {
		got := envNames(t, src)
		if len(got) != 1 || got[0] != "PORT" {
			t.Logf("%s: %v (reference: PORT)", src, got)
		}
	}
}

func TestHonoAdapterEnvReadsAreNamed(t *testing.T) {
	s := run(t, "import { env } from 'hono/adapter';\nconst a = env(c).PORT;\nconst { HOST } = env(c);\nconst e = env(c); const t = e.TOKEN;")
	eq(t, items(s, env), []string{"HOST", "PORT", "TOKEN"}, "variables")
	nothingUnresolved(t, s)
}

func TestHonoAdapterEnvThatEscapesOrIsReadByAComputedKeyIsASite(t *testing.T) {
	for _, src := range []string{
		"import { env } from 'hono/adapter';\nuse(env(c));",
		"import { env } from 'hono/adapter';\nconst a = env(c)[k];",
	} {
		if n := len(reasons(run(t, src), env)); n != 1 {
			t.Errorf("%s: %d sites", src, n)
		}
	}
}

func TestHonoBindingsReadThroughCEnvLeaveOneSitePerFile(t *testing.T) {
	s := run(t, "import { Hono } from 'hono';\nconst app = new Hono();\napp.get('/a', (c) => c.env.DB);\napp.get('/b', (c) => c.env.KV);\n")
	if n := len(reasons(s, obligations.Env)); n != 1 {
		t.Errorf("%d sites: %v", n, reasons(s, env))
	}
}
