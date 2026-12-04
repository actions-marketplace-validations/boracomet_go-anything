// Package format is the glue from the front door to `format_go`: `prettier --stdin-filepath
// <file> [options]`, formatted by the Go port of Prettier 3.10.1's format() when the port
// covers the file; every other case goes to Prettier.
//
// It ports what Prettier's CLI does around format() for stdin (src/cli/format.js formatStdin,
// handleError for an unknown file type, src/cli/options for the flags below), and refuses,
// handing the case to Prettier, whatever it does not: any Prettier config, .editorconfig or
// ignore file that could apply, files under node_modules, other flags, input that is not UTF-8.
package format

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"format_go/port"
	"format_go/port/options"
	"prettier/cli"
	"prettier/original"
)

// Run answers `prettier ...`.
func Run(_ string, _ *cli.Matches) int {
	args := os.Args[1:]
	o, filepathArg, ok := parseArgs(args)
	if !ok {
		return original.Run(args)
	}
	abs, err := filepath.Abs(filepathArg)
	if err != nil || mayHaveConfig(abs) || underNodeModules(abs) {
		return original.Run(args)
	}
	o.Filepath = abs
	if o.Parser == "" {
		o.Parser = port.InferParser(abs)
	}
	if o.Parser == "" {
		// A name without an extension may name a language by its shebang (Prettier reads the
		// file); only a file that is not there certainly has none.
		if strings.Contains(filepath.Base(abs), ".") || exists(abs) {
			return original.Run(args)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		fmt.Fprintf(os.Stderr, "[error] No parser could be inferred for file \"%s\".\n", abs)
		return 2
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil || !utf8.Valid(input) {
		return original.RunWithStdin(args, input)
	}
	formatted, err := port.FormatText(string(input), o)
	var se *options.SyntaxError
	if errors.As(err, &se) && !colorsMayApply() {
		// handleError for a parse error (src/cli/format.js), with the code frame Prettier's
		// parse adds; exit code 2.
		_, _ = os.Stderr.WriteString(se.CLIMessage(filepathArg))
		return 2
	}
	if err != nil {
		if !errors.Is(err, options.ErrUnsupported) && se == nil {
			fmt.Fprintf(os.Stderr, "front door: %v\n", err)
		}
		return original.RunWithStdin(args, input)
	}
	if _, err := os.Stdout.WriteString(formatted); err != nil {
		return 2
	}
	return 0
}

// parseArgs reads `--stdin-filepath <file>` and the formatting flags the ports take. Any
// other argument (a file to format, --write, --check, a flag not listed) is not handled.
func parseArgs(args []string) (*options.Options, string, bool) {
	o := options.Defaults()
	file := ""
	value := func(i *int, a string) (string, bool) {
		if name, v, ok := strings.Cut(a, "="); ok && strings.HasPrefix(name, "--") {
			return v, true
		}
		if *i+1 >= len(args) {
			return "", false
		}
		*i++
		return args[*i], true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, _, _ := strings.Cut(a, "=")
		var v string
		var ok bool
		switch name {
		case "--use-tabs", "--no-semi", "--single-quote", "--jsx-single-quote", "--no-bracket-spacing", "--bracket-same-line", "--experimental-ternaries":
			if strings.Contains(a, "=") {
				return nil, "", false
			}
			switch name {
			case "--use-tabs":
				o.UseTabs = true
			case "--no-semi":
				o.Semi = false
			case "--single-quote":
				o.SingleQuote = true
			case "--jsx-single-quote":
				o.JSXSingleQuote = true
			case "--no-bracket-spacing":
				o.BracketSpacing = false
			case "--bracket-same-line":
				o.BracketSameLine = true
			case "--experimental-ternaries":
				o.ExperimentalTernaries = true
			}
			continue
		}
		if v, ok = value(&i, a); !ok {
			return nil, "", false
		}
		switch name {
		case "--stdin-filepath":
			if file != "" || v == "" {
				return nil, "", false
			}
			file = v
		case "--print-width", "--tab-width":
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || strconv.Itoa(n) != v {
				return nil, "", false
			}
			if name == "--print-width" {
				o.PrintWidth = n
			} else {
				o.TabWidth = n
			}
		case "--trailing-comma":
			if !oneOf(v, "all", "es5", "none") {
				return nil, "", false
			}
			o.TrailingComma = v
		case "--arrow-parens":
			if !oneOf(v, "always", "avoid") {
				return nil, "", false
			}
			o.ArrowParens = v
		case "--quote-props":
			if !oneOf(v, "as-needed", "consistent", "preserve") {
				return nil, "", false
			}
			o.QuoteProps = v
		case "--prose-wrap":
			if !oneOf(v, "always", "never", "preserve") {
				return nil, "", false
			}
			o.ProseWrap = v
		case "--end-of-line":
			if !oneOf(v, "lf", "crlf", "cr", "auto") {
				return nil, "", false
			}
			o.EndOfLine = v
		case "--object-wrap":
			if !oneOf(v, "preserve", "collapse") {
				return nil, "", false
			}
			o.ObjectWrap = v
		case "--experimental-operator-position":
			if !oneOf(v, "start", "end") {
				return nil, "", false
			}
			o.ExperimentalOperatorPosition = v
		default:
			return nil, "", false
		}
	}
	if file == "" {
		return nil, "", false
	}
	return &o, file, true
}

// colorsMayApply reports whether Prettier could color what it writes for an error: the
// logger's isStderrColorSupported (src/cli/logger.js, picocolors' test on stderr) and
// @babel/code-frame's isColorSupported (Node's util.styleText on stdout). Either is off when
// no terminal is involved and FORCE_COLOR and CI are unset; anything else goes to Prettier.
func colorsMayApply() bool {
	for _, name := range []string{"FORCE_COLOR", "CI"} {
		if _, ok := os.LookupEnv(name); ok {
			return true
		}
	}
	for _, f := range []*os.File{os.Stdout, os.Stderr} {
		if fi, err := f.Stat(); err != nil || fi.Mode()&os.ModeCharDevice != 0 {
			return true
		}
	}
	return false
}

func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// configNames are the files Prettier's config search looks for in every folder from the file's
// up to the root (src/config/prettier-config/config-searcher.js), with .editorconfig (the CLI
// reads it by default). package.json and package.yaml count when they mention prettier.
var configNames = []string{
	".prettierrc", ".prettierrc.json", ".prettierrc.yml", ".prettierrc.yaml", ".prettierrc.json5",
	".prettierrc.js", "prettier.config.js", ".prettierrc.ts", "prettier.config.ts",
	".prettierrc.mjs", "prettier.config.mjs", ".prettierrc.mts", "prettier.config.mts",
	".prettierrc.cjs", "prettier.config.cjs", ".prettierrc.cts", "prettier.config.cts",
	".prettierrc.toml", ".editorconfig",
}

// mayHaveConfig reports whether a config could apply to file, or an ignore file in the working
// folder could ignore it (--ignore-path defaults to .gitignore and .prettierignore).
func mayHaveConfig(file string) bool {
	for _, name := range []string{".gitignore", ".prettierignore"} {
		if exists(name) {
			return true
		}
	}
	dir := filepath.Dir(file)
	for {
		for _, name := range configNames {
			if exists(filepath.Join(dir, name)) {
				return true
			}
		}
		for _, name := range []string{"package.json", "package.yaml"} {
			if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil && bytes.Contains(b, []byte("prettier")) {
				return true
			} else if err != nil && !errors.Is(err, os.ErrNotExist) {
				return true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

func underNodeModules(file string) bool {
	for _, part := range strings.Split(filepath.ToSlash(file), "/") {
		if part == "node_modules" {
			return true
		}
	}
	return false
}
