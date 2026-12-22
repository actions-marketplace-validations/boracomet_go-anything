package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/spec"
)

// ownerDecides is in the message of every refused loosening, and is how `failures` knows it.
const ownerDecides = "` goes past a check, and only the user decides that. "

// refuseLoosening refuses a call that asks to go past a check (rust-anything's
// `refuse_loosening`): an agent that may pass `force` or `accept_*` by itself can switch on, or
// call passed, what a check refused. The message holds no value of the call.
func (s *Server) refuseLoosening(tool spec.Tool, args map[string]any) error {
	if s.cfg.AllowLoosening {
		return nil
	}
	for _, p := range tool.Params {
		if spec.Loosens(p.Name) && asksFor(args[p.Name]) {
			return fmt.Errorf("`%s%sAsk the user first, and say what it covers. If they agree, `%s %s` takes `--%s` in a terminal, or they can start this server as `%s mcp --allow-loosening`",
				p.Name, ownerDecides, core.Name, strings.Join(tool.Command, " "), p.Flag, core.Name)
		}
	}
	return nil
}

// asksFor is false for a value that loosens nothing: absent, null, false, 0 or an empty list.
func asksFor(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case json.Number:
		f, err := v.Float64()
		return err != nil || f != 0
	case []any:
		return len(v) > 0
	}
	return true
}
