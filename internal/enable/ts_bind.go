package enable

import (
	"fmt"

	tslang "github.com/boracomet/go-anything/internal/lang/ts"
)

// Bind picks the exports of a TS/JS file the block can rebind. The block changes the name a
// function has inside the file, which a CommonJS export need not share (`module.exports = slug`,
// `exports.f = g`): Go then answers under every name that function is exported by, so one of them
// is not switched on while another stays in the original.
func (sw tsSwitch) Bind(file, base string, all, wanted []string) (b bound) {
	locals := tslang.ExportLocals(file, base)
	// An ES module's `export default f` is no export of the port: it follows `f`, as it always did.
	follows := func(name string) bool {
		return name == tslang.WholeModule && !contains(all, name) && !tslang.IsCommonJS(file, base)
	}
	for _, n := range wanted {
		local, found, err := tslang.CommonJSBinding(file, base, n)
		if err != nil {
			b.skipped = append(b.skipped, fmt.Sprintf("%s: %v", n, err))
			continue
		}
		if !found {
			local = n
			for _, l := range locals {
				if l.Exported == n {
					local = l.Local
				}
			}
		}
		stays, runs := "", ""
		for _, l := range locals {
			switch {
			case l.Local != local || l.Exported == n:
			case follows(l.Exported):
				b.notes = append(b.notes, fmt.Sprintf("`%s` is the default export of %s too, which runs the port with it", n, file))
			case !contains(wanted, l.Exported):
				stays = l.Exported
			case contains(b.swap, l.Exported):
				runs = l.Exported
			}
		}
		switch {
		case stays != "":
			why := fmt.Sprintf("%s: `%s`, which stays in the original, is the same function in %s, so both would change", n, stays, file)
			if contains(all, stays) {
				why += "; select both"
			}
			b.skipped = append(b.skipped, why)
		case runs != "":
			b.notes = append(b.notes, fmt.Sprintf("`%s` and `%s` are the same function in %s, so both names run the port of `%s`", n, runs, file, runs))
			b.same = append(b.same, n)
		case sw.Declared(base, local):
			b.swap = append(b.swap, n)
		default:
			b.skipped = append(b.skipped, notDeclared(n, file))
		}
	}
	return b
}

// localName is the name inside a TS/JS file of the function it exports as name.
func localName(file, base, name string) string {
	for _, l := range tslang.ExportLocals(file, base) {
		if l.Exported == name {
			return l.Local
		}
	}
	return name
}

// notDeclared is why an export stays whose function the block has no declaration of to rebind.
func notDeclared(name, file string) string {
	return fmt.Sprintf("%s: not a plain function declaration in %s, so callers keep the original", name, file)
}

var _ binder = tsSwitch{}
