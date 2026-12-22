package enable

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
)

func init() { Switches.Register(core.LangTS, tsSwitch{}) }

// tsSwitch rebinds a TS/JS file's function declarations to index.cjs.
type tsSwitch struct{}

func (tsSwitch) Declared(text, name string) bool {
	pattern := `(?m)^\s*(export\s+)?(default\s+)?(async\s+)?function\s*\*?\s*` + regexp.QuoteMeta(name) + `\s*[<(]`
	return regexp.MustCompile(pattern).MatchString(text)
}

func (tsSwitch) Block(r *resolved, dir, file, base string, names []string) (string, block.Lang) {
	return jsBlock(r, dir, file, base, names), block.JS
}

func (tsSwitch) SwitchedOn(blk, variable, name string) bool {
	// The left side is the function's name in the file, which the export's need not be.
	return assigned(blk, "= "+variable+"."+name)
}

func (tsSwitch) Probe(ctx context.Context, r *resolved, names []string) (*exec.Cmd, string) {
	module := filepath.Join(r.dir, "index.cjs")
	args := append([]string{"-e", nodeProbe, module, codegen.LibName(r.m)}, names...)
	return exec.CommandContext(ctx, "node", args...), module
}

// isESM says whether a JS file is an ES module, which decides where the block finds its own
// folder (`import.meta.dirname` or `__dirname`).
func isESM(file, text string) bool {
	if strings.HasSuffix(file, ".cjs") || strings.HasSuffix(file, ".cts") {
		return false
	}
	if strings.HasSuffix(file, ".mjs") || strings.HasSuffix(file, ".mts") {
		return true
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "import ") || strings.HasPrefix(line, "export ") {
			return true
		}
	}
	return false
}

func jsString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}

// jsBlock is the block of a TS/JS file. It names the wrapper `index.cjs` by a path relative to the
// file, loads it through `process.getBuiltinModule` (no import to add to the file), and checks
// that the library and koffi are there (the WebAssembly module alone for a wasm bridge), because
// the wrapper loads both on its first call: a module that cannot load must fall back now, not on
// the first call a caller makes.
func jsBlock(r *resolved, dir, file, base string, names []string) string {
	start, end := markers("//", r, dir)
	rel := relative(dir, filepath.Join(r.dir, "index.cjs"))
	here := "__dirname"
	if isESM(file, base) {
		here = "import.meta.dirname"
	}
	variable := "__goAnything_" + block.Ident(r.m.ModuleName)
	lib := codegen.LibName(r.m)
	libs := fmt.Sprintf("['lib%s.dylib', 'lib%s.so', '%s.dll']", lib, lib, lib)
	koffi := "req.resolve('koffi'); "
	if r.m.Kind == core.BridgeWasm {
		// The WebAssembly module of a wasm bridge, which index.cjs runs with Node alone.
		libs, koffi = fmt.Sprintf("['%s.wasm']", lib), ""
	}
	assign := make([]string, len(names))
	for i, n := range names {
		assign[i] = localName(file, base, n) + " = " + variable + "." + n
	}
	return fmt.Sprintf("%s\n"+
		"// @ts-ignore\n"+
		"const %s = ((p) => p && p.env.%s !== 'old' && p.env.%s !== 'original' && (() => { try { const m = p.getBuiltinModule('node:module'); const fs = p.getBuiltinModule('node:fs'); const path = p.getBuiltinModule('node:path'); const at = path.join(%s, %s); const built = path.join(path.dirname(at), 'build'); if (!%s.some((f) => fs.existsSync(path.join(built, f)))) throw new Error('no built Go library in ' + built); const req = m.createRequire(at); %sreturn req(at) } catch (e) { if (p.env.%s === 'new') throw e } })())(globalThis.process)\n"+
		"// @ts-ignore\n"+
		"if (%s) { %s }\n"+
		"%s\n",
		start, variable, "GO_ANYTHING_MODE", block.KillSwitch(r.m.ModuleName), here, jsString(rel), libs, koffi, "GO_ANYTHING_MODE",
		variable, strings.Join(assign, "; "), end)
}

// assigned reports whether blk holds the complete generated assignment: the characters on either
// side must not be part of a longer name, so `sum_sum = ...sum_sum` does not also count as an
// assignment of `sum`.
func assigned(blk, assign string) bool {
	word := func(c rune) bool {
		return c == '_' || c == '$' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	}
	for from := 0; from < len(blk); {
		at := strings.Index(blk[from:], assign)
		if at < 0 {
			return false
		}
		start := from + at
		end := start + len(assign)
		before := rune(-1)
		if start > 0 {
			before = lastRune(blk[:start])
		}
		after := rune(-1)
		if end < len(blk) {
			after = firstRune(blk[end:])
		}
		if (before < 0 || !word(before)) && (after < 0 || !word(after)) {
			return true
		}
		// Step over one whole character: a rejected match can start inside a multibyte name.
		from = start + max(1, len(string(firstRune(blk[start:]))))
	}
	return false
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return -1
}

func lastRune(s string) rune {
	r := rune(-1)
	for _, c := range s {
		r = c
	}
	return r
}

// nodeProbe: argv[1] is the module, argv[2] the library's name, the rest the functions it must
// provide. The block loads the module through `process.getBuiltinModule`, which older Nodes
// lack; there the block's own `catch` would hide the failure.
const nodeProbe = `if (typeof process.getBuiltinModule !== 'function') { console.error('this Node has no process.getBuiltinModule (Node 20.16 or 22.3 and later), which the switched-on block loads the module with'); process.exit(3) }
const fs = require('node:fs'), path = require('node:path'), file = process.argv[1], lib = process.argv[2]
const built = path.join(path.dirname(file), 'build')
if (!['lib' + lib + '.dylib', 'lib' + lib + '.so', lib + '.dll', lib + '.wasm'].some((f) => fs.existsSync(path.join(built, f)))) { console.error('no built Go library in ' + built); process.exit(4) }
const wasm = fs.existsSync(path.join(built, lib + '.wasm'))
let m
try { if (!wasm) require.resolve('koffi', { paths: [path.dirname(file)] }); m = require(file) } catch (e) { console.error('cannot load ' + file + ': ' + (e && e.message)); process.exit(4) }
const missing = process.argv.slice(3).filter((n) => typeof m[n] !== 'function')
if (missing.length) { console.error('the module does not provide ' + missing.join(', ')); process.exit(5) }`
