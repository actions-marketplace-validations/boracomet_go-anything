package codegen

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// jsReserved are the words JavaScript lets a property be named but not a function (`exports.delete`,
// and `default`, the name of the function a whole CommonJS module is).
var jsReserved = wordSet(`arguments await break case catch class const continue debugger default delete do else
	enum eval export extends false finally for function if implements import in instanceof interface let new null
	package private protected public return static super switch this throw true try typeof undefined var void
	while with yield`)

// jsAmbient are the names index.cjs takes from Node and JavaScript: a function of that name at the
// top of the file would hide them from the wrapper itself.
var jsAmbient = wordSet(`Array ArrayBuffer Atomics BigInt Buffer DataView Date Error EvalError
	FinalizationRegistry Float64Array Infinity Int32Array JSON Map Math NaN Number Object Promise Proxy RangeError
	ReferenceError Set SharedArrayBuffer String Symbol SyntaxError TypeError URIError Uint8Array WebAssembly
	__dirname __filename exports globalThis module process require`)

func wordSet(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

var (
	jsTopLevel   = regexp.MustCompile(`(?m)^(?:const|let|var|class|(?:async )?function) ([\p{L}_$][\p{L}\p{N}_$]*)`)
	jsIdentifier = regexp.MustCompile(`^[\p{L}_$][\p{L}\p{N}_$]*$`)
)

// jsFunctionNames gives every exported function the name it has inside index.cjs: its own, or
// another one when JavaScript reserves it or the wrapper uses it already (runtime is the
// wrapper's text without the functions).
func jsFunctionNames(m *core.Manifest, runtime string) map[string]string {
	taken := map[string]bool{}
	for _, hit := range jsTopLevel.FindAllStringSubmatch(runtime, -1) {
		taken[hit[1]] = true
	}
	used := map[string]bool{}
	for _, e := range m.Exports {
		used[e.Name] = true
	}
	for _, c := range m.Classes {
		used[c.Name] = true
	}
	out := map[string]string{}
	for _, e := range m.Exports {
		name := e.Name
		if jsReserved[name] || jsAmbient[name] || taken[name] || !jsIdentifier.MatchString(name) {
			name = "goAnything" + GoExported(e.Name)
			for used[name] || taken[name] {
				name += "_"
			}
			used[name] = true
		}
		out[e.Name] = name
	}
	return out
}

// jsProperty is the property name of an object, as code: `.name`, or `["a-b"]`.
func jsProperty(name string) string {
	if jsIdentifier.MatchString(name) {
		return "." + name
	}
	return "[" + jsStr(name) + "]"
}

// jsLazyRead is how the wrapper reads a name from the original it loads when first used.
const (
	jsLazyRead = `get: (_, key) => (loaded ??= require(path.join(__dirname, file)))[key]`
	// jsLazyDefault also serves the export named `default`: an ES module has that name, and a
	// CommonJS module that assigned `module.exports` is it.
	jsLazyDefault = `get: (_, key) => {
    loaded ??= require(path.join(__dirname, file))
    if (key === 'default' && (typeof loaded !== 'object' || loaded === null || !('default' in loaded))) return loaded
    return loaded[key]
  }`
)

// jsServesDefault gives the runtime's loader of originals the export named `default`, when one
// stays in the original.
func jsServesDefault(m *core.Manifest, runtime string) (string, error) {
	for _, k := range m.Kept {
		if k.Name != "default" {
			continue
		}
		if !strings.Contains(runtime, jsLazyRead) {
			return "", fmt.Errorf("generating index.cjs: the loader of the originals to replace is not in the runtime")
		}
		return strings.Replace(runtime, jsLazyRead, jsLazyDefault, 1), nil
	}
	return runtime, nil
}

// jsWholeModule makes the wrapper of a module that is one function (`module.exports = f`) that
// function, with the other exports as its properties. Property descriptors are copied, not values:
// an export that stays in the original is a getter, which loads it when first used.
const jsWholeModule = `
// The original is one function (` + "`module.exports = f`" + `), and so is this module: requiring it gives
// that function, with the other exports as its properties.
{
  const port = module.exports.default
  const whole = function (...args) { return port.apply(this, args) }
  for (const key of ['name', 'length']) Object.defineProperty(whole, key, { value: port[key], configurable: true })
  for (const [key, own] of Object.entries(Object.getOwnPropertyDescriptors(module.exports))) {
    if (key === 'prototype') whole.prototype = module.exports.prototype
    else Object.defineProperty(whole, key, { ...own, configurable: true })
  }
  module.exports = whole
}
`

// JSBindable: JavaScript lets a variable or a function have this name (it lets a property have any).
func JSBindable(name string) bool { return jsIdentifier.MatchString(name) && !jsReserved[name] }

// JSProperty is the property name of an object, as code: `.name`, or `["a-b"]`.
func JSProperty(name string) string { return jsProperty(name) }
