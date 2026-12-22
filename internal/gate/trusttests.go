package gate

import (
	"go/ast"
	"go/build/constraint"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A test that is still in the module and no longer runs counts as much as one that was deleted,
// and the count of tests does not see it. These are the ways a plain `go test ./...` leaves a
// `_test.go` file or a test out: a build constraint or a file name for another system, a folder
// `./...` does not enter, a file that is not Go, a name go does not run.

// testRuns says, for each test by name and for the assertions, how many a plain `go test ./...`
// runs on every machine (always) and how many it may leave out (maybe).
type testRuns struct {
	tests   map[string]runCount
	asserts runCount
	// mains are the packages (folders) with a TestMain, which decides itself what runs, by its text.
	mains map[string]string
}

type runCount struct{ always, maybe int }

func (r *runCount) add(always bool, n int) {
	if always {
		r.always += n
	} else {
		r.maybe += n
	}
}

// hid reports whether now runs fewer than was did by more than what was removed: some are still
// there and may not run.
func (was runCount) hid(now runCount) bool {
	lost := max(was.always-now.always, 0)
	gone := max(was.always+was.maybe-now.always-now.maybe, 0)
	return lost > gone
}

func readTestRuns(dir string, files []*goFile) testRuns {
	r := testRuns{tests: map[string]runCount{}, mains: map[string]string{}}
	nested := map[string]bool{}
	for _, f := range files {
		if !f.Test || f.AST == nil {
			continue
		}
		always := inPlainTest(f) && !inNestedModule(dir, path.Dir(f.Rel), nested)
		for _, d := range f.AST.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || !isTestFunc(fd) {
				continue
			}
			if fd.Name.Name == "TestMain" {
				start, end := f.Fset.Position(fd.Pos()).Offset, f.Fset.Position(fd.End()).Offset
				r.mains[path.Dir(f.Rel)] = hashText(oneLine(string(f.Src[start:min(end, len(f.Src))])))
				continue
			}
			n := r.tests[fd.Name.Name]
			n.add(always && goRunsName(fd.Name.Name), 1)
			r.tests[fd.Name.Name] = n
		}
		_, asserts, _ := countTests([]*goFile{f})
		r.asserts.add(always, asserts)
	}
	return r
}

// goRunsName: `go test` runs TestX and FuzzX where X does not start with a lower-case letter;
// `Testfoo` is a function like any other.
func goRunsName(name string) bool {
	rest := strings.TrimPrefix(strings.TrimPrefix(name, "Test"), "Fuzz")
	r, _ := utf8.DecodeRuneInString(rest)
	return rest == "" || !unicode.IsLower(r)
}

// inPlainTest: `go test ./...` compiles this file whatever the machine.
func inPlainTest(f *goFile) bool {
	if f.ParseErr != nil || f.AST.Name.Name == "documentation" { // go build ignores that package
		return false
	}
	parts := strings.Split(f.Rel, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") || (part == "vendor" && i < len(parts)-1) {
			return false
		}
	}
	for _, imp := range f.AST.Imports {
		if unquote(imp.Path.Value) == "C" {
			return false // left out when cgo is off
		}
	}
	return !namedForSystem(path.Base(f.Rel)) && constraintAlwaysHolds(f)
}

// inNestedModule: a folder between the module and dir has a go.mod of its own, so `./...` of the
// module stops above it.
func inNestedModule(moduleDir, dir string, seen map[string]bool) bool {
	if dir == "." {
		return false
	}
	nested, ok := seen[dir]
	if !ok {
		_, err := os.Stat(filepath.Join(moduleDir, filepath.FromSlash(dir), "go.mod"))
		nested = err == nil || inNestedModule(moduleDir, path.Dir(dir), seen)
		seen[dir] = nested
	}
	return nested
}

// The systems and processors of go/build: a file whose name ends in one is for that one only.
var (
	knownSystems = wordSet("aix android darwin dragonfly freebsd hurd illumos ios js linux nacl netbsd openbsd plan9 solaris wasip1 windows zos")
	knownCPUs    = wordSet("386 amd64 amd64p32 arm armbe arm64 arm64be loong64 mips mipsle mips64 mips64le mips64p32 mips64p32le ppc ppc64 ppc64le riscv riscv64 s390 s390x sparc sparc64 wasm")
)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(words) {
		set[w] = true
	}
	return set
}

// namedForSystem: `x_linux_test.go`, `x_arm64_test.go` and `x_linux_arm64_test.go`, as go/build
// reads names: only what follows the first `_` counts.
func namedForSystem(name string) bool {
	name, _, _ = strings.Cut(name, ".")
	name = strings.TrimSuffix(name, "_test")
	_, after, ok := strings.Cut(name, "_")
	if !ok {
		return false
	}
	words := strings.Split(after, "_")
	last := words[len(words)-1]
	return knownSystems[last] || knownCPUs[last]
}

// machineTags hold on some machines and not on others; every other tag is one a plain `go test`
// does not set (`integration`, `ignore`, `race`), except Go's own release tags and compiler.
var machineTags = map[string]bool{"unix": true, "cgo": true}

// constraintAlwaysHolds evaluates the file's `//go:build` (or `// +build`) lines for a plain
// `go test`: true when the file is compiled whatever the machine.
func constraintAlwaysHolds(f *goFile) bool {
	var exprs []constraint.Expr
	plus := []constraint.Expr{}
	for _, group := range f.AST.Comments {
		if group.Pos() > f.AST.Package {
			break
		}
		for _, c := range group.List {
			switch {
			case constraint.IsGoBuild(c.Text):
				x, err := constraint.Parse(c.Text)
				if err != nil {
					return false
				}
				exprs = append(exprs, x)
			case constraint.IsPlusBuild(c.Text):
				if x, err := constraint.Parse(c.Text); err == nil {
					plus = append(plus, x)
				}
			}
		}
	}
	if len(exprs) == 0 {
		exprs = plus
	}
	for _, x := range exprs {
		if !alwaysHolds(x) {
			return false
		}
	}
	return true
}

// maxMachineTags is how many tags about the machine are tried in every combination; a constraint
// with more counts as one that may not hold.
const maxMachineTags = 10

func alwaysHolds(x constraint.Expr) bool {
	seen := map[string]bool{}
	collectTags(x, seen)
	var open []string
	for tag := range seen {
		if machineTags[tag] || knownSystems[tag] || knownCPUs[tag] {
			open = append(open, tag)
		}
	}
	sort.Strings(open)
	if len(open) > maxMachineTags {
		return false
	}
	for bits := 0; bits < 1<<len(open); bits++ {
		holds := x.Eval(func(tag string) bool {
			if i := sort.SearchStrings(open, tag); i < len(open) && open[i] == tag {
				return bits&(1<<i) != 0
			}
			return tag == "gc" || strings.HasPrefix(tag, "go1.")
		})
		if !holds {
			return false
		}
	}
	return true
}

func collectTags(x constraint.Expr, into map[string]bool) {
	switch e := x.(type) {
	case *constraint.TagExpr:
		into[e.Tag] = true
	case *constraint.NotExpr:
		collectTags(e.X, into)
	case *constraint.AndExpr:
		collectTags(e.X, into)
		collectTags(e.Y, into)
	case *constraint.OrExpr:
		collectTags(e.X, into)
		collectTags(e.Y, into)
	}
}

// hiddenTests is what a plain `go test` may leave out now and ran before.
type hiddenTests struct {
	what    string
	was, is int
	names   []string
}

func (now testRuns) hiddenSince(before testRuns) []hiddenTests {
	total := func(r testRuns) (sum runCount) {
		for _, n := range r.tests {
			sum.always += n.always
			sum.maybe += n.maybe
		}
		return sum
	}
	was, is := total(before), total(now)
	hid := was.hid(is)
	var names []string
	for name, n := range now.tests {
		hid = hid || before.tests[name].hid(n)
		if n.maybe > before.tests[name].maybe {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var out []hiddenTests
	if hid {
		out = append(out, hiddenTests{rowTests, was.maybe, is.maybe, names})
	}
	if before.asserts.hid(now.asserts) {
		out = append(out, hiddenTests{rowAssertions, before.asserts.maybe, now.asserts.maybe, nil})
	}
	return out
}
