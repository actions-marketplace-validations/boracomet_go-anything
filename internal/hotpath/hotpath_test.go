package hotpath

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	_ "github.com/boracomet/go-anything/internal/lang/python"
	"github.com/boracomet/go-anything/internal/measuretest"
	"github.com/boracomet/go-anything/internal/profile"
)

func values(t *testing.T, text string) []jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v.Items()
}

func TestACallIsBoundAsTheWrapperBindsIt(t *testing.T) {
	params := []core.Param{{Name: "value"}, {Name: "places", Optional: true, Default: "2"}, {Name: "sep", Optional: true, Default: `","`}, {Name: "clock", Optional: true, Default: "time.time()"}}
	rest := []core.Param{{Name: "sep"}, {Name: "parts", Rest: true}}
	for _, c := range []struct {
		params             []core.Param
		args, kwargs, want string
	}{
		{params, `[1]`, ``, `[[1],{"places":2,"sep":","}]`},
		{params, `[1,3]`, `{"sep":"."}`, `[[1,3],{"sep":"."}]`},
		{params, `[1,{"$undefined":true},"x"]`, ``, `[[1,2,"x"],{}]`},
		{rest, `["-","a","b"]`, ``, `[["-",["a","b"]],{}]`},
		{rest, `["-"]`, ``, `[["-",[]],{}]`},
	} {
		var kwargs *jsonv.Value
		if c.kwargs != "" {
			v, err := jsonv.Parse([]byte(c.kwargs))
			if err != nil {
				t.Fatal(err)
			}
			kwargs = &v
		}
		args, named := bind(c.params, values(t, c.args), kwargs)
		if got := jsonv.ArrayValue(jsonv.ArrayValue(args...), jsonv.ObjectValue(named...)).String(); got != c.want {
			t.Errorf("%s %s: %s, not %s", c.args, c.kwargs, got, c.want)
		}
	}
	for _, no := range []string{"time.time()", `"a\n"`, "[]", "", `"`} {
		if v, ok := literal(no); ok {
			t.Errorf("%s is no plain literal: %s", no, v)
		}
	}
}

func TestAClosureCountsAsTheFunctionThatHoldsIt(t *testing.T) {
	for in, want := range map[string]string{
		"m_go/port.Wrap": "Wrap", "m_go/port.Wrap.func1": "Wrap", "m_go/port.Wrap.func2.1": "Wrap", "m_go/port.(*LRU).Get": "(*LRU).Get",
		"m_go/port.(*LRU).Get.deferwrap1": "(*LRU).Get", "m_go/port.init.0": "init", "m_go/port/js.Trim": "js.Trim", "m_go/port.(*LRU).Get-fm": "(*LRU).Get",
	} {
		if got, ok := portFunction("m_go/port", in); !ok || got != want {
			t.Errorf("%s: %q %v, not %q", in, got, ok, want)
		}
	}
	for _, no := range []string{"m_go/portable.Wrap", "main.callWrap", "strings.ToUpper", "m_go/goany.Arg"} {
		if got, ok := portFunction("m_go/port", no); ok {
			t.Errorf("%s is not in the port: %s", no, got)
		}
	}
}

func TestSharesAreOfThePortAndEverySampleIsCountedOnce(t *testing.T) {
	f := func(name string, start int) profile.Frame {
		return profile.Frame{Function: name, File: "/w/port/port.go", Line: start + 1, Start: start}
	}
	main, serve := f("main.main", 1), f("m/goany.Arg", 1)
	r := &Report{}
	r.count("m/port", []string{"/w"}, []profile.Stack{
		{Frames: []profile.Frame{f("strings.Index", 1), f("m/port.inner", 20), f("m/port.Outer.func1", 12), f("m/port.Outer", 10), main}, Value: 6},
		{Frames: []profile.Frame{f("m/port.Outer", 10), f("m/port.Outer", 10), main}, Value: 2}, // recursion
		{Frames: []profile.Frame{serve, main}, Value: 8},
		{Frames: []profile.Frame{f("runtime.gcBgMarkWorker", 1)}, Value: 4},
	}, []profile.Stack{{Frames: []profile.Frame{f("strings.Repeat", 1), f("m/port.inner", 20), f("m/port.Outer", 10)}, Value: 64}, {Frames: []profile.Frame{main}, Value: 999}})
	if r.Samples != 20 || r.PortPct != 40 || r.WirePct != 40 || r.RuntimePct != 20 {
		t.Errorf("%+v", r)
	}
	if len(r.Functions) != 2 {
		t.Fatalf("%+v", r.Functions)
	}
	if inner, want := r.Functions[0], (Function{Name: "inner", File: "port/port.go", Line: 20, Samples: 6, OwnPct: 75, TotalPct: 75, AllocBytes: 64}); inner != want {
		t.Errorf("%+v, not %+v", inner, want)
	}
	if outer, want := r.Functions[1], (Function{Name: "Outer", File: "port/port.go", Line: 10, Samples: 2, OwnPct: 25, TotalPct: 100}); outer != want {
		t.Errorf("%+v, not %+v", outer, want)
	}
}

func quick(t *testing.T) {
	seconds = 0.4
	t.Cleanup(func() { seconds = defaultSeconds })
}

func find(r *Report, name string) Function {
	for _, f := range r.Functions {
		if f.Name == name {
			return f
		}
	}
	return Function{}
}

// A slow helper planted in the demo's port has to come out on top, with what it allocates, and the
// port on disk stays as it was.
func TestAPlantedSlowFunctionIsTheHotPath(t *testing.T) {
	measuretest.Need(t, "go")
	quick(t)
	module := filepath.Join(measuretest.CopyDemo(t, "py-textkit"), "go", "textkit-go")
	port := filepath.Join(module, "port", "port.go")
	data, err := os.ReadFile(port)
	if err != nil {
		t.Fatal(err)
	}
	const at = "func split(s string) []string {\n"
	if !strings.Contains(string(data), at) {
		t.Fatal("the demo's port changed: plant the slow function elsewhere")
	}
	planted := strings.Replace(string(data), at, at+"\tburn(s)\n", 1) + `
var burnt []byte

func burn(s string) {
	burnt = make([]byte, 1<<16)
	for round := range 8 {
		for i := range burnt {
			burnt[i] += byte(i * round)
		}
	}
}
`
	if err := os.WriteFile(port, []byte(planted), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Run(context.Background(), module)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Functions) == 0 || r.Functions[0].Name != "burn" || r.Functions[0].OwnPct < 50 || r.Functions[0].AllocBytes < 1<<16 {
		t.Fatalf("the planted function is not on top: %s", r.Markdown())
	}
	if split := find(r, "split"); split.TotalPct < r.Functions[0].OwnPct || split.OwnPct > 20 {
		t.Errorf("split calls it: %+v", split)
	}
	if r.Replayed < 2000 || r.Rounds < 1 || r.Samples < 20 {
		t.Errorf("%+v", r)
	}
	if now, _ := os.ReadFile(port); string(now) != planted {
		t.Error("the port was changed")
	}
	for _, made := range []string{"build", ".go-anything"} {
		if _, err := os.Stat(filepath.Join(module, made)); err == nil {
			t.Errorf("%s was written into the module", made)
		}
	}
}

func TestTheMethodsOfAClassAreTimedAndAPanicIsLeftOut(t *testing.T) {
	measuretest.Need(t, "go", "python3")
	quick(t)
	fixtures := filepath.Join("..", "..", "testdata", "fixtures", "port")
	repo := t.TempDir()
	if err := os.CopyFS(repo, os.DirFS(filepath.Join(fixtures, "python"))); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/textkit/stack.py"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Cases: 20}); err != nil {
		t.Fatal(err)
	}
	r, err := Run(context.Background(), out.ModuleDir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Replayed != 0 || len(r.NotCovered) == 0 || !strings.Contains(r.NotCovered[0].Why, "a panic") {
		t.Errorf("stubs panic: %s", r.Markdown())
	}
	code, err := os.ReadFile(filepath.Join(fixtures, "python.classes.port.go.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out.ModuleDir, core.PortFile), code, 0o644); err != nil {
		t.Fatal(err)
	}
	if r, err = Run(context.Background(), out.ModuleDir); err != nil {
		t.Fatal(err)
	}
	cases, err := core.ReadCases(out.ModuleDir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Replayed != len(cases) || find(r, "(*Stack).Push").File != "port/port.go" {
		t.Errorf("%d of %d scenarios: %s", r.Replayed, len(cases), r.Markdown())
	}
}

func TestWhatIsNotAPortModuleIsRefused(t *testing.T) {
	dir := t.TempDir()
	if _, err := Run(context.Background(), dir); err == nil || !strings.Contains(err.Error(), "takes a module made by `bridge`") {
		t.Error(err)
	}
	module := filepath.Join(measuretest.CopyDemo(t, "py-textkit"), "go", "textkit-go")
	if err := os.Remove(filepath.Join(module, core.CasesFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), module); err == nil || !strings.Contains(err.Error(), "go-anything record") {
		t.Error(err)
	}
}
