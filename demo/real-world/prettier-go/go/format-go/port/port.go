// Package port is the Go port of `src/go/format.ts` (TypeScript/JavaScript): Prettier
// 3.10.1's `format(text, options)` (src/index.js, src/main/core.js) over the language ports in
// the packages below this one: doc (the document printer), js (JavaScript and TypeScript),
// json, css (CSS, SCSS, Less), markdown, yaml and graphql.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
//
// Input a language port does not cover gives an error wrapping options.ErrUnsupported; the
// front door then hands the file to Prettier.
package port

import (
	"format_go/goany"
	"format_go/port/options"
)

// Format is the port of `format` (src/go/format.ts:7).
func Format(text goany.Value, opts goany.Value) (goany.Value, error) {
	s, ok := text.AsString()
	if !ok {
		return goany.Value{}, options.Unsupported("text is not a string")
	}
	o, err := DecodeOptions(opts)
	if err != nil {
		return goany.Value{}, err
	}
	out, err := FormatText(s, o)
	if err != nil {
		return goany.Value{}, err
	}
	return goany.Str(out), nil
}

// DecodeOptions reads format()'s options object: the options the ports know, with Prettier's
// defaults for the rest, and the parser inferred from filepath when none is given. Any other
// key, or a value Prettier would refuse, is unsupported.
func DecodeOptions(v goany.Value) (*options.Options, error) {
	o := options.Defaults()
	if v.IsUndefined() || v.IsNull() {
		return nil, options.Unsupported("no options")
	}
	for _, m := range v.Members() {
		var err error
		switch m.Key {
		case "filepath":
			o.Filepath, err = str(m.Value)
		case "parser":
			o.Parser, err = str(m.Value)
		case "printWidth":
			o.PrintWidth, err = integer(m.Value)
		case "tabWidth":
			o.TabWidth, err = integer(m.Value)
		case "useTabs":
			o.UseTabs, err = boolean(m.Value)
		case "endOfLine":
			o.EndOfLine, err = choice(m.Value, "lf", "crlf", "cr", "auto")
		case "semi":
			o.Semi, err = boolean(m.Value)
		case "singleQuote":
			o.SingleQuote, err = boolean(m.Value)
		case "jsxSingleQuote":
			o.JSXSingleQuote, err = boolean(m.Value)
		case "quoteProps":
			o.QuoteProps, err = choice(m.Value, "as-needed", "consistent", "preserve")
		case "trailingComma":
			o.TrailingComma, err = choice(m.Value, "all", "es5", "none")
		case "bracketSpacing":
			o.BracketSpacing, err = boolean(m.Value)
		case "bracketSameLine":
			o.BracketSameLine, err = boolean(m.Value)
		case "objectWrap":
			o.ObjectWrap, err = choice(m.Value, "preserve", "collapse")
		case "arrowParens":
			o.ArrowParens, err = choice(m.Value, "always", "avoid")
		case "experimentalTernaries":
			o.ExperimentalTernaries, err = boolean(m.Value)
		case "experimentalOperatorPosition":
			o.ExperimentalOperatorPosition, err = choice(m.Value, "start", "end")
		case "proseWrap":
			o.ProseWrap, err = choice(m.Value, "always", "never", "preserve")
		default:
			err = options.Unsupported("option %q", m.Key)
		}
		if err != nil {
			return nil, err
		}
	}
	if o.Parser == "" {
		o.Parser = InferParser(o.Filepath)
		if o.Parser == "" {
			return nil, options.Unsupported("no parser inferred for %q", o.Filepath)
		}
	}
	return &o, nil
}

func str(v goany.Value) (string, error) {
	s, ok := v.AsString()
	if !ok {
		return "", options.Unsupported("not a string: %s", v)
	}
	return s, nil
}

func boolean(v goany.Value) (bool, error) {
	b, ok := v.AsBool()
	if !ok {
		return false, options.Unsupported("not a boolean: %s", v)
	}
	return b, nil
}

func integer(v goany.Value) (int, error) {
	n, ok := v.AsInt()
	if !ok || n < 0 || n > 1<<30 {
		return 0, options.Unsupported("not an integer Prettier takes: %s", v)
	}
	return int(n), nil
}

func choice(v goany.Value, allowed ...string) (string, error) {
	s, err := str(v)
	if err != nil {
		return "", err
	}
	for _, a := range allowed {
		if s == a {
			return s, nil
		}
	}
	return "", options.Unsupported("value %q", s)
}
