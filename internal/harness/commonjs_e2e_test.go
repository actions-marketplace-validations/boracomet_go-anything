package harness_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/harness"
)

// The CommonJS forms no other test takes through the loop: a function given straight to its export,
// and a module that is one function. bridge reads them, record runs them in the original, diff runs
// the port through index.cjs, and a caller sees the shape of the original.
func TestCommonJSFormsEndToEnd(t *testing.T) {
	need(t, "node", "npm", "go")
	const doc = "/**\n * @param {string} s\n * @returns {string}\n */\n"
	for _, c := range []struct{ name, source, port, wrong, fn, caller, want string }{
		{
			"functions given to their exports",
			doc + "exports.arrow = (s) => '<' + s\n" + doc + "module.exports.expr = function (s) { return '>' + s }\n" + doc + "exports.delete = function (s) { return s }\n",
			"package port\n\nfunc Arrow(s string) (string, error) { return \"<\" + s, nil }\nfunc Expr(s string) (string, error) { return \">\" + s, nil }\nfunc Delete(s string) (string, error) { return s, nil }\n",
			`">" + s`, "expr",
			"console.log(w.arrow('a'), w.expr('b'), w.delete('c'))", "<a >b c",
		},
		{
			"methods of the exported object",
			"module.exports = {\n" + doc + "  m(s) { return '<' + s },\n" + doc + "  'k': (s) => s + '>',\n}\n",
			"package port\n\nfunc M(s string) (string, error) { return \"<\" + s, nil }\nfunc K(s string) (string, error) { return s + \">\", nil }\n",
			`"<" + s`, "m",
			"console.log(w.m('a'), w.k('b'))", "<a b>",
		},
		{
			"a module that is one function",
			doc + "function which(s) { return '<' + s }\n" + doc + "which.sync = function (s) { return s + '>' }\nmodule.exports = which\n",
			"package port\n\nfunc Default(s string) (string, error) { return \"<\" + s, nil }\nfunc Sync(s string) (string, error) { return s + \">\", nil }\n",
			`"<" + s`, "default",
			"console.log(w('a'), w.sync('b'), w.default('c'))", "<a b> <c",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := t.TempDir()
			for name, text := range map[string]string{"package.json": "{\"name\":\"t\",\"version\":\"1.0.0\"}\n", "a.js": c.source} {
				if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "a.js"})
			if err != nil {
				t.Fatal(err)
			}
			dir := out.ModuleDir
			if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 30}); err != nil {
				t.Fatal(err)
			}
			writePort(t, dir, c.port)
			mustBuild(t, dir)
			expectAllMatch(t, diff(t, dir))
			cmd := exec.Command("node", "-e", "const w = require('./go/a-go/index.cjs'); "+c.caller)
			cmd.Dir = repo
			if got, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(got)) != c.want {
				t.Errorf("a caller of the port: %v\n%s\nwant %s", err, got, c.want)
			}
			plant(t, dir, strings.Replace(c.port, c.wrong, "s", 1), c.fn, "return", "value")
		})
	}
}
