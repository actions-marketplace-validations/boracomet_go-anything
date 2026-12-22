package fuzz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/recording"
)

// generatorLimit is how long a generator may run per round.
const generatorLimit = 2 * time.Minute

// SplitCommand splits a command line into words: spaces separate, single and double quotes group,
// a backslash escapes the next character outside single quotes. No shell runs it, so no pipes,
// globs or variables (the same as the reference's `--generator`).
func SplitCommand(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote rune
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case quote == '"':
			switch {
			case r == '"':
				quote = 0
			case r == '\\' && i+1 < len(rs) && (rs[i+1] == '"' || rs[i+1] == '\\'):
				i++
				cur.WriteRune(rs[i])
			default:
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == '\\' && i+1 < len(rs):
			i++
			cur.WriteRune(rs[i])
			inWord = true
		case r == ' ' || r == '\t' || r == '\n':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("the command has an unclosed %c", quote)
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, nil
}

// fromGenerator runs the `--generator` command for one round and reads what it prints as
// `record --inputs` reads a file. A non-zero exit, a line that is not a valid input, or no
// inputs at all fails the run and names the command and the seed (and the line).
func fromGenerator(ctx context.Context, m *core.Manifest, command string, seed uint64, cases int) ([]core.Case, error) {
	words, err := SplitCommand(command)
	if err != nil {
		return nil, fmt.Errorf("`--generator`: %w", err)
	}
	if len(words) == 0 {
		return nil, errors.New("`--generator` is empty: give the command that prints the inputs")
	}
	ctx, cancel := context.WithTimeout(ctx, generatorLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, words[0], words[1:]...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.Env = append(os.Environ(), core.EnvSeed+"="+strconv.FormatUint(seed, 10), core.EnvCases+"="+strconv.Itoa(cases))
	if err := cmd.Run(); err != nil {
		said := ""
		if text := strings.TrimSpace(stderr.String()); text != "" {
			said = ": " + text
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("the generator `%s` did not finish within %s (seed %d)%s", command, generatorLimit, seed, said)
		}
		return nil, fmt.Errorf("the generator `%s` failed (%v) with seed %d%s", command, err, seed, said)
	}
	inputs, err := recording.ParseInputs(m, stdout.Bytes(), func(n int) string {
		return fmt.Sprintf("line %d of the generator `%s` (seed %d)", n, command, seed)
	})
	if err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return nil, fmt.Errorf("the generator `%s` printed no inputs with seed %d", command, seed)
	}
	out := make([]core.Case, len(inputs))
	for i, in := range inputs {
		out[i] = core.Case{Fn: in.Fn, Args: in.Args, Kwargs: in.Kwargs, Class: in.Class, Ctor: in.Ctor, Calls: in.Calls}
	}
	return out, nil
}
