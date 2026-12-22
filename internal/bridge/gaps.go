package bridge

import (
	"fmt"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/exportgaps"
)

// multiDefault is why every default export of a unit with several stays in the original: the port
// names every export by itself.
const multiDefault = "the unit has more than one default export"

// accountFor gives every export of a unit that the plugin did not read its entry among what stays
// in the original, with its line and its reason, and returns what is to be said of the rest: the
// constants, the exports whose name is taken, and the places that may export more.
func accountFor(root string, lang core.Lang, ux *core.UnitExports) []string {
	isDefault := func(name string) bool { return lang == core.LangTS && name == "default" }
	defaults := 0
	for _, e := range ux.Exports {
		if isDefault(e.Name) {
			defaults++
		}
	}
	for _, k := range ux.Kept {
		if isDefault(k.Name) {
			defaults++
		}
	}
	if defaults > 1 {
		ux.Exports = slices.DeleteFunc(slices.Clone(ux.Exports), func(e core.Export) bool {
			if isDefault(e.Name) {
				ux.Kept = append(ux.Kept, core.Kept{Name: e.Name, File: e.File, Line: e.Line, Reason: multiDefault})
			}
			return isDefault(e.Name)
		})
		for i := range ux.Kept {
			if isDefault(ux.Kept[i].Name) {
				ux.Kept[i].Reason = multiDefault
			}
		}
	}

	var named []exportgaps.Export
	taken := map[string]bool{}
	name := func(file, name string) {
		named, taken[name] = append(named, exportgaps.Export{File: file, Name: name}), true
	}
	for _, e := range ux.Exports {
		name(e.File, e.Name)
	}
	for _, c := range ux.Classes {
		name(c.File, c.Name)
	}
	for _, k := range ux.Kept {
		name(k.File, k.Name)
	}
	account := exportgaps.Of(root, lang, named, ux.Files)
	account.LeftOut = slices.DeleteFunc(account.LeftOut, func(l exportgaps.LeftOut) bool {
		if l.Constant || taken[l.Name] {
			return false
		}
		taken[l.Name] = true
		ux.Kept = append(ux.Kept, core.Kept{Name: l.Name, File: l.File, Line: l.Line, Reason: l.KeptReason()})
		return true
	})
	return account.Notes()
}

// nothingCrosses is the refusal of a unit with nothing to port: each export with its line and its
// reason, or what the unit has in place of functions.
func nothingCrosses(unit string, kept []core.Kept, notes []string) error {
	message := fmt.Sprintf("unit %s has no function or class that can cross the bridge", unit)
	if len(kept) == 0 {
		message += ": it exports none. Bridge a unit that exports functions"
	} else {
		why := make([]string, len(kept))
		for i, k := range kept {
			why[i] = KeptLine(k)
		}
		message += fmt.Sprintf(" (%d kept in the original): every export must stay in the original: %s", len(kept), strings.Join(why, ", "))
	}
	for _, n := range notes {
		message += ". " + strings.TrimSuffix(n, ".")
	}
	return fmt.Errorf("%s", message)
}

// KeptLine is an export that stays in the original, as `bridge` prints it: its name, where it is
// and why it stays.
func KeptLine(k core.Kept) string {
	if k.File == "" {
		return fmt.Sprintf("%s (%s)", k.Name, k.Reason)
	}
	return fmt.Sprintf("%s (%s:%d: %s)", k.Name, k.File, k.Line, k.Reason)
}
