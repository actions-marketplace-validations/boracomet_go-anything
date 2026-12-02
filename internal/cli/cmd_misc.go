package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
	"github.com/boracomet/go-anything/internal/rules"
)

// The small commands: rules and doctor. Each one's logic lives in its own package.
func init() {
	Register(func(root *cobra.Command) {
		root.AddCommand(newRulesCmd(), newDoctorCmd())
	})
}

// Replaced by tests: the checks `doctor` runs, and how a failed report ends the process.
var (
	miscDoctorHost = doctor.Host
	miscExit       = os.Exit
)

// miscPrintJSON writes v as indented JSON and a newline, with `<`, `>` and `&` as written (the
// reference's serde_json does not escape them, and a fix such as `brew install x && export ...`
// is read by people).
func miscPrintJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func newRulesCmd() *cobra.Command {
	var add []string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "rules [repo]",
		Short: "Show the port rules, or add one: behavior the port must keep exactly, learned from a correction",
		Long: `Show the port rules every agent prompt includes (go/RULES.md), or add one with --add.
A rule is one "- " bullet in the file; an exact duplicate is skipped.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := "."
			if len(args) == 1 {
				root = args[0]
			}
			outcome, err := rules.Add(root, add)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				return miscPrintJSON(out, outcome)
			}
			for _, rule := range outcome.Added {
				fmt.Fprintf(out, "Added: %s\n", rule)
			}
			for _, rule := range outcome.Skipped {
				fmt.Fprintf(out, "Already a rule: %s\n", rule)
			}
			switch {
			case len(add) > 0:
				fmt.Fprintf(out, "%s has %s.\n", outcome.File, miscCounted(len(outcome.Rules), "rule"))
			case len(outcome.Rules) == 0:
				fmt.Fprintln(out, miscRulesEmptyHint(root, outcome.File))
			default:
				fmt.Fprintf(out, "%s:\n", outcome.File)
				for _, rule := range outcome.Rules {
					fmt.Fprintf(out, "- %s\n", rule)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringArrayVar(&add, "add", nil, "append a rule (repeatable); an exact duplicate is skipped")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

func newDoctorCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check the Go toolchain, cgo, and the runtimes the original needs, with the fix for each problem",
		Long: `Check this machine for what go-anything needs: Go 1.25 or newer, gofmt, and a C compiler
that cgo can use (every port module is built with cgo). python3 and node are needed only for the
languages you port, and staticcheck and govulncheck are optional. Each problem comes with the
command that fixes it. Exits 1 when something required is missing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			report := miscDoctorHost()
			out := cmd.OutOrStdout()
			if asJSON {
				if err := miscPrintJSON(out, report); err != nil {
					return err
				}
			} else {
				fmt.Fprint(out, doctor.Text(report))
			}
			// The report already says what is missing and how to fix it: the exit status is the
			// rest of the answer, as with `gate`.
			if !report.OK() {
				miscExit(1)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the machine-readable report as JSON")
	return cmd
}

// miscCounted writes a count with its noun: "1 rule", "2 rules".
func miscCounted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// miscRulesEmptyHint says how to add the first rule, with the repository named as it was given.
func miscRulesEmptyHint(root, file string) string {
	return fmt.Sprintf("No port rules yet in %s. Add one with `%s rules%s --add \"...\"`.",
		file, core.Name, miscRootArg(root))
}

// miscRootArg is the repository argument as a person would type it after `rules`: nothing for
// the current folder, which is the default, else the path in the quoting of this shell.
func miscRootArg(root string) string {
	if root == "." {
		return ""
	}
	return " " + miscCLIWord(root, miscNativeWindows(), miscQuotedPath)
}

// miscNativeWindows is whether hints are written for PowerShell and cmd: Windows, but not Git
// Bash (MSYSTEM is set there), which takes the POSIX form.
func miscNativeWindows() bool {
	return runtime.GOOS == "windows" && os.Getenv("MSYSTEM") == ""
}

// What a word in a suggested command is, which decides how Windows quotes it.
type miscWordKind int

const (
	// miscBarePath is a path a hint used to print bare: it keeps a spelling cmd also reads where
	// it holds only a backtick or a typographic quote.
	miscBarePath miscWordKind = iota
	miscQuotedPath
	miscArgument
)

// miscAlphanumeric is Rust's `char::is_alphanumeric`: the Alphabetic and Numeric properties.
func miscAlphanumeric(c rune) bool {
	return unicode.IsLetter(c) || unicode.IsNumber(c) || unicode.Is(unicode.Other_Alphabetic, c)
}

// miscShellQuote leaves a plain word as it is and puts anything else in single quotes, ending the
// quote around a single quote inside it: the form POSIX shells read back as the same word.
func miscShellQuote(word string) string {
	plain := word != "" && !strings.ContainsFunc(word, func(c rune) bool {
		return !miscAlphanumeric(c) && !strings.ContainsRune("-_./=:,+@%", c)
	})
	if plain {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// miscCLIWord writes a word of a suggested command so that pasting it in the shell gives back the
// same word. POSIX shells take shell-quoting. Native Windows hints use PowerShell syntax, with
// double quotes for ordinary paths so the same hint also works in cmd; a PowerShell
// interpolation (`$name`) or a trailing backslash in a quoted path needs a literal string or its
// `$` left outside the quotes. This is rust-anything's `app::cli_word`.
func miscCLIWord(word string, nativeWindows bool, kind miscWordKind) string {
	if !nativeWindows {
		return miscShellQuote(word)
	}
	// A terminal separator describes a directory. The dot keeps the closing quote away from the
	// backslash in the native argument parser (notably in Windows PowerShell 5.1).
	if kind != miscArgument && strings.HasSuffix(word, `\`) && !strings.HasPrefix(word, `\\?\`) {
		return miscCLIWord(word+".", true, kind)
	}
	if word != "" && !strings.ContainsFunc(word, func(c rune) bool {
		return !miscAlphanumeric(c) && !strings.ContainsRune("/:.-_+=", c)
	}) {
		return word
	}
	switch {
	case strings.ContainsAny(word, "\"“”„`") || strings.HasSuffix(word, `\`):
		// cmd reads PowerShell's single quotes literally. Keep a previously bare argument only if
		// it holds no whitespace, interpolation or command operators.
		if kind == miscBarePath && !strings.HasSuffix(word, "`") &&
			!strings.ContainsFunc(word, func(c rune) bool {
				return !miscAlphanumeric(c) && !strings.ContainsRune(`\/:._-+=“”„`+"`", c)
			}) {
			return word
		}
		return miscPowerShellLiteral(word)
	case strings.Contains(word, "$"):
		// PowerShell expands $name inside double quotes. Leave each dollar just outside a quoted
		// segment, where it cannot start a variable; cmd joins the same segments. Start with an
		// unquoted prefix so PowerShell keeps all the pieces in one argument.
		plain := strings.IndexFunc(word, func(c rune) bool {
			return !miscAlphanumeric(c) && !strings.ContainsRune(`\/:._-`, c)
		})
		if plain < 0 {
			plain = len(word)
		}
		// A backslash immediately before an opening quote escapes that quote in native argv.
		first := plain
		if !strings.HasPrefix(word[plain:], "$") {
			first = len(strings.TrimRight(word[:plain], `\`))
		}
		var out strings.Builder
		if first == 0 && !strings.HasPrefix(word, "$") {
			if kind == miscArgument || plain > 1 {
				// A literal ID cannot gain a path prefix. Keep UNC and device prefixes intact.
				return miscPowerShellLiteral(word)
			}
			if plain == 1 {
				// The quoted segment starts with the single root separator. A rooted dot anchors
				// it without a backslash directly before the opening quote.
				out.WriteString(`\.`)
			} else {
				out.WriteString("./")
			}
		} else {
			out.WriteString(word[:first])
		}
		for i, part := range strings.Split(word[first:], "$") {
			if i != 0 {
				out.WriteByte('$')
			}
			if i == 0 && part == "" {
				continue
			}
			body := strings.TrimRight(part, `\`)
			out.WriteString(`"` + body + `"` + part[len(body):])
		}
		return out.String()
	default:
		return `"` + word + `"`
	}
}

// miscPowerShellLiteral is a single-quoted PowerShell string: a quote inside it is doubled, the
// typographic single quotes too, because PowerShell reads those as quotes.
func miscPowerShellLiteral(word string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, c := range word {
		if strings.ContainsRune("'‘’‚‛", c) {
			b.WriteByte('\'')
		}
		b.WriteRune(c)
	}
	b.WriteByte('\'')
	return b.String()
}
