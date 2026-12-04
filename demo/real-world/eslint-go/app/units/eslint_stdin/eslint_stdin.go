// Package eslint_stdin is the glue from the front door to the Go port: `eslint
// --no-config-lookup ... --stdin` runs whose every flag, rule, option and construct the port
// takes are linted by linter-go (through eslint_stdin_go's dependency); every other run goes to
// ESLint with the stdin bytes already read.
package eslint_stdin

import (
	"io"
	"os"
	"unicode/utf8"

	"eslint/cli"
	"eslint/original"
	eslintcli "eslintgo/cli"
)

// Run answers command.
func Run(command string, matches *cli.Matches) int {
	args := os.Args[1:]
	input, err := io.ReadAll(os.Stdin)
	if err != nil || !utf8.Valid(input) {
		return original.RunWithStdin(args, input)
	}
	// ESLint colors its output by the terminal and by FORCE_COLOR / NO_COLOR when neither
	// --color nor --no-color is given, and reads ESLINT_FLAGS and TIMING; the port reads none of
	// them, so those runs are ESLint's.
	if !colorGiven(args) {
		for _, v := range []string{"FORCE_COLOR", "NO_COLOR", "ESLINT_FLAGS", "TIMING"} {
			if _, set := os.LookupEnv(v); set {
				return original.RunWithStdin(args, input)
			}
		}
		if st, err := os.Stdout.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			return original.RunWithStdin(args, input)
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		return original.RunWithStdin(args, input)
	}
	res, err := eslintcli.Run(args, string(input), cwd)
	if err != nil {
		return original.RunWithStdin(args, input)
	}
	os.Stdout.WriteString(res.Stdout)
	os.Stderr.WriteString(res.Stderr)
	return res.Code
}

func colorGiven(args []string) bool {
	for _, a := range args {
		if a == "--color" || a == "--no-color" || len(a) > 8 && a[:8] == "--color=" {
			return true
		}
	}
	return false
}
