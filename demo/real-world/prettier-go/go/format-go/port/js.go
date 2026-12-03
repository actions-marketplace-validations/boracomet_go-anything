package port

import (
	"format_go/port/doc"
	"format_go/port/js/parse"
	"format_go/port/js/printer"
	"format_go/port/options"
)

// jsDoc is the babel and typescript parsers' path: the Go parser builds typescript-estree's
// tree (for .js files too, ADR-002) and the estree printer prints it.
func jsDoc(text string, o *options.Options) (doc.Doc, error) {
	prog, err := parse.Parse(text, o.Filepath)
	if err != nil {
		return nil, err
	}
	return printer.Doc(prog, o)
}
