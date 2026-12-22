// Package brief prints one screen about a bridged unit, for a person or an agent that comes to a
// port module and has to know what it is: the unit and its files, each export with its signature on
// both sides, what stays in the original, how results are compared, what the recording holds and
// what is left to port. It only reads. It is the counterpart of rust-anything's `brief`.
package brief

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/cases"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/state"
)

const filesShown = 12

// Text is the screen about the port module at moduleDir.
func Text(moduleDir string) (string, error) {
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return "", err
	}
	port, err := readPort(moduleDir)
	if err != nil {
		return "", err
	}
	snapshot, readable := recording.TakeSnapshot(moduleDir, m)

	var b strings.Builder
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		root = m.Root
	}
	bridged := "C shared library"
	if m.Kind == core.BridgeWasm {
		bridged = "WASI module"
	}
	fmt.Fprintf(&b, "%s: unit `%s` of %s (%s, %s)", m.ModuleName, m.Unit, root, m.Language.DisplayName(), bridged)
	if m.EndState != "" {
		b.WriteString(", end state " + m.EndState)
	}
	b.WriteString("\n")
	if readable {
		b.WriteString(files(m.Unit, snapshot) + "\n")
	} else {
		b.WriteString("files: the original's unit cannot be read from the root above\n")
	}

	fmt.Fprintf(&b, "\nexports (%d):\n", len(m.Exports)+len(m.Classes))
	for _, e := range m.Exports {
		b.WriteString("  " + original(e) + "\n")
		if signature := port.functions[codegen.ExportGoName(m, e.Name)]; signature != "" {
			b.WriteString("    port: " + signature + "\n")
		}
	}
	for _, c := range m.Classes {
		methods := make([]string, len(c.Methods))
		for i, e := range c.Methods {
			methods[i] = e.Name
		}
		fmt.Fprintf(&b, "  class %s (%s: %s)   %s:%d\n", c.Name, counted(len(methods), "method"), strings.Join(methods, ", "), c.File, c.Line)
	}
	if len(m.Kept) > 0 {
		fmt.Fprintf(&b, "kept in the original (%d):\n", len(m.Kept))
		for _, k := range m.Kept {
			fmt.Fprintf(&b, "  %s   %s:%d: %s\n", k.Name, k.File, k.Line, k.Reason)
		}
	}
	if len(m.Batches) > 0 {
		batches := make([]string, len(m.Batches))
		for i, batch := range m.Batches {
			batches[i] = batch.Function + ":" + batch.Param
		}
		b.WriteString("batches: " + strings.Join(batches, ", ") + "\n")
	}
	b.WriteString("compared: " + compared(m) + "\n\n")

	b.WriteString(recorded(moduleDir, m, snapshot, readable))
	b.WriteString(port.line(len(gate.Stubs(moduleDir, m))) + "\n")
	return b.String(), nil
}

func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// files names the unit's own files and counts the ones it imports, which the recording follows too.
func files(unit string, snapshot recording.Snapshot) string {
	unit = strings.TrimSuffix(filepath.ToSlash(unit), "/")
	var own []string
	for file := range snapshot.Digests {
		if unit == "" || unit == "." || file == unit || strings.HasPrefix(file, unit+"/") {
			own = append(own, file)
		}
	}
	sort.Strings(own)
	imported := len(snapshot.Digests) - len(own)
	line := "files: "
	if len(own) > filesShown {
		line += strings.Join(own[:filesShown], ", ") + fmt.Sprintf(" and %d more", len(own)-filesShown)
	} else {
		line += strings.Join(own, ", ")
	}
	if imported > 0 {
		line += "; imports " + counted(imported, "other file") + " of the repository"
	}
	return line
}

// original is an export as the original declares it, in the manifest's type dialect.
func original(e core.Export) string {
	params := make([]string, len(e.Params))
	for i, p := range e.Params {
		if p.Rest {
			params[i] = "..."
		}
		params[i] += p.Name
		if p.Optional {
			params[i] += "?"
		}
		params[i] += ": " + p.TSType
	}
	line := fmt.Sprintf("%s(%s): %s", e.Name, strings.Join(params, ", "), e.Returns)
	if e.IsAsync {
		line = "async " + line
	}
	line = fmt.Sprintf("%s   %s:%d", strings.Join(strings.Fields(line), " "), e.File, e.Line)
	if len(e.Mutates) > 0 {
		line += "   changes " + strings.Join(e.Mutates, ", ")
	}
	if e.Prints {
		line += "   prints"
	}
	return line
}

// compared says what `diff` and `gate` take for the same answer.
func compared(m *core.Manifest) string {
	how := "errors by class only"
	switch {
	case m.Language == core.LangSwift:
		how = "errors by type and text"
	case m.Language == core.LangC:
		how = "a crash only with a crash"
	case m.Messages:
		how = "errors by class and message"
	}
	if m.FloatTolerance > 0 {
		how += fmt.Sprintf(", float tolerance %v", m.FloatTolerance)
	}
	if m.IgnoreKeyOrder {
		how += ", key order ignored"
	}
	return how
}

// recorded is the recording: the cases and errors of each function as `cases` counts them, whether
// they still describe the original, and the last diff.
func recorded(moduleDir string, m *core.Manifest, now recording.Snapshot, readable bool) string {
	record := fmt.Sprintf("%s record %s", core.Name, app.ShellQuote(moduleDir))
	if _, err := os.Stat(filepath.Join(moduleDir, core.CasesFile)); errors.Is(err, fs.ErrNotExist) {
		return "recording: none (" + record + ")\n"
	}
	list, err := cases.Read(moduleDir)
	if err != nil {
		return fmt.Sprintf("recording: %s could not be read: %v\n", core.CasesFile, err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "recording: %s\n", counted(len(list), "case"))
	for _, line := range cases.SummaryLines(cases.Summaries(list)) {
		b.WriteString(line + "\n")
	}

	status := "up to date with the original"
	saved, err := recording.ReadRecordedFrom(moduleDir)
	if errors.Is(err, fs.ErrNotExist) {
		status = "no " + core.RecordedFromFile + ": record again"
	} else if err != nil {
		status = "unknown: " + err.Error()
	} else if why := recording.CasesTampered(moduleDir); why != "" {
		status = "altered: " + why
	} else if !readable {
		status = "unknown: the original cannot be read"
	} else if why := recording.StaleAgainst(moduleDir, m, saved.Fingerprint, saved.FileSHA256, now); why != "" {
		status = "stale: " + why
	}
	b.WriteString("recording state: " + status + "\n")

	var diff struct {
		Port          string
		Passed, Total int
	}
	switch {
	case !state.Load(moduleDir, state.LastDiff, &diff) || diff.Total == 0:
		b.WriteString("last diff: none yet\n")
	case diff.Port != state.PortVersion(moduleDir):
		fmt.Fprintf(&b, "last diff: %d/%d, of an earlier version of the port\n", diff.Passed, diff.Total)
	default:
		fmt.Fprintf(&b, "last diff: %d/%d\n", diff.Passed, diff.Total)
	}
	return b.String()
}

// portCode is what a person wrote in port/.
type portCode struct {
	files []string
	lines int
	// functions has the declaration of each function of the package, on one line.
	functions map[string]string
	broken    error // the first file that does not parse
}

func readPort(moduleDir string) (*portCode, error) {
	port := &portCode{functions: map[string]string{}}
	entries, err := os.ReadDir(filepath.Join(moduleDir, core.PortDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("reading %s: %w", core.PortDir, err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		name := core.PortDir + "/" + e.Name()
		text, err := os.ReadFile(filepath.Join(moduleDir, core.PortDir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", name, err)
		}
		port.files = append(port.files, name)
		port.lines += bytes.Count(text, []byte("\n"))
		if len(text) > 0 && text[len(text)-1] != '\n' {
			port.lines++
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, text, parser.SkipObjectResolution)
		if err != nil && port.broken == nil {
			port.broken = err
		}
		if file == nil {
			continue
		}
		for _, d := range file.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
				port.functions[fn.Name.Name] = declaration(fn)
			}
		}
	}
	return port, nil
}

// declaration is the function without its body, on one line.
func declaration(fn *ast.FuncDecl) string {
	var b bytes.Buffer
	// A file set that does not know the positions: the printer then breaks no line for them.
	if err := printer.Fprint(&b, token.NewFileSet(), &ast.FuncDecl{Name: fn.Name, Type: fn.Type}); err != nil {
		return ""
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func (p *portCode) line(stubs int) string {
	if len(p.files) == 0 {
		return "port: no " + core.PortFile
	}
	line := fmt.Sprintf("port: %s, %s, %s left", strings.Join(p.files, ", "), counted(p.lines, "line"), counted(stubs, "stub"))
	if p.broken != nil {
		line += "; it does not parse: " + p.broken.Error()
	}
	return line
}
