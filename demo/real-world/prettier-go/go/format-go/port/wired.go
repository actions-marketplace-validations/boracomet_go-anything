package port

import "format_go/port/graphql"

// The language ports the dispatcher answers with; a parser not registered here is Unsupported.
func init() {
	Register(graphql.Doc, "graphql")
}
