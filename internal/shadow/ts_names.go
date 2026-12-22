package shadow

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	tslang "github.com/boracomet/go-anything/internal/lang/ts"
)

// tsExportedHelper reads an export of a CommonJS original. An `import` of one names only what Node
// found by reading its text; the rest is on the module itself, which is what `module.exports = f`
// made it.
const tsExportedHelper = `function exported(module: any, name: string): any {
  const whole = module.default
  if (name === 'default') return whole !== null && typeof whole === 'object' && 'default' in whole ? whole.default : whole
  return module[name] ?? whole?.[name]
}
`

// tsNames writes the exports of a TS/JS shadow module under their names, which a variable cannot
// always have (`default`, `delete`), and reads them from the original, which is an ES or a CommonJS
// module.
type tsNames struct {
	files    []string
	commonJS map[int]bool
	defaults []int // the files with a default export
	taken    map[string]bool
	helper   func(string) string
}

func newTSNames(root string, m *core.Manifest, files []string) *tsNames {
	n := &tsNames{files: files, commonJS: map[int]bool{}, taken: map[string]bool{}}
	kept := map[string]bool{} // the files whose default export stays
	for _, e := range m.Exports {
		n.taken[e.Name] = true
	}
	for _, c := range m.Classes {
		n.taken[c.Name] = true
	}
	for _, k := range m.Kept {
		n.taken[k.Name] = true
		if k.Name == "default" {
			kept[k.File] = true
		}
	}
	for i, f := range files {
		text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			continue
		}
		n.commonJS[i] = tslang.IsCommonJS(f, string(text))
		if kept[f] || tsDefaultExport.Match(text) {
			n.defaults = append(n.defaults, i)
		}
	}
	return n
}

// original is the export name of file i, as an expression.
func (n *tsNames) original(i int, name string) string {
	if n.commonJS[i] {
		return fmt.Sprintf("%s(legacy%d, %s)", n.helper("exported"), i, jsonString(name))
	}
	return fmt.Sprintf("legacy%d%s", i, codegen.JSProperty(name))
}

// declare is the start of the statement that declares an export, and the statement that gives it
// its name when the variable has another one ("" when it has not).
func (n *tsNames) declare(name string) (head, tail, local string) {
	if codegen.JSBindable(name) {
		return "export const " + name, "", name
	}
	local = "goAnything" + codegen.GoExported(name)
	for n.taken[local] {
		local += "_"
	}
	n.taken[local] = true
	as := name
	if strings.HasPrefix(codegen.JSProperty(name), "[") {
		as = jsonString(name)
	}
	return "const " + local, fmt.Sprintf("export { %s as %s }\n", local, as), local
}
