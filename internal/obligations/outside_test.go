package obligations

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// effects are the calls with an effect in a source, `owner:line effect call`, for every function
// that is not called `unused...`.
func effects(runs fileCalls, effect func(call) (Effect, bool)) []string {
	var roots []string
	for _, c := range runs.calls {
		if !strings.HasPrefix(c.owner, "unused") {
			roots = append(roots, c.owner)
		}
	}
	out := []string{}
	for _, o := range outsideCalls("a", runs.calls, reachedFrom(runs.calls, roots), effect) {
		out = append(out, fmt.Sprintf("%s:%d %s: %s", o.Owner, o.Line, o.Effect.Words(), o.Call))
	}
	return out
}

func tsEffects(source string) []string { return effects(readTSCalls("a.ts", []byte(source)), tsEffect) }
func pyEffects(source string) []string { return effects(readPythonCalls([]byte(source)), pyEffect) }

const (
	aFile    = "changes a file"
	aNetwork = "uses the network"
	aProgram = "starts or signals a program"
)

func wantEffects(t *testing.T, got []string, source string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s\n got %q\nwant %q", source, got, want)
	}
}

func TestTypeScriptCallsAreFollowedThroughTheImports(t *testing.T) {
	for _, c := range []struct{ source, effect, call string }{
		{"import { appendFileSync } from 'node:fs'\nexport function f(a: string) { appendFileSync('x', a) }", aFile, "fs.appendFileSync"},
		{"import { writeFile as save } from 'fs/promises'\nexport const f = async (a: string) => { await save('x', a) }", aFile, "fs/promises.writeFile"},
		{"import fs from 'fs'\nexport function f(a: string) { fs.promises.writeFile('x', a) }", aFile, "fs.promises.writeFile"},
		{"import * as fs from 'fs'\nexport function f(a: string) { const { rmSync } = fs; rmSync(a) }", aFile, "fs.rmSync"},
		{"const { writeFileSync: w } = require('fs')\nexports.f = function (a) { w('x', a) }", aFile, "fs.writeFileSync"},
		{"import fs = require('fs')\nexport function f(a: string) { fs.rmSync(a) }", aFile, "fs.rmSync"},
		{"import fs from 'fs'\nexport function f(a: string) { return fs.openSync(a, 'a') }", aFile, "fs.openSync"},
		{"import { execFileSync } from 'child_process'\nexport function f(a: string) { return execFileSync(a) }", aProgram, "child_process.execFileSync"},
		{"import https from 'https'\nexport function f(a: string) { https.get(a) }", aNetwork, "https.get"},
		{"export async function f(a: string) {\n return (await fetch(a)).status }", aNetwork, "fetch"},
		{"export async function f(a: string) {\n return globalThis.fetch(a) }", aNetwork, "fetch"},
		{"export function f(a: string) {\n return new WebSocket(a) }", aNetwork, "WebSocket"},
		{"import axios from 'axios'\nexport function f(a: string) { return axios.post(a) }", aNetwork, "axios.post"},
		{"import fs from 'fs'\nexport function f(a: string) { return fs.mkdtempSync(a) }", aFile, "fs.mkdtempSync"},
		{"import fs from 'fs'\nexport function f(a: [string, string]) { return fs.openSync(...a, 'r') }", aFile, "fs.openSync"},
		{"export function f(a: string) {\n return new Deno.Command(a) }", aProgram, "Deno.Command"},
	} {
		wantEffects(t, tsEffects(c.source), c.source, "f:2 "+c.effect+": "+c.call)
	}
}

func TestTypeScriptNamesThatAreNotTheModuleAreQuiet(t *testing.T) {
	for _, source := range []string{
		"function appendFileSync(a: string) { return a }\nexport function f(a: string) { return appendFileSync(a) }",
		"import { appendFileSync } from './mine'\nexport function f(a: string) { return appendFileSync(a) }",
		"import { appendFileSync } from 'fs'\nexport function f(appendFileSync: (a: string) => string) { return appendFileSync('a') }",
		"export function f(a: string) { /* fs.writeFileSync('x', a) */ return 'fetch(a)' + a }",
		"export function f(fetch: (a: string) => string) { return fetch('a') }",
		"import fs from 'fs'\nexport function f(a: string) { return fs.readFileSync(a, 'utf8') + fs.existsSync(a) + fs.openSync(a, 'r') }",
		"import { open } from './door'\nexport function f(a: string) { return open(a, 'w') }",
	} {
		wantEffects(t, tsEffects(source), source)
	}
}

func TestPythonCallsAreFollowedThroughTheImports(t *testing.T) {
	for _, c := range []struct{ source, effect, call string }{
		{"def f(a):\n    with open('x', 'a') as h: h.write(a)\n", aFile, "open"},
		{"def f(a):\n    return open(a, mode='w')\n", aFile, "open"},
		{"def f(a, m):\n    return open(a, m)\n", aFile, "open"},
		{"import os\ndef f(a): os.remove(a)\n", aFile, "os.remove"},
		{"from shutil import rmtree as rm\ndef f(a): rm(a)\n", aFile, "shutil.rmtree"},
		{"from pathlib import Path\ndef f(a): Path('x').write_text(a)\n", aFile, "pathlib.write_text"},
		{"from pathlib import Path\ndef f(a): Path(a).open('w')\n", aFile, "pathlib.open"},
		{"import subprocess as sp\ndef f(a): return sp.run([a])\n", aProgram, "subprocess.run"},
		{"import requests\ndef f(a): return requests.post(a).text\n", aNetwork, "requests.post"},
		{"from urllib import request\ndef f(a): return request.urlopen(a)\n", aNetwork, "urllib.request.urlopen"},
	} {
		wantEffects(t, pyEffects(c.source), c.source, "f:2 "+c.effect+": "+c.call)
	}
}

func TestPythonNamesThatAreNotTheModuleAreQuiet(t *testing.T) {
	for _, source := range []string{
		"def open(a, m):\n    return a\n\ndef f(a):\n    return open(a, 'w')\n",
		"from door import open\ndef f(a):\n    return open(a, 'w')\n",
		"def f(a):\n    # open(a, 'w')\n    return 'open(a, \"w\")' + a\n",
		"def f(a):\n    return open(a).read() + open(a, 'rb').read()\n",
		"import requests\ndef f(requests):\n    return requests.get('a')\n",
		"def f(os):\n    return os.remove('a')\n",
		"from pathlib import Path\ndef f(door):\n    door.unlink()\n    return door.open('w')\n",
		"def f(a):\n    open = a.opener\n    return open(a, 'w')\n",
		"from pathlib import Path\ndef f(a):\n    return Path(a).name + Path('x').read_text()\n",
		"class Door:\n    def open(self, a, m):\n        return a\n\ndef f(a):\n    return Door().open(a, 'w')\n",
	} {
		wantEffects(t, pyEffects(source), source)
	}
}

func TestAHelperCountsWhenAnExportReachesIt(t *testing.T) {
	source := "import { rmSync } from 'fs'\nfunction unused(a: string) { rmSync(a) }\nfunction gone(a: string) { rmSync(a) }\nfunction middle(a: string) { gone(a) }\nexport function f(a: string[]) { a.forEach(middle) }\n"
	calls := readTSCalls("a.ts", []byte(source)).calls
	found := outsideCalls("a.ts", calls, reachedFrom(calls, []string{"f"}), tsEffect)
	if len(found) != 1 || found[0].Owner != "gone" || found[0].Line != 3 {
		t.Errorf("%+v", found)
	}
	class := "import { rmSync } from 'fs'\nexport class Box {\n  get(a: string) { return this.drop(a) }\n  private drop(a: string) { rmSync(a) }\n}\n"
	calls = readTSCalls("a.ts", []byte(class)).calls
	if !reachedFrom(calls, []string{"Box.get"})["Box.drop"] {
		t.Errorf("%+v", calls)
	}
}

func TestANameInAnInnerScopeDoesNotHideTheModuleOutsideIt(t *testing.T) {
	for _, source := range []string{
		"import fs from 'fs'\nexport function f(a: string) { { const fs = 1; void fs }\n fs.rmSync(a) }",
		"import fs from 'fs'\nexport function f(a: string) { for (const fs of []) { void fs }\n fs.rmSync(a) }",
		"import fs from 'fs'\nexport function f(a: string) { try { a } catch (fs) { void fs }\n fs.rmSync(a) }",
		"import fs from 'fs'\nexport function f(a: string) { switch (a) { case 'x': let fs; }\n fs.rmSync(a) }",
		"import fs from 'fs'\nexport function f(a: string) {\n switch (fs.rmSync(a)) { case undefined: let fs; } }",
	} {
		wantEffects(t, tsEffects(source), source, "f:3 "+aFile+": fs.rmSync")
	}
	hidden := "import fs from 'fs'\nexport function f(a: any) { if (a) { var fs = a.door }\n fs.rmSync(a) }"
	wantEffects(t, tsEffects(hidden), hidden)
	for _, source := range []string{
		"import os\ndef f(a):\n    def g():\n        os = a\n        return os\n    os.remove(a)\n",
		"import os\ndef g():\n    import door as os\n    return os\n\ndef f(a): os.remove(a)\n",
		"def f(a):\n    import os\n    g = lambda os: os\n\n\n    os.remove(a)\n",
		"import os\nclass C:\n    os = 1\n    def f(self, a):\n\n        os.remove(a)\n",
	} {
		if got := pyEffects(source); len(got) != 1 || !strings.HasSuffix(got[0], ": os.remove") {
			t.Errorf("%s: %q", source, got)
		}
	}
}

func TestDenoOpenWritesOnlyWithOptionsThatCanWrite(t *testing.T) {
	for options, writes := range map[string]bool{
		"": false, ", { read: true }": false, ", { write: false }": false, ", { write: true }": true,
		", { append: true }": true, ", { flags: 'a' }": true, ", options": true, ", { ...options }": true,
	} {
		for _, name := range []string{"open", "openSync"} {
			source := fmt.Sprintf("export function f(a: string, options: object) {\n return Deno.%s(a%s) }", name, options)
			var want []string
			if writes {
				want = []string{"f:2 " + aFile + ": Deno." + name}
			}
			wantEffects(t, tsEffects(source), source, want...)
		}
	}
}

func TestAMethodCalledOnANewObjectIsReached(t *testing.T) {
	py := readPythonCalls([]byte("import os\nclass Box:\n    def drop(self, a): os.remove(a)\n\ndef f(a): Box().drop(a)\n")).calls
	if !reachedFrom(py, []string{"f"})["Box.drop"] {
		t.Errorf("%+v", py)
	}
	ts := readTSCalls("a.ts", []byte("import { rmSync } from 'fs'\nclass Box { drop(a: string) { rmSync(a) } }\nexport function f(a: string) { new Box().drop(a) }\n")).calls
	if !reachedFrom(ts, []string{"f"})["Box.drop"] {
		t.Errorf("%+v", ts)
	}
}

func TestAClassExportedUnderAnotherNameBringsItsMethods(t *testing.T) {
	runs := readTSCalls("a.ts", []byte("class Inner {\n  get() { throw new Error('x') }\n}\nexport { Inner as Box }\nexport default Inner\n"))
	for _, name := range []string{"Box", "default"} {
		roots, missing := runs.roots([]ported{{name, 1, true}})
		if !reflect.DeepEqual(roots, []string{"Inner.get"}) || missing != nil {
			t.Errorf("%s: %q, missing %q", name, roots, missing)
		}
	}
	if roots, missing := runs.roots([]ported{{"Gone", 1, true}}); roots != nil || !reflect.DeepEqual(missing, []string{"Gone"}) {
		t.Errorf("%q, missing %q", roots, missing)
	}
	runs = readTSCalls("a.ts", []byte("function api() { throw new Error('a') }\nfunction impl() { throw new Error('b') }\nexport { impl as api }\n"))
	if roots, _ := runs.roots([]ported{{"api", 2, false}}); !reflect.DeepEqual(roots, []string{"impl"}) {
		t.Errorf("%q", roots)
	}
}

// The names the calls are found under are the ones the registry gives the errors: a function a
// module exports without a name is `default` in both.
func TestTheFunctionAModuleExportsWithoutANameIsDefault(t *testing.T) {
	for file, sources := range map[string][]string{
		"a.cjs": {
			"module.exports = function (s) { throw new TypeError('rare one') }\n",
			"exports = module.exports = function (s) { throw new TypeError('rare one') }\n",
			"module.exports = async (s) => { throw new TypeError('rare one') }\n",
		},
		"a.mjs": {
			"export default function (s) { throw new TypeError('rare one') }\n",
			"export default (s) => { throw new TypeError('rare one') }\n",
		},
	} {
		for _, source := range sources {
			facts := readTS(file, []byte(source))
			if len(facts.Raises) != 1 || facts.Raises[0].Owner != "default" {
				t.Errorf("%s: %+v", source, facts.Raises)
			}
			if roots, missing := readTSCalls(file, []byte(source)).roots([]ported{{"default", 1, false}}); len(roots) != 1 || missing != nil {
				t.Errorf("%s: %q, missing %q", source, roots, missing)
			}
		}
	}
}
