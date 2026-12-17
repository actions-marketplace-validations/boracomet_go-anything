package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// scaffolded bridges exports() as TS and replaces port.go with src.
func scaffolded(t *testing.T, src string) string {
	t.Helper()
	out, err := Scaffold(Options{Root: repo(t), Unit: "m.py", Lang: core.LangTS, Keep: []string{"h"}}, exports())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out.ModuleDir, core.PortFile), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return out.ModuleDir
}

const refreshedPort = `package port

import "{{lib}}/goany"

type Stack struct{ items []string }

func NewStack(capacity int64) (*Stack, error) { return &Stack{}, nil }

func (s *Stack) Push(item *string) (goany.Value, error) { return goany.Null(), nil }

func F(a *[]int64) (*string, error) { return nil, nil }
`

func TestRefreshReadsChangedTypesOfFunctionsAndMethods(t *testing.T) {
	dir := scaffolded(t, strings.ReplaceAll(refreshedPort, "{{lib}}", "m_go"))
	r, err := Refresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"`f` takes `a` as int[] (was int)", "`f` changes `a` in place", "`f` returns string | undefined (was int)",
		"`push` takes `item` as string | undefined (was string)", "`push` returns unknown (was int)",
	}
	if strings.Join(r.Changes, "\n") != strings.Join(want, "\n") {
		t.Fatalf("changes:\n%s\nwant:\n%s", strings.Join(r.Changes, "\n"), strings.Join(want, "\n"))
	}
	if strings.Join(r.Functions, ",") != "f,class Stack" {
		t.Fatal(r.Functions)
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if e := m.Exports[0]; e.Params[0].TSType != "int[]" || e.Mutates[0] != "a" || e.Returns != "string | undefined" {
		t.Fatalf("%+v", e)
	}
	if p := m.Classes[0].Methods[0]; p.Params[0].TSType != "string | undefined" || p.Returns != "unknown" {
		t.Fatalf("%+v", p)
	}
	wire, _ := os.ReadFile(filepath.Join(dir, "wire.go"))
	for _, w := range []string{"port.F(&arg0)", `goany.Arg(a, 0, "item", goany.Ptr(goany.String))`, "goany.EncJSON(out)"} {
		if !strings.Contains(string(wire), w) {
			t.Errorf("wire.go lacks %q", w)
		}
	}
	cjs, _ := os.ReadFile(filepath.Join(dir, "index.cjs"))
	if !strings.Contains(string(cjs), `return call("f", [a], [[0, "a"]])`) {
		t.Errorf("index.cjs does not write a back:\n%s", cjs)
	}
}

func TestRefreshRefusesWhatTheWireCannotCarry(t *testing.T) {
	for want, src := range map[string]string{
		"takes 2 parameters":                   "package port\n\nfunc F(a, b int64) (int64, error) { return 0, nil }\n",
		"int does not cross the wire":          "package port\n\nfunc F(a int) (int64, error) { return 0, nil }\n",
		"returns (int64): a port returns":      "package port\n\nfunc F(a int64) int64 { return 0 }\n",
		"has no func NewStack":                 "package port\n\nfunc F(a int64) (int64, error) { return 0, nil }\n",
		"returns (Stack, error), want":         "package port\n\ntype Stack struct{}\n\nfunc F(a int64) (int64, error) { return 0, nil }\n\nfunc NewStack(capacity int64) (Stack, error) { return Stack{}, nil }\n",
		"has no method Stack.Push":             "package port\n\ntype Stack struct{}\n\nfunc F(a int64) (int64, error) { return 0, nil }\n\nfunc NewStack(capacity int64) (*Stack, error) { return nil, nil }\n",
		"a constructor or method cannot print": "package port\n\nimport \"strings\"\n\ntype Stack struct{}\n\nfunc F(a int64) (int64, error) { return 0, nil }\n\nfunc NewStack(capacity int64) (*Stack, error) { return nil, nil }\n\nfunc (s *Stack) Push(item string, stdout *strings.Builder) (int64, error) { return 0, nil }\n",
		"cannot change its caller's arguments": "package port\n\ntype Stack struct{}\n\nfunc F(a int64) (int64, error) { return 0, nil }\n\nfunc NewStack(capacity int64) (*Stack, error) { return nil, nil }\n\nfunc (s *Stack) Push(item *[]string) (int64, error) { return 0, nil }\n",
		"does not parse":                       "package port\n\nfunc F(",
	} {
		dir := scaffolded(t, src)
		before, _ := os.ReadFile(filepath.Join(dir, "wire.go"))
		if _, err := Refresh(dir); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
		if after, _ := os.ReadFile(filepath.Join(dir, "wire.go")); string(after) != string(before) {
			t.Errorf("%q: a refused refresh wrote wire.go", want)
		}
	}
}

func TestDialectIsTheReverseOfTheGoTypes(t *testing.T) {
	for goType, want := range map[string]string{
		"string": "string", "float64": "number", "int64": "int", "bool": "boolean", "goany.Value": "unknown",
		"[]*int64": "(int | undefined)[]", "*goany.Map[[]string]": "Record<string, string[]>", "*bool": "boolean | undefined",
	} {
		if got, err := dialect(core.LangTS, goType); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", goType, got, err, want)
		}
	}
	if got, _ := dialect(core.LangPython, "[]byte"); got != "pybytes" {
		t.Error(got)
	}
	if _, err := dialect(core.LangTS, "[]byte"); err == nil {
		t.Error("TS bytes were given a type")
	}
}

// A port that does not define one of the unit's functions refreshes: the generated side binds
// what port.go has, the manifest keeps the function, and the change says its calls go to the
// original (rust-anything's refresh binds what port.rs has).
func TestRefreshLeavesAFunctionThePortDropsToTheOriginal(t *testing.T) {
	dir := scaffolded(t, strings.ReplaceAll(refreshedPort, "func F(a *[]int64) (*string, error) { return nil, nil }\n", ""))
	r, err := Refresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(r.Changes, "\n"), "`f` is not in port/port.go") {
		t.Errorf("changes: %v", r.Changes)
	}
	wire, _ := os.ReadFile(filepath.Join(dir, "wire.go"))
	if strings.Contains(string(wire), "port.F(") {
		t.Error("wire.go still calls port.F")
	}
	m, err := core.ReadManifest(dir)
	if err != nil || len(m.Exports) != 1 || m.Exports[0].Name != "f" {
		t.Errorf("the manifest dropped f: %+v %v", m, err)
	}
}

// A port split over files is read as `go build` reads the package: every non-test file of port/,
// not port.go alone; test files, files of another package excluded by a build constraint, and
// files for another platform are not read.
func TestRefreshReadsAPortSplitOverFiles(t *testing.T) {
	src := strings.ReplaceAll(refreshedPort, "{{lib}}", "m_go")
	dir := scaffolded(t, "package port\n\n// The port is in the other files.\n")
	portDir := filepath.Join(dir, filepath.Dir(core.PortFile))
	stack, _, _ := strings.Cut(src, "func F(")
	files := map[string]string{
		"stack.go": stack,
		"f.go":     "package port\n\ntype Ints = []int64\n\nfunc F(a *Ints) (*string, error) { return nil, nil }\n",
		// Neither of these may be read: each would refuse the refresh if it were.
		"f_test.go":    "package port\n\nfunc F(a, b int64) (int64, error) { return 0, nil }\n",
		"other_off.go": "//go:build ignore\n\npackage port\n\nfunc F(a int) int64 { return 0 }\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(portDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := Refresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(r.Functions, ",") != "f,class Stack" {
		t.Fatal(r.Functions)
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if e := m.Exports[0]; e.Params[0].TSType != "int[]" || e.Returns != "string | undefined" {
		t.Fatalf("%+v", e)
	}
	if p := m.Classes[0].Methods[0]; p.Returns != "unknown" {
		t.Fatalf("%+v", p)
	}
}

// Upstream #1832: a manifest whose name climbs out of the module is refused before any write.
func TestRefreshRefusesANameThatWritesOutsideTheModule(t *testing.T) {
	dir := scaffolded(t, strings.ReplaceAll(refreshedPort, "{{lib}}", "m_go"))
	path := filepath.Join(dir, core.ManifestFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(data), `"`+m.ModuleName+`"`, `"../../../OUTSIDE"`, 1)
	if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Refresh(dir); err == nil || !strings.Contains(err.Error(), "module name") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "../../../OUTSIDE")); err == nil {
		t.Fatal("refresh wrote outside the module")
	}
}
