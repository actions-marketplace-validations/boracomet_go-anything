package recording

import (
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

func defaulted(name string) core.Param {
	return core.Param{Name: name, TSType: "number", Optional: true, Default: "1"}
}

// `pformat(object, indent=1, width=80, depth=None, *, compact=False)`.
func pformat() core.Export {
	return core.Export{Name: "pformat", Params: []core.Param{{Name: "object", TSType: "unknown"}, defaulted("indent"), defaulted("width"), defaulted("depth"),
		{Name: "compact", TSType: "boolean", Optional: true, KeywordOnly: true}}}
}

const undef = `{"$undefined":true}`

// harness.rs `split_named_names_the_arguments_after_an_omitted_default`.
func TestSplitNamedNamesTheArgumentsAfterAnOmittedDefault(t *testing.T) {
	plain := pformat()
	plain.Params = plain.Params[:4]
	for _, c := range []struct {
		f          core.Export
		args, want string
	}{
		{pformat(), `["x",2,` + undef + `,3,true]`, `{"fn":"pformat","args":["x",2],"kwargs":{"depth":3,"compact":true}}`},
		// Every argument from the first one left out is named, and those left out are dropped.
		{pformat(), `["x",` + undef + `,` + undef + `,3,` + undef + `]`, `{"fn":"pformat","args":["x"],"kwargs":{"depth":3}}`},
		// Only arguments left out at the end: nothing to name, the driver drops them.
		{plain, `["x",2,` + undef + `,` + undef + `]`, `{"fn":"pformat","args":["x",2,` + undef + `,` + undef + `]}`},
	} {
		if got := SplitNamed(core.LangPython, c.f, parsed(t, c.args).Items()).Value().String(); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.args, got, c.want)
		}
	}
	// Another language's runtime has its own way to leave an argument out.
	args := `["x",2,` + undef + `,3]`
	if got := SplitNamed(core.LangTS, plain, parsed(t, args).Items()).Value().String(); got != `{"fn":"pformat","args":`+args+`}` {
		t.Error(got)
	}
}

// harness.rs `split_named_passes_none_where_a_parameter_cannot_be_left_out`.
func TestSplitNamedPassesNoneWhereAParameterCannotBeLeftOut(t *testing.T) {
	// `def f(a, b=1, /, c=1)`: b cannot be named, so c cannot be named past it.
	b := defaulted("b")
	b.PositionalOnly = true
	slash := core.Export{Name: "f", Params: []core.Param{{Name: "a", TSType: "number", PositionalOnly: true}, b, defaulted("c")}}
	// `def f(a, stop: int | None, c=1)`: no default, so undefined is None, as written.
	required := core.Export{Name: "f", Params: []core.Param{{Name: "a", TSType: "number"}, {Name: "stop", TSType: "int | undefined"}, defaulted("c")}}
	for _, f := range []core.Export{slash, required} {
		args := `[1,` + undef + `,5]`
		if got := SplitNamed(core.LangPython, f, parsed(t, args).Items()).Value().String(); got != `{"fn":"f","args":`+args+`}` {
			t.Error(got)
		}
	}
}

// inputs.rs `joined_reads_back_every_call_shape_the_split_writes`.
func TestJoinedReadsBackEveryCallShapeTheSplitWrites(t *testing.T) {
	trimmed := func(args []jsonv.Value) string {
		for len(args) > 0 && isUndefined(args[len(args)-1]) {
			args = args[:len(args)-1]
		}
		return jsonv.ArrayValue(args...).String()
	}
	f := pformat()
	for _, text := range []string{
		`["x",2,` + undef + `,3,true]`, `["x",` + undef + `,` + undef + `,3,` + undef + `]`, `["x",2,80,` + undef + `,true]`,
		`["x",2,` + undef + `,` + undef + `,` + undef + `]`, `["x",2,80,3,` + undef + `]`,
	} {
		args := parsed(t, text).Items()
		in := SplitNamed(core.LangPython, f, args)
		back, ok := joined(core.LangPython, f.Params, in.Args, in.Kwargs)
		if !ok || trimmed(back) != trimmed(args) {
			t.Errorf("%s came back as %s", text, jsonv.ArrayValue(back...))
		}
	}
	kw := parsed(t, `{"nope":1}`)
	if _, ok := joined(core.LangPython, f.Params, parsed(t, `["x"]`).Items(), &kw); ok {
		t.Error("an argument no parameter has was joined")
	}
}
