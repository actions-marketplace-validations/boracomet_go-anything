package port

import (
	"format_go/port/css"
	"format_go/port/graphql"
	"format_go/port/json"
	"format_go/port/markdown"
	"format_go/port/yaml"
)

// The language ports the dispatcher answers with; a parser not registered here is Unsupported.
func init() {
	Register(jsDoc, "babel", "typescript")
	Register(css.Doc, "css", "less", "scss")
	Register(graphql.Doc, "graphql")
	Register(json.Doc, "json", "json5", "jsonc", "json-stringify")
	Register(markdown.Doc, "markdown")
	Register(yaml.Doc, "yaml")
}
