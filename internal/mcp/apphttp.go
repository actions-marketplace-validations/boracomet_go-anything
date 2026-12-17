package mcp

import "github.com/boracomet/go-anything/internal/jsonv"

// verdictFailedAppHTTP reports whether an apphttp MCP tool's JSON result indicates failure.
func verdictFailedAppHTTP(name string, value jsonv.Value) (failed, has bool) {
	number := func(key string) int64 {
		field, _ := value.Get(key)
		n, _ := field.Int()
		return n
	}
	switch name {
	case "app_capture":
		return number("upstream_errors") > 0 || number("skipped") > 0, true
	case "app_shadow":
		mismatches, _ := value.Get("mismatches")
		return number("compared") == 0 || len(mismatches.Items()) > 0, true
	case "app_shadow_replay":
		failures, _ := value.Get("failures")
		return len(failures.Items()) > 0, true
	case "app_client_check":
		if passed, ok := value.Get("passed"); ok && passed.Kind() == jsonv.Bool {
			return !passed.Bool(), true
		}
		return false, false
	}
	return false, false
}
