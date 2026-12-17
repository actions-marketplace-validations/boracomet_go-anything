package mcp

import (
	"errors"
	"fmt"
	"os"
)

// validateToolArgs checks cross-parameter rules that cannot be expressed as a single
// Required/Enum constraint in the tool spec.
func validateToolArgs(name string, args map[string]any) error {
	if name == "profile" {
		return validateProfileArgs(args)
	}
	return nil
}

func validateProfileArgs(args map[string]any) error {
	pprofVal, hasPprof := args["pprof"]
	if pprofVal == nil {
		hasPprof = false
	}
	cmdVal, hasCmd := args["command"]
	if cmdVal == nil {
		hasCmd = false
	}
	if hasPprof {
		if hasCmd {
			return errors.New("`pprof` cannot be combined with `command`. Give one or the other.")
		}
		path, _ := pprofVal.(string)
		if path == "-" {
			return errors.New("`pprof` must be a file path. MCP uses stdin for JSON-RPC. Use the CLI to import from stdin.")
		}
		st, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("opening %s: %w", path, err)
		}
		if !st.Mode().IsRegular() {
			return errors.New("`pprof` must be a regular file")
		}
		return nil
	}
	if spVal, hasSP := args["strip_prefix"]; hasSP && spVal != nil {
		return errors.New("`strip_prefix` needs `pprof`")
	}
	items, ok := cmdVal.([]any)
	if !hasCmd || !ok || len(items) == 0 {
		return errors.New("`command` must be a nonempty array when `pprof` is absent")
	}
	return nil
}
