package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/skills"
)

// skillsTool serves the `skills` MCP tool in-process so listing and reading embedded migration
// skills needs no child process.
func skillsTool(args map[string]any) (jsonv.Value, error) {
	action, _ := args["action"].(string)
	if action == "" {
		action = "list"
	}
	name, _ := args["name"].(string)
	switch action {
	case "list":
		if name != "" {
			return jsonv.Value{}, fmt.Errorf("`name` is only used when `action` is `get`")
		}
		payload := struct {
			Skills []skills.Entry `json:"skills"`
		}{Skills: skills.Catalog()}
		data, err := json.Marshal(payload)
		if err != nil {
			return jsonv.Value{}, err
		}
		return jsonv.Parse(data)
	case "get":
		if name == "" {
			return jsonv.Value{}, fmt.Errorf("missing `name` (required when `action` is `get`)")
		}
		doc, ok := skills.Get(name)
		if !ok {
			return jsonv.Value{}, fmt.Errorf("unknown skill %q; available skills: %s", name, strings.Join(skills.Names(), ", "))
		}
		data, err := json.Marshal(doc)
		if err != nil {
			return jsonv.Value{}, err
		}
		return jsonv.Parse(data)
	default:
		return jsonv.Value{}, fmt.Errorf("`action` must be `list` or `get`, not %q", action)
	}
}
