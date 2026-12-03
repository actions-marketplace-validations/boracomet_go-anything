package port

import (
	"format_go/port/graphql"
	"format_go/port/json"
)

// The language ports the dispatcher answers with; a parser not registered here is Unsupported.
func init() {
	Register(graphql.Doc, "graphql")
	Register(json.Doc, "json", "json5", "jsonc", "json-stringify")
}
