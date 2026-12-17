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
	}
	return false, false
}
