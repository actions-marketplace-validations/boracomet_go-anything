# Runs cli.rb, unchanged, with the Go port on: the port's wrapper is loaded after the original
# and rebinds Shellwords' module functions to the Go library.
require_relative "shellwords"
require_relative "go/shellwords-go/ruby/shellwords_go"
load File.join(__dir__, "cli.rb")
