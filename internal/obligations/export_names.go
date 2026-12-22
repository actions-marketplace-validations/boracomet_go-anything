package obligations

import "strings"

// FileExport is one name a source file exports.
type FileExport struct {
	Name string
	Line int
	// Detail is the kind of thing exported: `value`, `enum`, `re-export of ..`, `static method`...
	Detail string
}

// ExportSite is a line of a file and what is there.
type ExportSite struct {
	Line int
	Text string
}

// FileExports is everything a source file exports, as the registry reads it.
type FileExports struct {
	Named []FileExport
	// Unresolved are the places that export something no reader can name, with the reason.
	Unresolved []ExportSite
	// Stars are the files whose every export is exported again (`export * from './x'`).
	Stars []ExportSite
}

// TSFileExports is everything a TS/JS file exports.
func TSFileExports(file, source string) FileExports {
	facts := readTS(file, []byte(source))
	var out FileExports
	for _, n := range facts.Named {
		e := FileExport{Name: n.Name, Line: n.Line}
		if n.Detail != nil {
			e.Detail = *n.Detail
		}
		out.Named = append(out.Named, e)
	}
	for _, u := range facts.Unresolved {
		out.Unresolved = append(out.Unresolved, ExportSite{u.Line, u.Reason})
	}
	for _, u := range facts.Unreadable {
		if strings.HasPrefix(u.Reason, "the file nests") {
			out.Unresolved = append(out.Unresolved, ExportSite{u.Line, u.Reason})
		}
	}
	if facts.ParseErrors > 0 {
		out.Unresolved = append(out.Unresolved, ExportSite{1, "a syntax error can hide exports"})
	}
	for _, s := range facts.RelativeReexports {
		out.Stars = append(out.Stars, ExportSite{s.Line, s.Specifier})
	}
	return out
}

// TSImportCandidates are the files of the repository a relative import written in file can stand
// for; none for a package.
func TSImportCandidates(file, specifier string) []string {
	if !strings.HasPrefix(specifier, ".") {
		return nil
	}
	return tsCandidates(file, specifier)
}
