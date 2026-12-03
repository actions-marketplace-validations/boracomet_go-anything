package selftest

import "github.com/boracomet/go-anything/internal/core"

func init() {
	registerOriginal(spec{
		lang: core.LangRuby, dir: "ruby", unit: "selftest_unit.rb", source: rbOriginal,
		scoreGo: "int64", scoreTS: "int", errPrefix: "ArgumentError: ", wrongPrefix: "KeyError: ", wholeFloats: true,
		project: "Gemfile", projectText: "source \"https://rubygems.org\"\n",
		runtime: "ruby", classInErrorType: true,
		toolchainMissing: func() string {
			if !onPath("ruby") {
				return "ruby missing (Ruby)"
			}
			return ""
		},
	})
}

// rbOriginal is the built-in original in Ruby: module functions with YARD types. `half` divides
// by 2.0, so its result is a Float as Python's `x / 2` is.
const rbOriginal = `module SelftestUnit
  module_function

  # @param text [String]
  # @return [String]
  def shout(text)
    raise ArgumentError, "text must not be empty" if text.empty?

    text + "!"
  end

  # @param score [Integer]
  # @return [String]
  def grade(score)
    raise ArgumentError, "score must not be negative" if score.negative?
    return "excellent result" if score >= 90
    return "passing result" if score >= 60

    "failing result"
  end

  # @param x [Float]
  # @return [Float]
  def half(x)
    x / 2.0
  end
end
`
