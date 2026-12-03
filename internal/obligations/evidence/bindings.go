package evidence

// The declared bindings: go/obligations-bindings.toml, where a person attaches to an obligation
// the cases that exercise it when no automatic rule can read the link.
//
//	[[bind]]
//	obligation = "flag:src/cli.ts#serve/--port"
//	cases = ["cli:serve-port"]
//	reason = "the port is read from a config file the rules do not follow"
//
// The file is read strictly, and every fault is reported at once: a wrong binding would make an
// obligation look covered.

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

var bindingKeys = []string{"obligation", "cases", "reason"}

// readBindings is the cases declared per obligation. A missing file declares nothing; a faulty
// file is an error that lists every fault.
func readBindings(root string, ids, references, skipped map[string]bool) (map[string]set, error) {
	o := Open(root, BindingsFile)
	switch {
	case o.Absent:
		return map[string]set{}, nil
	case o.IsRefused():
		return nil, fmt.Errorf("%s is not opened: %s", BindingsFile, o.Refused)
	}
	return parseBindings(o.Text, ids, references, skipped)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func parseBindings(text string, ids, references, skipped map[string]bool) (map[string]set, error) {
	var doc map[string]any
	if err := toml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf("invalid %s: %v", BindingsFile, err)
	}
	var faults []string
	for _, key := range sortedKeys(doc) {
		if key != "bind" {
			faults = append(faults, fmt.Sprintf("unknown key `%s` (the only table is `[[bind]]`)", key))
		}
	}
	bound := map[string]set{}
	if item, ok := doc["bind"]; ok {
		tables, ok := tablesOf(item)
		if !ok {
			faults = append(faults, "`bind` must be written as `[[bind]]` tables")
		}
		for i, t := range tables {
			bindOne(i+1, t, ids, references, skipped, bound, &faults)
		}
	}
	if len(faults) == 0 {
		return bound, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "invalid %s:", BindingsFile)
	for _, f := range faults {
		fmt.Fprintf(&b, "\n  - %s", f)
	}
	return nil, errors.New(b.String())
}

// tablesOf is the tables of an array of tables.
func tablesOf(item any) ([]map[string]any, bool) {
	switch x := item.(type) {
	case []map[string]any:
		return x, true
	case []any:
		out := make([]map[string]any, 0, len(x))
		for _, v := range x {
			t, ok := v.(map[string]any)
			if !ok {
				return nil, false
			}
			out = append(out, t)
		}
		return out, true
	}
	return nil, false
}

func bindOne(n int, table map[string]any, ids, references, skipped map[string]bool, bound map[string]set, faults *[]string) {
	fault := func(what string) { *faults = append(*faults, fmt.Sprintf("[[bind]] #%d: %s", n, what)) }
	for _, key := range sortedKeys(table) {
		if !slices.Contains(bindingKeys, key) {
			fault(fmt.Sprintf("unknown key `%s`", key))
		}
	}
	id, _ := table["obligation"].(string)
	hasID := strings.TrimSpace(id) != ""
	switch {
	case !hasID:
		fault("`obligation` is missing or empty")
	case !ids[id]:
		fault(fmt.Sprintf("obligation `%s` is not in the ledger", id))
	}
	if reason, _ := table["reason"].(string); strings.TrimSpace(reason) == "" {
		fault("`reason` is missing or empty: say why the cases exercise the obligation")
	}
	cases := set{}
	switch list := table["cases"].(type) {
	case []any:
		if len(list) == 0 {
			fault("`cases` is empty")
		}
		for _, v := range list {
			c, ok := v.(string)
			switch {
			case !ok:
				fault("`cases` holds something that is not a string")
			case skipped[c]:
				fault(fmt.Sprintf("case `%s` is skipped: it exercises nothing, so it cannot be bound", c))
			case !references[c]:
				fault(fmt.Sprintf("case `%s` does not exist", c))
			default:
				cases[c] = true
			}
		}
	default:
		fault("`cases` must be a non-empty array of case references")
	}
	if hasID && ids[id] {
		if _, twice := bound[id]; twice {
			fault(fmt.Sprintf("obligation `%s` is bound twice", id))
		} else if len(cases) > 0 {
			bound[id] = cases
		}
	}
}
