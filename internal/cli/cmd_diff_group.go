package cli

import (
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// onlyGroup is `diff --group <id>`: a copy of d that holds the mismatches of one distinct
// difference, by the id the grouped output shows, and nothing else to read past. The verdict is
// still the whole diff's: this only narrows what is printed. An id that names no difference
// lists the ones there are.
func onlyGroup(d *harness.Outcome, id string) (*harness.Outcome, error) {
	var group *mismatch.Group
	var ids []string
	for i := range d.Groups {
		ids = append(ids, d.Groups[i].ID)
		if d.Groups[i].ID == id {
			group = &d.Groups[i]
		}
	}
	if group == nil {
		if len(ids) == 0 {
			return nil, fmt.Errorf("`--group %s`: no case differs, so there is no group to show", id)
		}
		return nil, fmt.Errorf("`--group %s` names no distinct difference of this diff (its ids: %s)", id, strings.Join(ids, ", "))
	}
	narrowed := *d
	narrowed.Mismatches = nil
	for _, m := range d.Mismatches {
		// The id as Groups gives it: the same function decides which group a mismatch is in.
		if mismatch.Groups([]mismatch.Located{{Fn: m.Fn, At: m.At}})[0].ID == id {
			narrowed.Mismatches = append(narrowed.Mismatches, m)
		}
	}
	g := *group
	g.First = 0
	narrowed.Groups = []mismatch.Group{g}
	narrowed.Batches = nil
	return &narrowed, nil
}
