package mcp

import (
	"encoding/json"
	"fmt"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/obligations/standing"
)

// obligationsCheck is the `obligations_check` tool: the standing of the repository (schema
// go-anything/standing@1) plus `clear`, `lift_blockers` (one sentence per group, with the command
// that unblocks it) and `closed_by_binding` (what a person closed by hand in the bindings file).
// A decisions or bindings file that cannot be read is an error; an open registry is not.
func obligationsCheck(repo string) (jsonv.Value, error) {
	found, bound, err := standing.CheckAndBound(repo)
	if err != nil {
		return jsonv.Value{}, err
	}
	lines := standing.LiftBlockers(found, repo)
	data, err := json.Marshal(found)
	if err != nil {
		return jsonv.Value{}, err
	}
	value, err := jsonv.Parse(data)
	if err != nil {
		return jsonv.Value{}, fmt.Errorf("the standing is not JSON: %v", err)
	}
	strs := func(items []string) jsonv.Value {
		values := make([]jsonv.Value, len(items))
		for i, s := range items {
			values[i] = jsonv.StringValue(s)
		}
		return jsonv.ArrayValue(values...)
	}
	members := append([]jsonv.Member(nil), value.Members()...)
	members = append(members,
		jsonv.Member{Key: "clear", Value: jsonv.BoolValue(isClear(found, lines))},
		jsonv.Member{Key: "lift_blockers", Value: strs(lines)},
		jsonv.Member{Key: "closed_by_binding", Value: strs(bound)})
	return jsonv.ObjectValue(members...), nil
}

// isClear is the only place that decides `clear`: true only when the standing blocks nothing and
// `lift_blockers` writes no line. Either one is enough to refuse.
func isClear(found *standing.Standing, lines []string) bool {
	return !found.Blocks() && len(lines) == 0
}
