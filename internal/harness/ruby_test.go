package harness_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/ruby"
)

// The Ruby fixture (testdata/fixtures/ruby: rust-anything's tests/fixtures/ruby plus effects.rb)
// through the whole loop with the real ruby: the plugin reads its module functions, record runs
// them, a correct Go port matches every case, and planted wrong ports are refused where they go
// wrong.

func rubyFixture(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "fixtures", "ruby")
	dst := filepath.Join(t.TempDir(), "repo")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// Ruby's integers do not overflow: a sum past int64 is an accepted difference.
const rubyKnownDiffs = `{"fn": "sort_and_sum", "when": "int-beyond-i64", "reason": "Ruby integers are unbounded; the Go port's int64 wraps"}
`

func TestRubyEndToEnd(t *testing.T) {
	need(t, "ruby", "go")
	repo := rubyFixture(t)
	p, err := core.PluginFor(core.LangRuby)
	if err != nil {
		t.Fatal(err)
	}
	ux, err := p.Exports(repo, "lib/textkit/")
	if err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, k := range ux.Kept {
		kept = kept || (k.Name == "each_word" && k.Reason == "yields to a block")
	}
	if len(ux.Exports) != 10 || !kept {
		t.Fatalf("exports %d, kept %+v", len(ux.Exports), ux.Kept)
	}
	// `mean` returns an Integer for Integers (`[1, 2].sum / 2` is 1) and a Float for Floats: its
	// port takes and returns JSON values, as a person would say in `bridge --exports`.
	for i := range ux.Exports {
		if ux.Exports[i].Name == "mean" {
			ux.Exports[i].Params[0].TSType, ux.Exports[i].Returns = "unknown", "unknown"
		}
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "lib/textkit/", Lang: core.LangRuby}, ux)
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	wrapper, err := os.ReadFile(filepath.Join(dir, "ruby", "textkit_go.rb"))
	if err != nil || !strings.Contains(string(wrapper), "class << Textkit::Words") || !strings.Contains(string(wrapper), `def slugify(text, sep = "-", max: nil)`) {
		t.Fatalf("%v\n%s", err, wrapper)
	}
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 40})
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := core.ReadCases(dir)
	var sawAfter, sawStdout, sawClass, sawKwargs bool
	for _, c := range cases {
		sawAfter = sawAfter || (c.Fn == "exclaim" && c.ArgsAfter != nil)
		sawStdout = sawStdout || (c.Fn == "shout" && c.Stdout != nil)
		sawClass = sawClass || (c.Fn == "digit" && c.ErrorType != nil && *c.ErrorType == "Textkit::ParseError")
		sawKwargs = sawKwargs || (c.Fn == "slugify" && c.Kwargs != nil)
	}
	if rec.Cases < 300 || !sawAfter || !sawStdout || !sawClass || !sawKwargs {
		t.Fatalf("recorded %d: args_after %v, stdout %v, error class %v, kwargs %v", rec.Cases, sawAfter, sawStdout, sawClass, sawKwargs)
	}
	if err := os.WriteFile(filepath.Join(dir, core.KnownDiffsFile), []byte(rubyKnownDiffs), 0o644); err != nil {
		t.Fatal(err)
	}

	mustBuild(t, dir)
	if d := diff(t, dir); d.Passed != d.Accepted {
		t.Fatalf("unported stubs matched %d cases", d.Passed-d.Accepted)
	}

	correct := strings.ReplaceAll(readRubyPort(t), "{{lib}}", "textkit_go")
	writePort(t, dir, correct)
	mustBuild(t, dir)
	expectAllMatch(t, diff(t, dir))

	for _, c := range []struct{ name, from, to, fn, channel, kind string }{
		{"a mutator that does not change its argument", "\t*s += \"!\"\n\treturn int64(utf8.RuneCountInString(*s)), nil",
			"\treturn int64(utf8.RuneCountInString(*s + \"!\")), nil", "exclaim", "arguments after the call", "value"},
		{"a printer that does not print", "\tstdout.WriteString(up + \"\\n\")\n", "", "shout", "stdout", "value|length"},
		{"the wrong error class", `errors.New("Textkit::ParseError: not a digit")`, `errors.New("ArgumentError: not a digit")`, "digit", "throw", "error class"},
		{"Go's truncating division", "new(big.Int).Div(n, big.NewInt(perPage))", "new(big.Int).Quo(n, big.NewInt(perPage))", "page_count", "return", "value"},
		{"Go's lower-casing of İ", "\t\tif r == 'İ' {\n\t\t\tb.WriteString(\"i\u0307\")\n\t\t\tcontinue\n\t\t}\n", "", "slugify|word_count|titleize", "return", "value|length|missing key"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(correct, c.from) {
				t.Fatalf("the correct port has no %q", c.from)
			}
			writePort(t, dir, strings.Replace(correct, c.from, c.to, 1))
			mustBuild(t, dir)
			d := diff(t, dir)
			if d.Failed == 0 {
				t.Fatal("diff passed a wrong port")
			}
			for _, m := range d.Mismatches {
				if !strings.Contains("|"+c.fn+"|", "|"+m.Fn+"|") || m.At.Channel != c.channel || !strings.Contains("|"+c.kind+"|", "|"+m.At.Kind+"|") {
					t.Fatalf("refused %s at %s (%s), want %s at %s (%s):%s", m.Fn, m.At.Channel, m.At.Kind, c.fn, c.channel, c.kind, describe(d))
				}
			}
		})
	}

	// A caller of the original, unchanged, gets the port's answers and its errors once the wrapper
	// is loaded after the original.
	writePort(t, dir, correct)
	mustBuild(t, dir)
	script := `
require "textkit"
require ARGV[0]
puts Textkit::Words.slugify("Héllo Wörld", max: 8)
s = +"hi"
puts Textkit::Effects.exclaim(s), s
puts Textkit::Words.method(:slugify).source_location[0].end_with?("textkit_go.rb")
begin
  Textkit::Nums.digit("x")
rescue Textkit::ParseError => e
  puts "#{e.class}: #{e.message}"
end
`
	caller := filepath.Join(t.TempDir(), "caller.rb")
	if err := os.WriteFile(caller, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("ruby", "-I", filepath.Join(repo, "lib"), caller, filepath.Join(dir, "ruby", "textkit_go.rb"))
	got, err := cmd.CombinedOutput()
	if err != nil || string(got) != "héllo-wö\n3\nhi!\ntrue\nTextkit::ParseError: not a digit\n" {
		t.Fatalf("%v\n%s", err, got)
	}
}

func readRubyPort(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "ruby", "go-port", "port.go.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
