// Package mutate tests whether a Go port's recorded cases catch small deliberate bugs planted
// into a temporary copy of the port with go/ast. Ported from rust-anything's src/mutation.rs and
// src/mutation/ (MIT) and adapted to Go.
package mutate

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Kind identifies the class of synthetic fault planted at an AST site.
type Kind string

const (
	KindComparison  Kind = "comparison"
	KindOffByOne    Kind = "off_by_one"
	KindNegation    Kind = "negation"
	KindConstant    Kind = "constant"
	KindEarlyReturn Kind = "early_return"
)

// Edit is one single-site source replacement within a port .go file.
type Edit struct {
	File        string // slash-separated path relative to module root
	Line        int    // 1-based line number
	Column      int    // 1-based column number
	Kind        Kind
	Description string
	Start       int // byte offset into File
	End         int // byte offset into File
	Replacement string
}

// Apply returns src with this single byte-range edit applied.
func (e Edit) Apply(src []byte) []byte {
	out := make([]byte, 0, len(src)-(e.End-e.Start)+len(e.Replacement))
	out = append(out, src[:e.Start]...)
	out = append(out, e.Replacement...)
	out = append(out, src[e.End:]...)
	return out
}

// DiscoverEdits finds all supported mutation sites across non-test .go files under moduleDir/port.
// Results are deduplicated and returned in deterministic (file, offset, kind, description) order.
func DiscoverEdits(moduleDir string) ([]Edit, error) {
	portDir := filepath.Join(moduleDir, "port")
	var files []string
	err := filepath.WalkDir(portDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".go") && !strings.HasSuffix(d.Name(), "_test.go") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scanning port/: %w", err)
	}
	sort.Strings(files)

	var all []Edit
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(moduleDir, path)
		if err != nil {
			rel = path
		}
		edits, err := discoverFileEdits(filepath.ToSlash(rel), src)
		if err != nil {
			return nil, err
		}
		all = append(all, edits...)
	}
	return dedupeAndSort(all), nil
}

func discoverFileEdits(relPath string, src []byte) ([]Edit, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, relPath, src, 0)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", relPath, err)
	}
	tf := fset.File(file.Pos())
	if tf == nil {
		return nil, nil
	}

	var edits []Edit
	add := func(startPos, endPos token.Pos, kind Kind, desc, replacement string) {
		if !startPos.IsValid() || !endPos.IsValid() {
			return
		}
		start := tf.Offset(startPos)
		end := tf.Offset(endPos)
		if start < 0 || end < start || end > len(src) {
			return
		}
		if string(src[start:end]) == replacement {
			return
		}
		pos := fset.Position(startPos)
		edits = append(edits, Edit{
			File:        relPath,
			Line:        pos.Line,
			Column:      pos.Column,
			Kind:        kind,
			Description: desc,
			Start:       start,
			End:         end,
			Replacement: replacement,
		})
	}

	sliceOf := func(node ast.Node) string {
		if node == nil || !node.Pos().IsValid() || !node.End().IsValid() {
			return ""
		}
		s := tf.Offset(node.Pos())
		e := tf.Offset(node.End())
		if s < 0 || e < s || e > len(src) {
			return ""
		}
		return string(src[s:e])
	}

	// Only mutate executable function and method bodies; skip imports, types, struct tags,
	// and package-level const blocks (where iota or array lengths live).
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		visitBlock(fn.Body, sliceOf, add)
	}
	return edits, nil
}

type (
	addEditFn func(start, end token.Pos, kind Kind, desc, replacement string)
	sliceFn   func(ast.Node) string
)

func visitBlock(block *ast.BlockStmt, sliceOf sliceFn, add addEditFn) {
	if block == nil {
		return
	}
	for i, stmt := range block.List {
		// Dropped early return: an `if` without `else` followed by later statements whose body
		// ends with `return ...`. Replacing only the return statement preserves variable usage in
		// the condition so the mutant compiles cleanly.
		if i < len(block.List)-1 {
			if ifStmt, ok := stmt.(*ast.IfStmt); ok && ifStmt.Else == nil && len(ifStmt.Body.List) > 0 {
				if ret, ok := ifStmt.Body.List[len(ifStmt.Body.List)-1].(*ast.ReturnStmt); ok {
					add(ret.Pos(), ret.End(), KindEarlyReturn, "drop early return", "/* dropped early return */")
				}
			}
		}
		visitStmt(stmt, sliceOf, add)
	}
}

func visitStmt(stmt ast.Stmt, sliceOf sliceFn, add addEditFn) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		visitBlock(s, sliceOf, add)
	case *ast.IfStmt:
		visitStmt(s.Init, sliceOf, add)
		visitExpr(s.Cond, sliceOf, add)
		// Negate a non-negated condition in `if cond` unless it is already a comparison or `!`.
		if s.Cond != nil {
			if _, isUnaryNot := s.Cond.(*ast.UnaryExpr); !isUnaryNot {
				if bin, isBin := s.Cond.(*ast.BinaryExpr); !isBin || !isComparisonOrLogic(bin.Op) {
					if raw := sliceOf(s.Cond); raw != "" {
						add(s.Cond.Pos(), s.Cond.End(), KindNegation, "negate if condition", "!("+raw+")")
					}
				}
			}
		}
		visitBlock(s.Body, sliceOf, add)
		visitStmt(s.Else, sliceOf, add)
	case *ast.ForStmt:
		visitStmt(s.Init, sliceOf, add)
		visitExpr(s.Cond, sliceOf, add)
		visitStmt(s.Post, sliceOf, add)
		visitBlock(s.Body, sliceOf, add)
	case *ast.RangeStmt:
		visitExpr(s.X, sliceOf, add)
		visitBlock(s.Body, sliceOf, add)
	case *ast.SwitchStmt:
		visitStmt(s.Init, sliceOf, add)
		visitExpr(s.Tag, sliceOf, add)
		visitBlock(s.Body, sliceOf, add)
	case *ast.TypeSwitchStmt:
		visitStmt(s.Init, sliceOf, add)
		visitBlock(s.Body, sliceOf, add)
	case *ast.CaseClause:
		for _, e := range s.List {
			visitExpr(e, sliceOf, add)
		}
		for _, sub := range s.Body {
			visitStmt(sub, sliceOf, add)
		}
	case *ast.ReturnStmt:
		for _, r := range s.Results {
			visitExpr(r, sliceOf, add)
		}
	case *ast.AssignStmt:
		// Only mutate RHS expressions, never LHS targets.
		for _, rhs := range s.Rhs {
			visitExpr(rhs, sliceOf, add)
		}
	case *ast.ExprStmt:
		visitExpr(s.X, sliceOf, add)
	case *ast.IncDecStmt:
		if s.Tok == token.INC {
			add(s.TokPos, s.TokPos+2, KindOffByOne, "++ -> --", "--")
		} else if s.Tok == token.DEC {
			add(s.TokPos, s.TokPos+2, KindOffByOne, "-- -> ++", "++")
		}
	case *ast.DeclStmt:
		if gd, ok := s.Decl.(*ast.GenDecl); ok && gd.Tok == token.VAR {
			for _, spec := range gd.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok {
					for _, v := range vs.Values {
						visitExpr(v, sliceOf, add)
					}
				}
			}
		}
	case *ast.DeferStmt:
		visitExpr(s.Call, sliceOf, add)
	case *ast.GoStmt:
		visitExpr(s.Call, sliceOf, add)
	case *ast.SendStmt:
		visitExpr(s.Value, sliceOf, add)
	case *ast.LabeledStmt:
		visitStmt(s.Stmt, sliceOf, add)
	}
}

func visitExpr(expr ast.Expr, sliceOf sliceFn, add addEditFn) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.BinaryExpr:
		opEnd := e.OpPos + token.Pos(len(e.Op.String()))
		switch e.Op {
		case token.EQL:
			add(e.OpPos, opEnd, KindComparison, "== -> !=", "!=")
		case token.NEQ:
			add(e.OpPos, opEnd, KindComparison, "!= -> ==", "==")
		case token.LSS:
			add(e.OpPos, opEnd, KindComparison, "< -> <=", "<=")
		case token.LEQ:
			add(e.OpPos, opEnd, KindComparison, "<= -> <", "<")
		case token.GTR:
			add(e.OpPos, opEnd, KindComparison, "> -> >=", ">=")
		case token.GEQ:
			add(e.OpPos, opEnd, KindComparison, ">= -> >", ">")
		case token.LAND:
			add(e.OpPos, opEnd, KindComparison, "&& -> ||", "||")
		case token.LOR:
			add(e.OpPos, opEnd, KindComparison, "|| -> &&", "&&")
		case token.ADD:
			if !isStringLit(e.X) && !isStringLit(e.Y) {
				add(e.OpPos, opEnd, KindOffByOne, "+ -> -", "-")
			}
		case token.SUB:
			add(e.OpPos, opEnd, KindOffByOne, "- -> +", "+")
		}
		visitExpr(e.X, sliceOf, add)
		visitExpr(e.Y, sliceOf, add)
	case *ast.UnaryExpr:
		switch e.Op {
		case token.NOT:
			if raw := sliceOf(e.X); raw != "" {
				add(e.Pos(), e.End(), KindNegation, "drop !", raw)
			}
		case token.SUB:
			if raw := sliceOf(e.X); raw != "" {
				add(e.Pos(), e.End(), KindNegation, "drop unary -", raw)
			}
		}
		visitExpr(e.X, sliceOf, add)
	case *ast.BasicLit:
		switch e.Kind {
		case token.INT:
			if v, err := strconv.ParseInt(e.Value, 0, 64); err == nil {
				switch v {
				case 0:
					add(e.Pos(), e.End(), KindOffByOne, "0 -> 1", "1")
				case 1:
					add(e.Pos(), e.End(), KindOffByOne, "1 -> 0", "0")
					add(e.Pos(), e.End(), KindOffByOne, "1 -> 2", "2")
				default:
					if v < math.MaxInt64 {
						next := strconv.FormatInt(v+1, 10)
						add(e.Pos(), e.End(), KindOffByOne, fmt.Sprintf("%s -> %s", e.Value, next), next)
					}
					if v > 0 {
						prev := strconv.FormatInt(v-1, 10)
						add(e.Pos(), e.End(), KindOffByOne, fmt.Sprintf("%s -> %s", e.Value, prev), prev)
					}
				}
			}
		case token.FLOAT:
			if v, err := strconv.ParseFloat(e.Value, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
				if v == 0 {
					add(e.Pos(), e.End(), KindConstant, e.Value+" -> 1.0", "1.0")
				} else {
					add(e.Pos(), e.End(), KindConstant, e.Value+" -> 0.0", "0.0")
				}
			}
		case token.STRING:
			if unq, err := strconv.Unquote(e.Value); err == nil {
				if unq == "" {
					add(e.Pos(), e.End(), KindConstant, `"" -> "mutated"`, `"mutated"`)
				} else {
					add(e.Pos(), e.End(), KindConstant, "string constant -> empty", `""`)
				}
			}
		}
	case *ast.Ident:
		switch e.Name {
		case "true":
			add(e.Pos(), e.End(), KindConstant, "true -> false", "false")
		case "false":
			add(e.Pos(), e.End(), KindConstant, "false -> true", "true")
		}
	case *ast.ParenExpr:
		visitExpr(e.X, sliceOf, add)
	case *ast.CallExpr:
		for _, arg := range e.Args {
			visitExpr(arg, sliceOf, add)
		}
	case *ast.IndexExpr:
		visitExpr(e.X, sliceOf, add)
		visitExpr(e.Index, sliceOf, add)
	case *ast.SliceExpr:
		visitExpr(e.X, sliceOf, add)
		visitExpr(e.Low, sliceOf, add)
		visitExpr(e.High, sliceOf, add)
		visitExpr(e.Max, sliceOf, add)
	case *ast.CompositeLit:
		for _, elt := range e.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				visitExpr(kv.Value, sliceOf, add)
			} else {
				visitExpr(elt, sliceOf, add)
			}
		}
	case *ast.FuncLit:
		visitBlock(e.Body, sliceOf, add)
	case *ast.StarExpr:
		visitExpr(e.X, sliceOf, add)
	case *ast.SelectorExpr:
		visitExpr(e.X, sliceOf, add)
	}
}

func isComparisonOrLogic(op token.Token) bool {
	switch op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.LAND, token.LOR:
		return true
	}
	return false
}

func isStringLit(expr ast.Expr) bool {
	lit, ok := expr.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING
}

func dedupeAndSort(edits []Edit) []Edit {
	sort.Slice(edits, func(i, j int) bool {
		a, b := edits[i], edits[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		if a.End != b.End {
			return a.End < b.End
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Description != b.Description {
			return a.Description < b.Description
		}
		return a.Replacement < b.Replacement
	})
	out := make([]Edit, 0, len(edits))
	for _, e := range edits {
		if len(out) > 0 {
			p := out[len(out)-1]
			if p.File == e.File && p.Start == e.Start && p.End == e.End && p.Replacement == e.Replacement {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}
