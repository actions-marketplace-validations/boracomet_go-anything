package port

import (
	"strings"

	"format_go/port/doc"
	"format_go/port/js/parse"
	"format_go/port/js/printer"
	"format_go/port/options"
)

// jsDoc is the babel and typescript parsers' path: the Go parser builds typescript-estree's
// tree (for .js files too, ADR-002) and the estree printer prints it.
func jsDoc(text string, o *options.Options) (doc.Doc, error) {
	path := o.Filepath
	if o.Parser == "babel" && !jsExtension(path) {
		// Babel reads JavaScript with JSX whatever the file is called (a Markdown code block,
		// a file with another extension); the Go parser decides from the name, so name it so.
		path = "embedded.js"
	}
	prog, err := parse.Parse(text, path)
	if err != nil {
		return nil, err
	}
	return printer.Doc(prog, o)
}

func jsExtension(path string) bool {
	for _, e := range []string{".js", ".mjs", ".cjs", ".jsx"} {
		if strings.HasSuffix(strings.ToLower(path), e) {
			return true
		}
	}
	return false
}
