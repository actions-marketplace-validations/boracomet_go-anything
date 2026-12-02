package app

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Case is one run of the app: its arguments, standard input, environment, the files it starts
// with and the files removed from the `--fresh` copy before it runs.
type Case struct {
	Args       []string
	Stdin      []byte // nil: no stdin file
	Env        map[string]string
	EnvRemove  []string
	InheritEnv bool
	Files      map[string][]byte // slash-separated relative path -> bytes
	Remove     []string
}

func newCase(args []string) *Case {
	return &Case{Args: args, Env: map[string]string{}, InheritEnv: true, Files: map[string][]byte{}}
}

func (c *Case) clone() *Case {
	d := *c
	d.Args = append([]string{}, c.Args...)
	if c.Stdin != nil {
		d.Stdin = append([]byte{}, c.Stdin...)
	}
	d.Env = map[string]string{}
	for k, v := range c.Env {
		d.Env[k] = v
	}
	d.Files = map[string][]byte{}
	for k, v := range c.Files {
		d.Files[k] = v
	}
	d.Remove = append([]string(nil), c.Remove...)
	return &d
}

// key identifies a case by what it runs: two cases with one key are the same run.
func (c *Case) key() string {
	var stdin any
	if c.Stdin != nil {
		stdin = string(c.Stdin)
	}
	files := map[string]string{}
	for k, v := range c.Files {
		files[k] = string(v)
	}
	data, _ := json.Marshal([]any{c.Args, stdin, c.Env, files, c.Remove})
	return string(data)
}

// The semantic traps: values that most often behave differently once ported.
var (
	IntTraps = []string{"-7", "0", "-1", "2147483648", "9007199254740993", "9223372036854775807",
		"-9223372036854775808", "18446744073709551616"}
	FloatTraps = []string{"-0.0", "0.1", "0.30000000000000004", "1e21", "1e-7", "5e-324",
		"1.7976931348623157e308"}
	StringTraps = []string{"héllo wörld", "👍🏽 thumbs", "日本語", "", "é", "İstanbul", "straße",
		"ılık ırmak", "👨‍👩‍👧 family", "a b"}
	StdinTraps = []string{"naïve café 👍🏽\nsecond line\n", "", "日本語 テキスト\r\nline two\r\n",
		"  spaced   out  \n\n"}
	JSONTraps = []string{`{"zebra":1,"apple":2,"10":3,"2":4,"é":5,"Apple":6}`,
		`{"n":9007199254740993,"f":1e21,"t":0.1,"neg":-7}`}
)

// isWord is a subcommand-like argument: a letter, then letters, digits, `-` and `_`.
func isWord(arg string) bool {
	if arg == "" || !(arg[0] >= 'a' && arg[0] <= 'z' || arg[0] >= 'A' && arg[0] <= 'Z') {
		return false
	}
	for _, r := range arg {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// isInteger is an argument Rust's i128 parser reads: an optional sign and digits.
func isInteger(arg string) bool {
	s := strings.TrimPrefix(strings.TrimPrefix(arg, "+"), "-")
	if s == "" || len(s) > 39 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return !strings.HasPrefix(arg, "+-") && !strings.HasPrefix(arg, "-+")
}

// isNumber is an argument Rust's f64 parser reads (inf and nan included).
func isNumber(arg string) bool {
	if _, err := strconv.ParseFloat(arg, 64); err == nil || strings.Contains(err.Error(), "range") {
		return !strings.ContainsAny(arg, "xX_pP") && !strings.HasPrefix(arg, "0x")
	}
	return false
}

// interleave takes one item from each group in turn.
func interleave[T any](groups [][]T) []T {
	var out []T
	for k := 0; ; k++ {
		progressed := false
		for _, g := range groups {
			if k < len(g) {
				out = append(out, g[k])
				progressed = true
			}
		}
		if !progressed {
			return out
		}
	}
}

// spreadTraps takes traps round-robin across bases, the reserved ones first, deduplicating
// against existing and earlier traps before capping at limit; dropped counts the unique traps
// left out by the cap.
func spreadTraps[T any](perBase [][]T, reserved []T, existing map[string]bool, key func(T) string, limit int) (kept []T, dropped int) {
	seen := map[string]bool{}
	for k := range existing {
		seen[k] = true
	}
	for _, item := range reserved {
		if seen[key(item)] {
			continue
		}
		seen[key(item)] = true
		if len(kept) < limit {
			kept = append(kept, item)
		} else {
			dropped++
		}
	}
	next := make([]int, len(perBase))
	for {
		any := false
		for b, q := range perBase {
			for next[b] < len(q) {
				item := q[next[b]]
				next[b]++
				if seen[key(item)] {
					continue
				}
				seen[key(item)] = true
				if len(kept) < limit {
					kept = append(kept, item)
				} else {
					dropped++
				}
				any = true
				break
			}
		}
		if !any {
			return kept, dropped
		}
	}
}

// trapCases puts every trap of its kind in every argument of every base case (integers,
// floats, strings, a missing input file), and the stdin traps in its standard input.
func trapCases(bases []*Case) ([]*Case, int) {
	var perBase [][]*Case
	for _, base := range bases {
		var slots [][]*Case
		for i, arg := range base.Args {
			if i == 0 && isWord(arg) {
				continue
			}
			number := isNumber(arg)
			if strings.HasPrefix(arg, "-") && !number {
				continue
			}
			var values []string
			_, isFile := base.Files[arg]
			switch {
			case isInteger(arg):
				values = IntTraps
			case number && strings.ContainsAny(arg, ".eE"):
				values = FloatTraps
			case isFile:
				values = []string{"missing-input.txt"}
			default:
				values = StringTraps
			}
			var slot []*Case
			for _, v := range values {
				if v == arg {
					continue
				}
				c := base.clone()
				c.Args[i] = v
				slot = append(slot, c)
			}
			if len(slot) > 0 {
				slots = append(slots, slot)
			}
		}
		if base.Stdin != nil {
			values := StdinTraps
			var v any
			if json.Unmarshal(base.Stdin, &v) == nil {
				switch v.(type) {
				case map[string]any, []any:
					values = JSONTraps
				}
			}
			var slot []*Case
			for _, text := range values {
				c := base.clone()
				c.Stdin = []byte(text)
				slot = append(slot, c)
			}
			slots = append(slots, slot)
		}
		perBase = append(perBase, interleave(slots))
	}
	existing := map[string]bool{}
	for _, b := range bases {
		existing[b.key()] = true
	}
	return spreadTraps(perBase, nil, existing, (*Case).key, MaxTraps)
}

// slug is a generated case name's part from text: 24 characters of ASCII letters and digits.
func slug(text string) string { return slugMax(text, 24) }

// givenSlug is a case name the user gave in `--inputs`: longer than a generated one.
func givenSlug(text string) string { return slugMax(text, 96) }

func slugMax(text string, n int) string {
	var b strings.Builder
	for _, r := range text {
		switch {
		case r < 128 && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9'):
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r - 'A' + 'a')
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	out := b.String()
	if len(out) > n {
		out = out[:n]
	}
	return strings.TrimRight(out, "-")
}

// reserveName takes base, or base-N for the first free N from suffix.
func reserveName(taken map[string]bool, base string, suffix int) string {
	name := base
	for taken[name] {
		name = fmt.Sprintf("%s-%d", base, suffix)
		suffix++
	}
	taken[name] = true
	return name
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
