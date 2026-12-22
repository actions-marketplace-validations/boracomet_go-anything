package fromtests

import (
	"maps"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// A CommonJS module's exports hold their functions before the capture block at the end of the file
// runs: the calls of its callers are captured where they read them, whichever way the module
// exports, and so are the calls between its functions.
func TestTheCallsOfACommonJSModuleAreCaptured(t *testing.T) {
	need(t, "node")
	for _, c := range []struct {
		name, lib, test string
		exports         []string
		want            map[string]int
	}{
		{"an object", "function f(s) { return g(s) }\nfunction g(s) { return s }\nmodule.exports = { f, g, h(s) { return s }, k: (s) => s }\n",
			"const m = require('./lib.js'); m.f('a'); m.h('b'); m.k('c')", []string{"f", "g", "h", "k"}, map[string]int{"f": 1, "g": 1, "h": 1, "k": 1}},
		{"one function", "function f(s) { return s }\nf.sync = (s) => s\nmodule.exports = f\n",
			"const f = require('./lib.js'); f('a'); f.sync('b'); if (f.name !== 'f' || Object.keys(f)[0] !== 'sync') process.exit(1)", []string{"default", "sync"}, map[string]int{"default": 1, "sync": 1}},
		{"an anonymous function", "module.exports = (s) => s\n", "require('./lib.js')('a')", []string{"default"}, map[string]int{"default": 1}},
		{"another name", "function f(s) { return s }\nexports.g = f\nexports.go = () => f('b')\n",
			"const m = require('./lib.js'); m.g('a'); m.go()", []string{"g"}, map[string]int{"g": 2}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, filepath.Join(root, "lib.js"), c.lib)
			write(t, filepath.Join(root, "test.js"), c.test)
			var exports []core.Export
			for _, name := range c.exports {
				exports = append(exports, export(name, "lib.js"))
			}
			dir := module(t, root, core.LangTS, exports...)
			got, _, err := run(dir, []string{"node", "test.js"}, defaultMaxBytes)
			if err != nil {
				t.Fatal(err)
			}
			if !got.TestsPassed || !maps.Equal(got.PerFunction, c.want) {
				t.Errorf("captured %v, want %v (%+v)", got.PerFunction, c.want, got)
			}
			if read(t, filepath.Join(root, "lib.js")) != c.lib {
				t.Error("lib.js was not given back")
			}
		})
	}
}
