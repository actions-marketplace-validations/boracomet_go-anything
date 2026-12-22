package equiv

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"io/fs"
	"math/big"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/boundaries"
)

// Two ports of one function part at a value one of them compares with, and that value can be in
// neither the original nor the recording: a fast path for texts over 64 bytes, a table for the
// numbers below 100. These are the constants the functions of a port compare with, and after them
// the other literals they hold.

// maxText is the longest text constant that is tried as an argument, maxLength the longest text or
// list that is made to reach a compared length.
const (
	maxText   = 200
	maxLength = 4096
)

// portCode is the Go code of a port's folder, all its files together.
type portCode struct {
	// funcs are its functions and methods by name. Two with one name (methods of two types, or
	// functions of two packages) are both read.
	funcs map[string][]*ast.FuncDecl
	// values are its package-level constants and variables that have an initializer.
	values map[string]ast.Expr
	// outside: a file imports a package that reaches out of the process.
	outside bool
	fset    *token.FileSet
}

// reachesOut are the packages through which a port can touch files, processes or the network. A
// text such as a path or a command in such a port is not tried as an argument.
func reachesOut(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return slices.Contains([]string{"os", "net", "syscall", "plugin"}, first) || path == "io/ioutil" || path == "path/filepath"
}

// readPort parses the Go files under dir that are not tests. One that does not parse is left out:
// the build says what is wrong with it.
func readPort(dir string) *portCode {
	p := &portCode{funcs: map[string][]*ast.FuncDecl{}, values: map[string]ast.Expr{}, fset: token.NewFileSet()}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(p.fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil
		}
		for _, i := range f.Imports {
			if name, err := strconv.Unquote(i.Path.Value); err == nil && reachesOut(name) {
				p.outside = true
			}
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				p.funcs[d.Name.Name] = append(p.funcs[d.Name.Name], d)
			case *ast.GenDecl:
				for _, s := range d.Specs {
					v, ok := s.(*ast.ValueSpec)
					if !ok || len(v.Values) != len(v.Names) {
						continue
					}
					for i, n := range v.Names {
						p.values[n.Name] = v.Values[i]
					}
				}
			}
		}
		return nil
	})
	return p
}

// role is how a constant is used, the most telling first.
type role int

const (
	compared role = iota
	otherUse
)

type literal struct {
	role role
	c    boundaries.Constant
}

// constants are the constants the function or method called name compares with, or holds, itself
// or in what it calls inside the port: at most boundaries.MaxPerFunction, the compared ones first.
func (p *portCode) constants(name string) []boundaries.Constant {
	r := &reader{port: p, seen: map[string]bool{}}
	r.visit(name)
	slices.SortStableFunc(r.found, func(a, b literal) int { return int(a.role - b.role) })
	var out []boundaries.Constant
	have := map[string]bool{}
	for _, l := range r.found {
		if key := l.c.Key(); !have[key] && len(out) < boundaries.MaxPerFunction {
			have[key] = true
			out = append(out, l.c)
		}
	}
	return out
}

type reader struct {
	port  *portCode
	seen  map[string]bool
	found []literal
}

// visit reads the functions called name and, through the names they use, what they call.
func (r *reader) visit(name string) {
	if r.seen[name] {
		return
	}
	r.seen[name] = true
	for _, f := range r.port.funcs[name] {
		if f.Body != nil {
			r.walk(f.Body, otherUse)
		}
	}
	if v, ok := r.port.values[name]; ok {
		r.walk(v, otherUse)
	}
}

func (r *reader) walk(n ast.Node, use role) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BinaryExpr:
			switch n.Op {
			case token.LSS, token.LEQ, token.GTR, token.GEQ, token.EQL, token.NEQ:
				length := isLength(n.X) || isLength(n.Y)
				for _, side := range []ast.Expr{n.X, n.Y} {
					if v := r.value(side, 0); v != nil {
						r.add(side, v, compared, length)
					} else {
						r.walk(side, otherUse)
					}
				}
				return false
			}
		case *ast.CaseClause:
			for _, e := range n.List {
				if v := r.value(e, 0); v != nil {
					r.add(e, v, compared, false)
				} else {
					r.walk(e, use)
				}
			}
			for _, s := range n.Body {
				r.walk(s, otherUse)
			}
			return false
		case *ast.CallExpr:
			if saysAnError(n.Fun) {
				return false // the text of an error is not an input
			}
		case *ast.BasicLit:
			if v := r.value(n, 0); v != nil {
				r.add(n, v, use, false)
			}
		case *ast.UnaryExpr:
			if v := r.value(n, 0); v != nil {
				r.add(n, v, use, false)
				return false
			}
		case *ast.Ident:
			r.visit(n.Name)
		}
		return true
	})
}

// isLength: the expression is the length of something, so the constant on its other side is one.
func isLength(e ast.Expr) bool {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	switch f := c.Fun.(type) {
	case *ast.Ident:
		// len(x), and int64(len(x)).
		return f.Name == "len" || len(c.Args) == 1 && isLength(c.Args[0])
	case *ast.SelectorExpr:
		return f.Sel.Name == "Len" || strings.HasPrefix(f.Sel.Name, "RuneCount")
	}
	return false
}

func saysAnError(fun ast.Expr) bool {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name == "panic"
	case *ast.SelectorExpr:
		x, ok := f.X.(*ast.Ident)
		return ok && (x.Name == "errors" && f.Sel.Name == "New" || x.Name == "fmt" && f.Sel.Name == "Errorf")
	}
	return false
}

// value is what a constant expression stands for, nil when the expression is not one: a literal,
// a constant of the package, arithmetic on them, a conversion of one.
func (r *reader) value(e ast.Expr, depth int) constant.Value {
	if depth > 8 {
		return nil
	}
	known := func(v constant.Value) constant.Value {
		if v == nil || v.Kind() == constant.Unknown {
			return nil
		}
		return v
	}
	switch e := e.(type) {
	case *ast.BasicLit:
		return known(constant.MakeFromLiteral(e.Value, e.Kind, 0))
	case *ast.ParenExpr:
		return r.value(e.X, depth+1)
	case *ast.Ident:
		if v, ok := r.port.values[e.Name]; ok {
			return r.value(v, depth+1)
		}
	case *ast.UnaryExpr:
		if x := r.value(e.X, depth+1); x != nil && x.Kind() != constant.String && (e.Op == token.SUB || e.Op == token.ADD) {
			return known(constant.UnaryOp(e.Op, x, 0))
		}
	case *ast.BinaryExpr:
		x, y := r.value(e.X, depth+1), r.value(e.Y, depth+1)
		if x == nil || y == nil || (x.Kind() == constant.String) != (y.Kind() == constant.String) {
			return nil
		}
		switch e.Op {
		case token.ADD:
			return known(constant.BinaryOp(x, e.Op, y))
		case token.SUB, token.MUL:
			if x.Kind() != constant.String {
				return known(constant.BinaryOp(x, e.Op, y))
			}
		case token.SHL:
			if n, ok := wholeNumber(y); ok && n >= 0 && n < 64 && x.Kind() == constant.Int {
				return known(constant.Shift(x, e.Op, uint(n)))
			}
		}
	case *ast.CallExpr:
		if f, ok := e.Fun.(*ast.Ident); ok && len(e.Args) == 1 {
			switch f.Name {
			case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "float32", "float64", "byte", "rune", "string":
				if v := r.value(e.Args[0], depth+1); v != nil && (v.Kind() == constant.String) == (f.Name == "string") {
					return v
				}
			}
		}
	}
	return nil
}

// wholeNumber is an integer constant that fits an int64.
func wholeNumber(v constant.Value) (int64, bool) {
	if v.Kind() != constant.Int {
		return 0, false
	}
	return constant.Int64Val(v)
}

func isCharacter(e ast.Expr) bool {
	l, ok := ast.Unparen(e).(*ast.BasicLit)
	return ok && l.Kind == token.CHAR
}

// add notes the constant e stands for, whose value is v.
func (r *reader) add(e ast.Expr, v constant.Value, use role, length bool) {
	c := boundaries.Constant{Line: r.port.fset.Position(e.Pos()).Line}
	switch v.Kind() {
	case constant.String:
		c.Text = constant.StringVal(v)
		if c.Text == "" || len(c.Text) > maxText || !utf8.ValidString(c.Text) {
			return
		}
	case constant.Int, constant.Float:
		x, ok := new(big.Rat).SetString(v.ExactString())
		if !ok || !small(x) {
			return
		}
		c.Number, c.Step = x, lastDigit(x)
		if c.Length = length; length && (!x.IsInt() || x.Sign() < 0 || x.Cmp(big.NewRat(maxLength, 1)) > 0) {
			return
		}
		if n, ok := wholeNumber(v); ok && isCharacter(e) && n > 0 {
			// `'a'` is a number to Go, and the text it is about holds the character.
			c = boundaries.Constant{Text: string(rune(n)), Line: c.Line}
		}
	default:
		return
	}
	r.found = append(r.found, literal{use, c})
}

// small: the number is within what a binary64 holds, so math on it stays cheap.
func small(x *big.Rat) bool {
	return x.Num().BitLen() <= 1100 && x.Denom().BitLen() <= 1100
}

// lastDigit is one unit of the last decimal digit of x: 1 for 7350, 1/100 for 0.25.
func lastDigit(x *big.Rat) *big.Rat {
	step := big.NewRat(1, 1)
	scaled := new(big.Rat).Set(x)
	for range 17 {
		if scaled.IsInt() {
			break
		}
		scaled.Mul(scaled, big.NewRat(10, 1))
		step.Mul(step, big.NewRat(1, 10))
	}
	return step
}
