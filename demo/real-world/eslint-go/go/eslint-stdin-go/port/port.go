// Package port is the Go port of `wrappers/eslint-stdin.js`: ESLint 10.15.0's CLI on text
// given as stdin, answered by linter-go (the whole linter, its 90 rules and the CLI's stdin
// path) instead of a Node process.
package port

import (
	"strconv"

	"eslintgo/cli"
	"eslintgo/jsval"
)

// LintStdin is the port of `lintStdin` (wrappers/eslint-stdin.js:22). The working directory
// is written as `[CWD]`, as the wrapper writes it. A run linter-go does not port is an error,
// so it is never answered with a guess.
func LintStdin(args []string, text string) (string, error) {
	res, err := cli.Run(args, text, "[CWD]")
	if err != nil {
		return "", err
	}
	return `{"stdout":` + jsval.QuoteJSON(res.Stdout) + `,"stderr":` + jsval.QuoteJSON(res.Stderr) +
		`,"code":` + strconv.Itoa(res.Code) + `}`, nil
}
