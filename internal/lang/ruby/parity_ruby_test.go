package ruby

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

// The `#[cfg(test)]` tests of rust-anything's src/lang/ruby.rs, one Go test each.

func gemsEqual(t *testing.T, gemfile string, wantDeps, wantDev []string) {
	t.Helper()
	deps, dev := gemNames(gemfile)
	if !reflect.DeepEqual(deps, wantDeps) || !reflect.DeepEqual(dev, wantDev) {
		t.Fatalf("deps %q, dev %q\nwant deps %q, dev %q\n%s", deps, dev, wantDeps, wantDev, gemfile)
	}
}

func TestParityGroupedGemsInParenthesizedGroupGoToDevDeps(t *testing.T) {
	gemsEqual(t, `source "https://rubygems.org"
gem "rake"
group(:test) do
  gem "rspec"
end
group(:development, :test) do
  gem "factory_bot"
end
group :test do
  gem "minitest"
end
gem "rack"
`, []string{"rake", "rack"}, []string{"rspec", "factory_bot", "minitest"})
}

func TestParityInlineGroupOptionsGoToDevDeps(t *testing.T) {
	gemsEqual(t, `source "https://rubygems.org"
gem "rack"
gem "rspec", group: :test
gem "debug", "~> 1.9", groups: [:development, :test]
gem "rubocop", :group => :development
gem "minitest", :groups => [:test]
gem("pry", :group=>:development)
gem "my_group"
gem "sinatra", require: "group: :test"
gem "puma" # group: :test
gem "faraday", my_group: :test
`, []string{"rack", "my_group", "sinatra", "puma", "faraday"}, []string{"rspec", "debug", "rubocop", "minitest", "pry"})
}

func TestParityGroupedGemsInBraceGroupGoToDevDeps(t *testing.T) {
	gemsEqual(t, `source "https://rubygems.org"
group :test {
  gem "rspec"
}
gem "rake"
group(:test) {
  gem "minitest" # }
  gem "strung", path: "vendor/{strung}"
}
group(:test) { gem "inline" }
group(:test) { puts "gem \"decoy\""; gem "real" }
group(:test) { gem "noted" } # gem "fake"
group :test, { require: false } do
  gem "hashdo"
end
group(:test) do # test tools
  gem "commented"
end
group :test {
  group(:development) {
    gem "nested"
  }
  gem "outer"
}
gem "rack"
`, []string{"rake", "rack"}, []string{"rspec", "minitest", "strung", "inline", "real", "noted", "hashdo", "commented", "nested", "outer"})
}

func TestParityInlineGroupBodyStopsAtItsBraceAndLaterStatementsAreRuntime(t *testing.T) {
	gemsEqual(t, `source "https://rubygems.org"
group(:test) { gem "inline" } gem "rack"
group(:a) { gem "a" } group(:b) { gem "b" } gem "rack2"
group :test {
  gem "first"
} group :dev { gem "second" } gem "rack3"
`, []string{"rack", "rack2", "rack3"}, []string{"inline", "a", "b", "first", "second"})
}

// The Gemfile's groups reach the workspace: discovery puts a grouped gem in DevDeps.
func TestParityDiscoverSortsTheGemfilesGroupsIntoDevDeps(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "Gemfile", "source \"https://rubygems.org\"\ngem \"rack\"\ngroup :test do\n  gem \"rspec\"\nend\n")
	writeFile(t, root, "lib/a.rb", "module A\nend\n")
	ws, err := Plugin{}.Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if p := ws.Packages[0]; !reflect.DeepEqual(p.Deps, []string{"rack"}) || !reflect.DeepEqual(p.DevDeps, []string{"rspec"}) {
		t.Fatalf("%+v", p)
	}
}

func TestParityYardTakesTheNameAndTheTypeInEitherOrder(t *testing.T) {
	src := "module Pad\n  # @param text [String] the text\n  # @param width [Integer] the width\n  # @return [String]\n  def self.left(text, width) = text.rjust(width)\n\n  # @param [String] text the text\n  # @param [Integer] width the width\n  # @return [String]\n  def self.right(text, width) = text.ljust(width)\nend\n"
	fns := FileExports("pad.rb", []byte(src))
	if len(fns) != 2 {
		t.Fatalf("%+v", fns)
	}
	for _, f := range fns {
		if got := paramTypes(f); !reflect.DeepEqual(got, []string{"string", "int"}) || f.Returns != "string" {
			t.Errorf("%s: %v -> %s", f.Name, got, f.Returns)
		}
	}
}

func TestParityMapsYardTypes(t *testing.T) {
	for in, want := range map[string]string{
		"String, nil":             "string | undefined",
		"Array<Integer>":          "int[]",
		"Hash{String => Integer}": "Record<string, int>",
	} {
		if got := yardToTS(in); got != want {
			t.Errorf("yardToTS(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParityFindsModuleFunctions(t *testing.T) {
	src := "module Textkit\n  # Slug.\n  # @param text [String]\n  # @return [String]\n  " +
		"def self.slugify(text, sep = \"-\", max: nil)\n    text\n  end\n\n  " +
		"def self.each_word(text)\n    yield text\n  end\n\n  " +
		"module Nums\n    module_function\n\n    def clamp(v, lo = 0, hi = 10) = v\n\n    private\n\n    def helper = 1\n  end\n\n  " +
		"class Stack\n    def push(x) = x\n  end\nend\n"
	fns := FileExports("lib/textkit.rb", []byte(src))
	if got := receivers("lib/textkit.rb", src, fns); !reflect.DeepEqual(got, []string{"Textkit.slugify", "Textkit.each_word", "Textkit::Nums.clamp"}) {
		t.Fatalf("%v", got)
	}
	slug := fns[0]
	if slug.Params[0].TSType != "string" || slug.Params[1].TSType != "string" || !slug.Params[2].KeywordOnly ||
		slug.Params[2].TSType != "unknown | undefined" || slug.Returns != "string" {
		t.Errorf("slugify: %+v", slug)
	}
	if got := signature(slug); got != `text, sep = "-", max: nil` {
		t.Errorf("signature %q", got)
	}
	if fns[1].Blocker == "" {
		t.Error("each_word yields and crossed")
	}
	if fns[2].Params[1].TSType != "int" {
		t.Errorf("clamp: %+v", fns[2].Params)
	}
}

func TestParityModuleFunctionWithNamesAndInferredNumbers(t *testing.T) {
	src := "module Shellwords\n  def shellsplit(line)\n    line\n  end\n  module_function :shellsplit\n\n  " +
		"def helper(x) = x\n\n  def scale(x, factor)\n    x * factor\n  end\n  module_function :scale\nend\n"
	fns := FileExports("lib/shellwords.rb", []byte(src))
	if got := names(fns); !reflect.DeepEqual(got, []string{"shellsplit", "scale"}) {
		t.Fatalf("%v", got)
	}
	if fns[0].Params[0].TSType != "unknown" || fns[1].Params[0].TSType != "number" {
		t.Errorf("%+v / %+v", fns[0].Params, fns[1].Params)
	}
}

func TestParityExtendSelfExportsThePublicMethods(t *testing.T) {
	src := "module Slug\n  def size(text) = text.length\n\n  extend self\n\n  " +
		"# @param text [String]\n  # @return [String]\n  " +
		"def make(text) = text.downcase.gsub(/\\s+/, \"-\")\n\n  " +
		"def tidy(text) = text\n  private_class_method :tidy\n\n  " +
		"private\n\n  def helper(text) = text\nend\n"
	fns := FileExports("lib/slug.rb", []byte(src))
	if got := receivers("lib/slug.rb", src, fns); !reflect.DeepEqual(got, []string{"Slug.size", "Slug.make"}) {
		t.Fatalf("%v", got)
	}
	if fns[1].Params[0].TSType != "string" || fns[1].Returns != "string" {
		t.Errorf("%+v", fns[1])
	}
}

func TestParityExtendOfAnotherModuleExportsNothing(t *testing.T) {
	src := "module Slug\n  extend Helpers\n\n  def make(text) = text\nend\n\nclass Box\n  extend self\n\n  def make(text) = text\nend\n"
	if fns := FileExports("lib/slug.rb", []byte(src)); len(fns) != 0 {
		t.Fatalf("%+v", fns)
	}
}

func TestParityADefaultInParenthesesKeepsItsParentheses(t *testing.T) {
	src := "module Pad\n  def self.left(text, width = (4 * 2))\n    text.rjust(width)\n  end\n  " +
		"def self.right text, width = (4 * 2)\n    text.ljust(width)\n  end\nend\n"
	fns := FileExports("lib/pad.rb", []byte(src))
	if len(fns) != 2 {
		t.Fatalf("%+v", fns)
	}
	for _, f := range fns {
		if got := signature(f); got != "text, width = (4 * 2)" {
			t.Errorf("%s: %q", f.Name, got)
		}
	}
}

func TestParityGemfileBlocksThatOpenAndCloseOnOneLineOrWithBeginKeepTheGroup(t *testing.T) {
	gemsEqual(t, "source \"https://rubygems.org\"\ngroup :test do\n  if ENV[\"CI\"] then gem \"ci_reporter\" end\n  gem \"rspec\"\nend\ngem \"rack\"\n",
		[]string{"rack"}, []string{"ci_reporter", "rspec"})
	gemsEqual(t, "source \"https://rubygems.org\"\ngroup :development do\n  begin\n    gem \"pry\"\n  rescue LoadError\n  end\n  gem \"rubocop\"\nend\ngem \"rack\"\n",
		[]string{"rack"}, []string{"pry", "rubocop"})
	gemsEqual(t, "group :test do\n  if true then if false then gem \"optional\" end\n  end\n  gem \"rspec\"\nend\ngem \"rack\"\n",
		[]string{"rack"}, []string{"optional", "rspec"})
	gemsEqual(t, "group :test do\n  begin gem \"pry\"; end\nend\ngem \"rack\"\n",
		[]string{"rack"}, []string{"pry"})
}

func TestParityPrivateWithANameHidesItAndPublicEndsAPrivateSection(t *testing.T) {
	src := "module Slug\n  extend self\n\n  def make(text) = text\n\n  def helper(text) = text\n  private :helper\n\n  " +
		"private\n\n  def hidden(text) = text\n\n  public\n\n  def shown(text) = text\nend\n"
	if got := names(FileExports("lib/slug.rb", []byte(src))); !reflect.DeepEqual(got, []string{"make", "shown"}) {
		t.Errorf("%v", got)
	}
	src = "module Slug\n  extend self\n\n  def helper(text) = text\n  private :helper\n  public :helper\nend\n"
	if got := FileExports("lib/slug.rb", []byte(src)); len(got) != 1 {
		t.Errorf("public :helper makes it public again: %v", names(got))
	}
	src = "module Slug\n  module_function\n  private\n  public\n\n  def make(text) = text\nend\n"
	if got := FileExports("lib/slug.rb", []byte(src)); len(got) != 0 {
		t.Errorf("an instance method after `public` is no module function: %v", names(got))
	}
}

func TestParityAFormatStringIsNotTypedAsANumber(t *testing.T) {
	src := "module Fmt\n  def self.show(fmt)\n    fmt % 3\n  end\n\n  def self.half(n)\n    10 % n\n  end\nend\n"
	fns := FileExports("lib/fmt.rb", []byte(src))
	if fns[0].Params[0].TSType != "unknown" || fns[1].Params[0].TSType != "number" {
		t.Errorf("%+v / %+v", fns[0].Params, fns[1].Params)
	}
}

func TestParityScansDivisionAndIntegerOperatorAssignments(t *testing.T) {
	facts := scanFile("x = a / b\nx /= 2\nx %= 3\ny = a ** b\ny **= 2\ny <<= 1\n")
	if got := facts.Risks[risks.DivisionSemantics]; !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Errorf("division %v", got)
	}
	if got := facts.Risks[risks.IntegerSemantics]; !reflect.DeepEqual(got, []int{4, 5, 6}) {
		t.Errorf("integer %v", got)
	}
}

// helpers

func names(fns []lang.Fn) []string {
	out := []string{}
	for _, f := range fns {
		out = append(out, f.Name)
	}
	return out
}

func paramTypes(f lang.Fn) []string {
	var out []string
	for _, p := range f.Params {
		out = append(out, p.TSType)
	}
	return out
}

// receivers are `Module.name` for each function, the reference's `receiver` pairs.
func receivers(path, src string, fns []lang.Fn) []string {
	recv := Receivers(path, []byte(src))
	out := []string{}
	for _, f := range fns {
		out = append(out, recv[f.Name]+"."+f.Name)
	}
	return out
}

// signature is the parameter list as the wrapper writes it again from each parameter's name,
// default and keyword mark (the reference's `signature`; codegen's rubySignature, tested on the
// wrapper in internal/codegen/parity_ruby_test.go).
func signature(f lang.Fn) string {
	var sig []string
	for _, p := range f.Params {
		switch {
		case p.KeywordOnly && p.Default != "":
			sig = append(sig, p.Name+": "+p.Default)
		case p.KeywordOnly:
			sig = append(sig, p.Name+":")
		case p.Default != "":
			sig = append(sig, p.Name+" = "+p.Default)
		default:
			sig = append(sig, p.Name)
		}
	}
	return strings.Join(sig, ", ")
}

func writeFile(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
