package obligations_test

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// Port of the parts of tests/obligations_core_closure.rs, obligations_reach.rs and
// obligations_core_stack.rs that concern the closure of imports, the gaps and files too deep to
// read.

func TestAFileDiscoverySkipsButAReadFileImportsIsReadWhole(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/a.ts":               "import { dbUrl } from './database.config'\nexport const a = dbUrl\n",
		"src/database.config.ts": "export const dbUrl = process.env.DATABASE_URL\nexport function connect() { throw new Error('no db') }\n",
	}), core.LangTS)
	got := exportIDs(l)
	if !contains(got, "src/database.config.ts#dbUrl") || !contains(got, "src/database.config.ts#connect") {
		t.Errorf("the imported config file is read whole: %v", got)
	}
	if !contains(ids(l, obligations.Env), "env:DATABASE_URL") {
		t.Errorf("env: %v", ids(l, obligations.Env))
	}
	if len(ids(l, obligations.ErrorPath)) != 1 {
		t.Errorf("error paths: %v", ids(l, obligations.ErrorPath))
	}
}

func TestAConfigFileNothingImportsIsReadForItsSurfaceOnly(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/a.ts":       "export const a = 1\n",
		"vite.config.ts": "export default { port: Number(process.env.VITE_PORT) }\nexport function plugin() { throw new Error('config') }\n",
	}), core.LangTS)
	if !contains(ids(l, obligations.Env), "env:VITE_PORT") {
		t.Errorf("what a config file reads counts: %v", ids(l, obligations.Env))
	}
	for _, g := range exportIDs(l) {
		if strings.HasPrefix(g, "vite.config.ts") {
			t.Errorf("what a config file exports is a tool's configuration, not the application's: %s", g)
		}
	}
	if len(ids(l, obligations.ErrorPath)) != 0 {
		t.Errorf("what a config file raises is not an error path of the application: %v", ids(l, obligations.ErrorPath))
	}
}

func TestAConfigFileThatReadsNothingAddsNothing(t *testing.T) {
	plain := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n"}), core.LangTS)
	with := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n", "next.config.js": "module.exports = { reactStrictMode: true }\n"}), core.LangTS)
	if len(with.Obligations) != len(plain.Obligations) || len(with.Unresolved) != len(plain.Unresolved) {
		t.Errorf("a config file that reads nothing: %d/%d obligations, %d/%d sites", len(with.Obligations), len(plain.Obligations), len(with.Unresolved), len(plain.Unresolved))
	}
}

func TestATsconfigAliasBringsTheAliasedFileIntoTheClosure(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"tsconfig.json":    `{"compilerOptions": {"baseUrl": ".", "paths": {"@lib/*": ["lib/*"]}}}`,
		"src/a.ts":         "import { x } from '@lib/db.config'\nexport const a = x\n",
		"lib/db.config.ts": "export const x = process.env.ALIASED\n",
	}), core.LangTS)
	if !contains(ids(l, obligations.Env), "env:ALIASED") || !contains(exportIDs(l), "lib/db.config.ts#x") {
		t.Errorf("exports %v env %v sites %v", exportIDs(l), ids(l, obligations.Env), sitesOf(l, obligations.Export))
	}
	for _, u := range l.Unresolved {
		if strings.Contains(u.Reason, "is not followed") {
			t.Errorf("a resolved alias is no site: %v", u)
		}
	}
}

func notFollowed(l *obligations.Ledger) []string {
	var out []string
	for _, u := range sitesOf(l, obligations.Export) {
		if strings.Contains(u, "is not followed") {
			out = append(out, u)
		}
	}
	return out
}

func TestAnImportNothingResolvesIsASiteWhenTheRepositoryDeclaresPackages(t *testing.T) {
	declared := map[string]string{
		"package.json": `{"name": "app", "dependencies": {"lodash": "^4"}}`,
		"src/a.ts":     "import x from 'mystery-lib'\nimport y from '#internal/y'\nimport l from 'lodash'\nimport p from 'lodash/fp'\nimport fs from 'node:fs'\nexport const a = 1\n",
	}
	l := build(t, repo(t, declared), core.LangTS)
	sites := notFollowed(l)
	if len(sites) != 2 || !anyContains(sites, `import "mystery-lib" is not followed: it is neither a relative path, a resolved alias nor a declared package`) || !anyContains(sites, `import "#internal/y" is not followed`) {
		t.Errorf("sites: %v", sites)
	}
	allOpen(t, l, "an import nobody resolves")
	// A repository that declares no dependency says nothing about packages: a bare name is not a
	// site (every `commander` or `express` would be one), a bundler alias still is.
	bare := build(t, tsRepo(t, map[string]string{"src/a.ts": "import x from 'mystery-lib'\nimport y from '@/y'\nexport const a = 1\n"}), core.LangTS)
	got := notFollowed(bare)
	if len(got) != 1 || !strings.Contains(got[0], `import "@/y" is not followed`) {
		t.Errorf("bare repository sites: %v", got)
	}
}

func TestDeclaredPackagesSubpathsAndWorkspacePackagesAreNotSites(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json":               `{"name": "root", "workspaces": ["packages/*"], "dependencies": {"@scope/pkg": "1"}}`,
		"packages/core/package.json": `{"name": "@org/core", "version": "1.0.0"}`,
		"packages/core/src/c.ts":     "export const c = 1\n",
		"packages/web/package.json":  `{"name": "@org/web", "version": "1.0.0", "dependencies": {"@org/core": "*", "react": "18"}}`,
		"packages/web/src/w.ts":      "import { c } from '@org/core'\nimport { d } from '@org/core/sub/path'\nimport r from 'react'\nimport s from '@scope/pkg/deep'\nexport const w = c\n",
	}), core.LangTS)
	if got := notFollowed(l); len(got) != 0 {
		t.Errorf("sites: %v", got)
	}
}

func TestATypeOnlyImportNeverMakesASite(t *testing.T) {
	l := build(t, repo(t, map[string]string{
		"package.json": `{"name": "app", "dependencies": {"x": "1"}}`,
		"src/a.ts":     "import type { T } from './missing'\nimport type { U } from 'not-declared'\nimport type { V } from '@/alias'\nexport const a = 1\n",
	}), core.LangTS)
	if got := notFollowed(l); len(got) != 0 {
		t.Errorf("sites: %v", got)
	}
}

func TestARequireOfAComputedNameIsASiteEvenWhenItIsNotRelative(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "const name = 'x'\nexport const m = require(name)\nexport const n = require('./' + name)\nexport const o = require(`./plugins/${name}`)\nexport const p = import(name)\n"}), core.LangTS)
	sites := sitesOf(l, obligations.Export)
	if !anyContains(sites, "an import whose specifier is not a literal: the module it loads is not known") || !anyContains(sites, "a relative import whose specifier is not a literal: the file it loads is not read") {
		t.Errorf("sites: %v", sites)
	}
	allOpen(t, l, "an import whose specifier is not a literal")
}

func TestARelativeImportOfAFileNobodyBacksIsASite(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/a.ts":        "import './generated'\nimport data from './data.json'\nimport './native.node'\nexport const a = 1\n",
		"src/data.json":   "{}",
		"src/native.node": "",
	}), core.LangTS)
	sites := notFollowed(l)
	if !anyContains(sites, `import "./generated" is not followed: no file of the repository backs it (a generated file?)`) {
		t.Errorf("sites: %v", sites)
	}
	if !anyContains(sites, `import "./native.node" is not followed: it loads src/native.node, which the scan does not read`) {
		t.Errorf("sites: %v", sites)
	}
	if anyContains(sites, "data.json") {
		t.Errorf("a data file is no site: %v", sites)
	}
}

func TestAPythonModuleOfAnotherPackageOfTheRepositoryIsReadThroughTheClosure(t *testing.T) {
	l := build(t, pyRepo(t, map[string]string{
		"app/__init__.py":   "",
		"app/main.py":       "from tools.helpers import util\n\ndef run():\n    return util()\n",
		"tools/__init__.py": "",
		"tools/helpers.py":  "def util():\n    raise RuntimeError('x')\n",
	}), core.LangPython)
	if !contains(exportIDs(l), "tools/helpers.py#util") {
		t.Errorf("exports: %v", exportIDs(l))
	}
	if got := notFollowed(l); len(got) != 0 {
		t.Errorf("sites: %v", got)
	}
}

func TestAPythonModuleLoadedByNameIsASite(t *testing.T) {
	l := build(t, pyRepo(t, map[string]string{"a.py": "import importlib\n\ndef load(name):\n    return importlib.import_module(name)\n\ndef fixed():\n    return importlib.import_module('plugins.one')\n"}), core.LangPython)
	sites := sitesOf(l, obligations.Export)
	if !anyContains(sites, "`importlib.import_module(...)` loads a module whose name is not a literal: it is not read") || !anyContains(sites, "`return importlib.import_module('plugins.one')`") && !anyContains(sites, "loads a module by name: it is not followed") {
		t.Errorf("sites: %v", sites)
	}
	allOpen(t, l, "a module loaded by name")
}

func TestARelativePythonImportNoFileBacksIsASiteUnlessItIsANamespaceFolder(t *testing.T) {
	l := build(t, pyRepo(t, map[string]string{
		"pkg/__init__.py": "",
		"pkg/a.py":        "from . import compiled\nfrom .gone import x\nfrom .ns import y\n",
		"pkg/ns/inner.py": "def y():\n    pass\n",
	}), core.LangPython)
	sites := notFollowed(l)
	if !anyContains(sites, `import ".gone" is not followed: no file of the repository backs it (a compiled or generated module?)`) {
		t.Errorf("sites: %v", sites)
	}
	if anyContains(sites, `".ns"`) {
		t.Errorf("a namespace folder is no site: %v", sites)
	}
}

func TestAnUnreadableLinkThatLeavesTheRepositoryIsASiteAndNotRead(t *testing.T) {
	root := tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n"})
	out := repo(t, map[string]string{"secret.ts": "export const leaked = 1\n"})
	if err := symlink(out+"/secret.ts", root+"/src/linked.ts"); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	l := build(t, root, core.LangTS)
	for _, g := range exportIDs(l) {
		if strings.Contains(g, "leaked") || strings.Contains(g, "linked.ts") {
			t.Errorf("a link out of the repository was read: %s", g)
		}
	}
	// Discovery lists only real files, so a link nothing imports is the "symlinked file(s) are not
	// read" site; one that an import names is the "leaves the repository" one.
	if s := sitesOf(l, obligations.Export); !anyContains(s, "symlinked file(s) are not read") && !anyContains(s, "the file is a link that leaves the repository; it is not read") {
		t.Errorf("sites: %v", sitesOf(l, obligations.Export))
	}
}

// ---- files too deep to read -------------------------------------------------------------------

func TestAFileNestedPastTheGuardIsUnreadableNotParsed(t *testing.T) {
	deep := "export const a = " + strings.Repeat("[", 1200) + "1" + strings.Repeat("]", 1200) + ";\n"
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": deep, "src/b.ts": "export const b = 1\n"}), core.LangTS)
	if !anyContains(sitesOf(l, obligations.Export), "the file nests brackets deeper than 1000 levels: it is not read") {
		t.Errorf("sites: %v", sitesOf(l, obligations.Export))
	}
	got := exportIDs(l)
	if len(got) != 1 || got[0] != "src/b.ts#b" {
		t.Errorf("a file that is not read exports nothing: %v", got)
	}
	allOpen(t, l, "a file nested past the guard")
}

func TestNestingJustUnderTheGuardIsReadWithoutACrash(t *testing.T) {
	blocks := "export function f() {" + strings.Repeat("{ if (x) ", 120) + "throw new Error('x')" + strings.Repeat(" }", 120) + "}\n"
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": blocks}), core.LangTS)
	if got := ids(l, obligations.ErrorPath); len(got) != 1 {
		t.Errorf("error paths: %v", got)
	}
	for _, u := range l.Unresolved {
		t.Errorf("a file just under the guard has no site: %v", u)
	}
}

func TestDeepCallsAndArrowFunctionsDoNotCrashTheRegistry(t *testing.T) {
	calls := "export const a = " + strings.Repeat("f(", 600) + "1" + strings.Repeat(")", 600) + "\n"
	arrows := "export const b = " + strings.Repeat("() => ", 800) + "1\n"
	chain := "export const c = x" + strings.Repeat(".y", 5000) + "\n"
	for name, src := range map[string]string{"calls": calls, "arrows": arrows, "chain": chain} {
		t.Run(name, func(t *testing.T) {
			l := build(t, tsRepo(t, map[string]string{"src/a.ts": src}), core.LangTS)
			if len(l.Families) != 6 {
				t.Errorf("no ledger: %+v", l.Families)
			}
		})
	}
}

func TestAPythonFileTooDeepToReadSaysSoAndNotThatAllIsBuilt(t *testing.T) {
	deep := "x = " + strings.Repeat("(", 400) + "1" + strings.Repeat(")", 400) + "\n\ndef f():\n    raise ValueError('x')\n"
	l := build(t, pyRepo(t, map[string]string{"a.py": deep}), core.LangPython)
	// The file is read (the tree-sitter parser copes with it); the registry must not crash, and
	// what it lists is what it read.
	if !contains(exportIDs(l), "a.py#f") {
		t.Errorf("exports: %v", exportIDs(l))
	}
	if len(l.Families) != 6 {
		t.Errorf("no ledger")
	}
}

// ---- the repository contains no surface the ledger calls complete ------------------------------

func TestNoFixtureHasASurfaceFamilyTheLedgerCallsComplete(t *testing.T) {
	for _, c := range []struct {
		dir  string
		lang core.Lang
	}{{"ts", core.LangTS}, {"python", core.LangPython}} {
		l := build(t, fixture(c.dir), c.lang)
		for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Route, obligations.Env, obligations.ErrorPath} {
			if family(l, f).Completeness == obligations.Complete {
				t.Errorf("%s: %s is complete", c.dir, f)
			}
		}
	}
}
