package frontdoor

// rust-anything's library.rs tests: module names of the public API, the exports still answered
// by the original, and finding a unit of the public API.

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// plState is the reference's `state(api, wired)`: the public API, and the units that are wired,
// each with the exports it keeps in the original.
func plState(api [][2]any, wired [][3]any) *State {
	s := &State{Name: "lib", Kind: Library, Commands: []string{}}
	for _, a := range api {
		unit := a[0].(string)
		s.API = append(s.API, APIUnit{Unit: unit, Module: strings.ReplaceAll(unit, "/", "_"), Exports: a[1].([]string)})
	}
	for _, w := range wired {
		name := w[0].(string)
		u := WiredUnit{Name: name, Module: name + "_go", Path: "../" + name + "-go", Switch: KillSwitchPrefix + strings.ToUpper(name), Kept: w[2].([]string)}
		if unit, ok := w[1].(string); ok {
			u.Unit = unit
		}
		s.Units = append(s.Units, u)
	}
	return s
}

// module_names_stay_unique_when_a_unit_is_named_like_a_suffixed_one
func TestParityModuleNamesStayUniqueWhenAUnitIsNamedLikeASuffixedOne(t *testing.T) {
	taken := map[string]bool{}
	var names []string
	for _, stem := range []string{"util", "util_2", "util", "util"} {
		names = append(names, apiModuleName(taken, stem))
	}
	if want := []string{"util", "util_2", "util_3", "util_4"}; !reflect.DeepEqual(names, want) {
		t.Errorf("%v, want %v", names, want)
	}
}

// every_export_is_pending_until_its_unit_is_wired
func TestParityEveryExportIsPendingUntilItsUnitIsWired(t *testing.T) {
	// The fallback rate comes from this list, so an unwired unit lists every export it still
	// answers for.
	s := plState([][2]any{{"src/textkit", []string{"split", "join"}}, {"src/net", []string{"get"}}}, nil)
	if got, want := pendingExports(s), []string{"src/textkit: split", "src/textkit: join", "src/net: get"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// a_wired_unit_is_pending_only_for_the_exports_it_kept
func TestParityAWiredUnitIsPendingOnlyForTheExportsItKept(t *testing.T) {
	s := plState([][2]any{{"src/textkit", []string{"split", "join"}}}, [][3]any{{"textkit", "src/textkit", []string{"join"}}})
	if got, want := pendingExports(s), []string{"src/textkit: join"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// nothing_is_pending_once_every_unit_is_wired_and_keeps_nothing
func TestParityNothingIsPendingOnceEveryUnitIsWiredAndKeepsNothing(t *testing.T) {
	s := plState([][2]any{{"src/textkit", []string{"split"}}, {"src/net", []string{"get"}}},
		[][3]any{{"textkit", "src/textkit", []string{}}, {"net", "src/net", []string{}}})
	if got := pendingExports(s); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

// a_unit_is_found_with_or_without_a_trailing_slash
func TestParityAUnitIsFoundWithOrWithoutATrailingSlash(t *testing.T) {
	s := plState([][2]any{{"src/textkit", []string{"split"}}}, nil)
	for _, arg := range []string{"src/textkit", "src/textkit/"} {
		if a, err := apiUnit(s, arg); err != nil || a.Unit != "src/textkit" {
			t.Errorf("%s: %v %v", arg, a, err)
		}
	}
	// The other way round: the saved unit carries the slash and the argument does not.
	slashed := plState([][2]any{{"src/textkit/", []string{"split"}}}, nil)
	if a, err := apiUnit(slashed, "src/textkit"); err != nil || a.Unit != "src/textkit/" {
		t.Errorf("%v %v", a, err)
	}
}

// an_unknown_unit_names_itself_and_the_units_that_exist
func TestParityAnUnknownUnitNamesItselfAndTheUnitsThatExist(t *testing.T) {
	s := plState([][2]any{{"src/textkit", []string{"split"}}, {"src/net", []string{"get"}}}, nil)
	_, err := apiUnit(s, "src/missing")
	msg := fmt.Sprint(err)
	if !strings.Contains(msg, "`src/missing` is not part of the public API") || !strings.Contains(msg, "src/textkit, src/net") {
		t.Errorf("%s", msg)
	}
}
