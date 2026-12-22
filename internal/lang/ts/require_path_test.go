package ts

import (
	"fmt"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

// required is what a file's `require` of a path that is no string literal gives: the specifiers it
// imports, `line N` for one that is not followed, `runtime` for one only a run can tell.
func required(t *testing.T, source string) string {
	t.Helper()
	facts := ScanFile("a.js", source)
	out := ""
	for _, i := range facts.Imports {
		if i.Specifier != "path" {
			out += i.Specifier + " "
		}
	}
	for _, line := range facts.UnfollowedRequires {
		out += fmt.Sprintf("line %d ", line)
	}
	if len(facts.Risks[risks.DynamicCode]) > 0 {
		out += "runtime "
	}
	return out
}

func TestARequireBuiltFromFixedPartsIsFollowed(t *testing.T) {
	const path = "const path = require('path')\n"
	for source, want := range map[string]string{
		path + "require(path.join(__dirname, 'a.js'))":                                    "./a.js ",
		path + "require(path.join(__dirname, '..', 'lib', './a'))":                        "../lib/a ",
		path + "require(path.join(__dirname, 'x', '..'))":                                 ". ",
		path + "require(path.resolve(__dirname, 'a.js'))":                                 "./a.js ",
		path + "require(path.resolve('/x', __dirname, 'a.js'))":                           "./a.js ",
		path + "require(path.posix.join(__dirname, 'a.js'))":                              "./a.js ",
		path + "const dir = path.join(__dirname, 'lib')\nrequire(path.join(dir, 'a.js'))": "./lib/a.js ",
		"require('./' + 'x')":                                      "./x ",
		"require('./lib' + ('/' + 'x'))":                           "./lib/x ",
		"require(`./x`)":                                           "./x ",
		"const n = 'x'\nrequire(`./lib/${n}.js`)":                  "./lib/x.js ",
		"require(`${__dirname}/x`)":                                "./x ",
		"require(__dirname + '/x')":                                "./x ",
		"require(__dirname)":                                       ". ",
		"function f() { const n = './x'; return require(n) }":      "./x ",
		"const n = 'lo' + 'dash'\nrequire(n)":                      "lodash ",
		"const { join } = require('path')\nrequire('./a' + '.js')": "./a.js ",
	} {
		if got := required(t, source); got != want {
			t.Errorf("%s\ngot  %q\nwant %q", source, got, want)
		}
	}
}

// Fixed when the file loads, but not worked out: named with its line, and no dynamic code.
func TestARequireThatIsFixedButNotFollowedNamesItsLine(t *testing.T) {
	for source, want := range map[string]string{
		"const path = require('path')\nrequire(path.dirname(__filename) + '/a')":   "line 2 ",
		"const path = require('path')\n\nrequire(path.join(__dirname + 'x', 'a'))": "line 3 ",
		"const path = require('path')\nrequire(path.resolve('lib', 'a'))":          "line 2 ",
		"const path = require('path')\nrequire(path.resolve('/lib', 'a'))":         "line 2 ",
		"require(require.resolve('./a'))":                                          "line 1 ",
		"require(require('./package.json').main)":                                  "./package.json line 1 ",
		"const cfg = require('./cfg')\nrequire(cfg.entry)":                         "./cfg line 2 ",
		"const n = 1\nrequire('./a' + n)":                                          "line 2 ",
	} {
		if got := required(t, source); got != want {
			t.Errorf("%s\ngot  %q\nwant %q", source, got, want)
		}
	}
}

// What only a run can tell stays dynamic code: a name bound twice, a variable, a parameter, a
// `path` or `__dirname` of the file's own, an environment variable, no argument.
func TestARequireOnlyARunCanTellIsDynamicCode(t *testing.T) {
	for _, source := range []string{
		"require(name)",
		"require()",
		"let n = './a'\nrequire(n)",
		"const n = './a'\nfunction f(n) { return require(n) }",
		"const n = './a'\n;[1].map(n => require(n))",
		"const n = './a'\nfor (const n of names) require(n)",
		"const n = './a'\ntry {} catch (n) { require(n) }",
		"function f(__dirname) { return require(__dirname + '/a') }",
		"function f(path) { return 1 }\nconst path = other\nrequire(path.join(__dirname, 'a'))",
		"require(process.env.PLUGIN)",
		"require(`./${name}`)",
		"require(join(__dirname, 'a'))",
		"for (const n of ['./a']) require(n)",
		"require(cond ? './a' : './b')",
	} {
		if got := required(t, source); got != "runtime " {
			t.Errorf("%s\ngot %q, want runtime", source, got)
		}
	}
	// Code from a string and a computed import() keep their risk whatever a require says.
	for _, source := range []string{"eval('1')", "new Function('return 1')", "import(name)"} {
		if got := required(t, source+"\nrequire('./' + 'x')"); got != "./x runtime " {
			t.Errorf("%s: %q", source, got)
		}
	}
}
