package gate

import (
	"fmt"
	"go/scanner"
	"go/token"
	"os"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

const (
	// MaxGrowth is how many times the source's lines the port may take before `gate` calls it
	// bloated, plus allowance for the imports and signatures every port has. Go is wordier than
	// Rust (error handling, no iterator chains); PLAN.md keeps the reference's 3x until it is
	// measured on real ports.
	MaxGrowth = 3.0
	allowance = 50.0
)

// goCodeLines counts the lines of a Go file that hold a token other than a comment: not blank,
// not comment-only. A raw string that spans lines counts each of them.
func goCodeLines(src []byte) int {
	fset := token.NewFileSet()
	file := fset.AddFile("", fset.Base(), len(src))
	var s scanner.Scanner
	s.Init(file, src, func(token.Position, string) {}, scanner.ScanComments)
	lines := map[int]bool{}
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		if tok == token.COMMENT || (tok == token.SEMICOLON && lit == "\n") {
			continue
		}
		start := file.Line(pos)
		lines[start] = true
		for i := 0; i < strings.Count(lit, "\n"); i++ {
			lines[start+i+1] = true
		}
	}
	return len(lines)
}

// sizeCheck: lines of Go in the port against lines of the original's unit and what it imports. A
// port several times larger usually re-implements what a library already does, or handles cases
// one by one. A size decision (an ADR and an entry in go/obligations-decisions.toml) lets one unit
// have a larger port, up to the maximum it names; gate says so in the detail and in a note.
func sizeCheck(files []*goFile, m *core.Manifest, sources []string, readErr error, repo string, notes *[]string) Check {
	if readErr != nil {
		return fail("size", "the original's source could not be read: "+readErr.Error())
	}
	source := 0
	for _, p := range sources {
		if data, err := os.ReadFile(p); err == nil {
			source += sourceLines(string(data), m.Language)
		}
	}
	if source == 0 {
		return fail("size", "no lines of "+m.Language.DisplayName()+" were found for the unit "+m.Unit+", so the port's size has nothing to be measured against")
	}
	goLines := 0
	for _, f := range production(files) {
		goLines += goCodeLines(f.Src)
	}
	growth := float64(goLines) / float64(source)
	head := fmt.Sprintf("%s of Go for %s of %s (%.1fx)", count(goLines, "line"), count(source, "line"), m.Language.DisplayName(), growth)
	fits := func(max float64) bool { return float64(goLines) <= max*float64(source)+allowance }
	if fits(MaxGrowth) {
		return pass("size", head)
	}
	allowed, err := SizeAllowance(repo, m.Unit)
	switch {
	case err != nil:
		return Check{Name: "size", Status: Fail, Detail: fmt.Sprintf("%s; the size decisions could not be read: %v", head, err),
			Fix: "fix " + DecisionsFile + " as the faults say, or fold repeated code"}
	case allowed != nil && fits(allowed.Max):
		*notes = append(*notes, fmt.Sprintf("`size` passed at %.1fx on %s of %s, which allows up to %gx: %s", growth, allowed.ADR, ADRFile, allowed.Max, allowed.Reason))
		return pass("size", fmt.Sprintf("%s; allowed up to %gx by %s: %s", head, allowed.Max, allowed.ADR, allowed.Reason))
	case allowed != nil:
		return Check{Name: "size", Status: Fail, Detail: fmt.Sprintf("%s; over the %gx that %s allows", head, allowed.Max, allowed.ADR),
			Fix: "use the modules `go-anything analyze` lists and fold repeated code, or ask for a larger decision"}
	}
	return Check{Name: "size", Status: Fail,
		Detail: fmt.Sprintf("%s; over %gx usually means code a library already provides, or a case handled one by one", head, MaxGrowth),
		Fix:    "use the modules `go-anything analyze` lists and fold repeated code"}
}
