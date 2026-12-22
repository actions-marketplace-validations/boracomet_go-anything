package obligations

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
)

// UnitSources is what the original's files say about one unit that a recording may not hold: the
// error paths its exports reach and the calls whose effect no recorded case shows. It is
// rust-anything's `obligations::unit_sources`.
type UnitSources struct {
	// Errors are the error paths, with the ids the registry gives them.
	Errors []Obligation
	// Outside are the calls that change a file, use the network or start a program.
	Outside []Outside
	// Unread names what could not be read whole: a file, or an export whose body was not found.
	// The two lists above can lack something then.
	Unread []string
}

// RaiseLine is a line where an export of a language without a call reader raises.
type RaiseLine struct {
	Export, File string
	Line         int
	Text         string
}

// ReadsCalls: the calls of an original in this language are read.
func ReadsCalls(l core.Lang) bool { return l == core.LangTS || l == core.LangPython }

// ReadUnit reads the files of the unit's exports under root. In a language whose calls are not
// read, the error paths are the lines given and nothing is said about the calls.
func ReadUnit(m *core.Manifest, root string, lines []RaiseLine) UnitSources {
	var out UnitSources
	var drafts []draft
	unit := strings.ReplaceAll(m.Unit, `\`, "/")
	add := func(file, owner string, line int, statement string) {
		drafts = append(drafts, mkDraft(ErrorPath, errorID(file, owner, statement), owner, file, line, unit, &statement))
	}
	if !ReadsCalls(m.Language) {
		for _, l := range lines {
			add(strings.ReplaceAll(l.File, `\`, "/"), l.Export, l.Line, raisingStatement(l.Text))
		}
	}
	files := portedOf(m)
	if !ReadsCalls(m.Language) {
		files = nil
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.file)))
		if err != nil {
			out.Unread = append(out.Unread, f.file)
			continue
		}
		// A block that `enable` put in the file is not the original's code.
		source := []byte(block.Original(string(data)))
		var facts *fileFacts
		var runs fileCalls
		effect := tsEffect
		if m.Language == core.LangTS {
			facts, runs = readTS(f.file, source), readTSCalls(f.file, source)
		} else {
			facts, runs, effect = readPython(f.file, source, nil), readPythonCalls(source), pyEffect
		}
		if facts.ParseErrors > 0 || nestedTooDeep(facts) {
			out.Unread = append(out.Unread, f.file)
		}
		roots, missing := runs.roots(f.ported)
		for _, name := range missing {
			out.Unread = append(out.Unread, name+" in "+f.file)
		}
		reached := reachedFrom(runs.calls, roots)
		for _, r := range facts.Raises {
			if reached[r.Owner] {
				add(f.file, r.Owner, r.Line, r.Statement)
			}
		}
		out.Outside = append(out.Outside, outsideCalls(f.file, runs.calls, reached, effect)...)
	}
	for _, d := range disambiguate(drafts) {
		out.Errors = append(out.Errors, d.o)
	}
	return out
}

func nestedTooDeep(f *fileFacts) bool {
	for _, u := range f.Unreadable {
		if strings.HasPrefix(u.Reason, "the file nests") {
			return true
		}
	}
	return false
}

var raising = regexp.MustCompile(`\b(?:throw|raise)\b`)

// raisingStatement is the statement that raises in a line read without a tree: from the keyword
// on, whitespace collapsed.
func raisingStatement(line string) string {
	if at := raising.FindStringIndex(line); at != nil {
		line = line[at[0]:]
	}
	return collapse(line)
}

// ported is a function or a class of the unit that has a port.
type ported struct {
	name  string
	line  int
	class bool
}

type portedFile struct {
	file   string
	ported []ported
}

// portedOf are the exports and classes of the manifest by the file that holds them.
func portedOf(m *core.Manifest) []portedFile {
	byFile := map[string][]ported{}
	add := func(file string, p ported) {
		file = strings.ReplaceAll(file, `\`, "/")
		byFile[file] = append(byFile[file], p)
	}
	for _, e := range m.Exports {
		add(e.File, ported{e.Name, e.Line, false})
	}
	for _, c := range m.Classes {
		add(c.File, ported{c.Name, c.Line, true})
	}
	out := make([]portedFile, 0, len(byFile))
	for file, ps := range byFile {
		out = append(out, portedFile{file, ps})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].file < out[j].file })
	return out
}

// roots are the functions of the file that a caller of the unit runs, and the names of the
// exports whose body is not in it. An export is found by the name it has inside the file, which
// can be another one (`export { Inner as Box }`), else by its line.
func (f fileCalls) roots(all []ported) (roots, missing []string) {
	for _, p := range all {
		local := p.name
		for _, a := range f.aliases {
			if a[0] == p.name {
				local = a[1]
			}
		}
		found := false
		for _, b := range f.bodies {
			switch {
			case b.name == local:
				found = true
				if !p.class {
					roots = append(roots, local)
				}
			case p.class && strings.HasPrefix(b.name, local+"."):
				roots = append(roots, b.name)
			}
		}
		if !found && !p.class {
			for _, b := range f.bodies {
				if b.line == p.line {
					found = true
					roots = append(roots, b.name)
				}
			}
		}
		if !found {
			missing = append(missing, p.name)
		}
	}
	return roots, missing
}

// PublicNames are the names a TS/JS file of the repository exports its own functions and classes
// under, by the name each has inside the file (`export { slug as slugify }`, `module.exports =
// slug`). Empty when the file cannot be read.
func PublicNames(root, file string) map[string][]string {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
	if err != nil {
		return nil
	}
	out := map[string][]string{}
	for _, a := range readTSCalls(file, []byte(block.Original(string(data)))).aliases {
		out[a[1]] = append(out[a[1]], a[0])
	}
	return out
}
