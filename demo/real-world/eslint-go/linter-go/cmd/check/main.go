// Command check runs recorded ESLint CLI cases (trycmd files as `go-anything app record`
// writes them: <case>.toml with args and status, <case>.stdin, .stdout, .stderr) through
// cli.Run in process and reports pass / fail / unsupported counts, per rule, with the diff of
// the first failures.
//
//	go run ./cmd/check [-name substr] [-rule id] [-show n] [-v] <cases dir>...
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"eslintgo/cli"
	"eslintgo/rule"
)

// fakeCWD stands for the recording's working directory: output paths under it become [CWD].
const fakeCWD = "/eslintgo-check/cwd"

type caseFile struct {
	name   string
	args   []string
	code   int
	stdin  string
	stdout string
	stderr string
}

func readCase(dir, name string) (*caseFile, error) {
	toml, err := os.ReadFile(filepath.Join(dir, name+".toml"))
	if err != nil {
		return nil, err
	}
	c := &caseFile{name: name}
	for _, line := range strings.Split(string(toml), "\n") {
		k, v, ok := strings.Cut(line, " = ")
		if !ok {
			continue
		}
		switch k {
		case "args":
			c.args, err = parseTOMLArray(v)
			if err != nil {
				return nil, fmt.Errorf("%s: args: %v", name, err)
			}
		case "status.code":
			c.code, _ = strconv.Atoi(v)
		case "status":
			c.code = -1
		}
	}
	read := func(ext string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name+"."+ext))
		return string(b)
	}
	c.stdin, c.stdout, c.stderr = read("stdin"), read("stdout"), read("stderr")
	return c, nil
}

// parseTOMLArray reads an array of TOML basic strings.
func parseTOMLArray(s string) ([]string, error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return nil, errors.New("not an array")
	}
	s = s[1 : len(s)-1]
	var out []string
	for i := 0; i < len(s); {
		switch s[i] {
		case ' ', ',', '\t', '\n':
			i++
			continue
		case '"':
		default:
			return nil, fmt.Errorf("unexpected %q", s[i])
		}
		i++
		var b strings.Builder
		for i < len(s) && s[i] != '"' {
			if s[i] == '\\' && i+1 < len(s) {
				i++
				switch s[i] {
				case 'n':
					b.WriteByte('\n')
				case 't':
					b.WriteByte('\t')
				case 'r':
					b.WriteByte('\r')
				case 'b':
					b.WriteByte('\b')
				case 'f':
					b.WriteByte('\f')
				case 'u', 'U':
					n := 4
					if s[i] == 'U' {
						n = 8
					}
					v, err := strconv.ParseUint(s[i+1:i+1+n], 16, 32)
					if err != nil {
						return nil, err
					}
					b.WriteRune(rune(v))
					i += n
				default:
					b.WriteByte(s[i])
				}
				i++
				continue
			}
			b.WriteByte(s[i])
			i++
		}
		i++
		out = append(out, b.String())
	}
	return out, nil
}

// matchText compares recorded text (with trycmd's `[..]` wildcard within a line and `...`
// lines) with actual text.
func matchText(expected, actual string) bool {
	if expected == actual {
		return true
	}
	if !strings.Contains(expected, "[..]") && !strings.Contains(expected, "...\n") {
		return false
	}
	var re strings.Builder
	re.WriteString(`(?s)\A`)
	for _, line := range strings.SplitAfter(expected, "\n") {
		if line == "...\n" {
			re.WriteString(`(?:.*\n)*?`)
			continue
		}
		parts := strings.Split(line, "[..]")
		for i, p := range parts {
			if i > 0 {
				re.WriteString(`[^\n]*?`)
			}
			re.WriteString(regexp.QuoteMeta(p))
		}
	}
	re.WriteString(`\z`)
	r, err := regexp.Compile(re.String())
	return err == nil && r.MatchString(actual)
}

// rulesOf returns the rule ids a case's --rule arguments name (crudely: the keys before ':').
var ruleKey = regexp.MustCompile(`"?([a-z][a-z0-9-]*(?:/[a-z0-9-]+)?)"?\s*:`)

func rulesOf(args []string) []string {
	var out []string
	seen := map[string]bool{}
	for i, a := range args {
		v := ""
		if a == "--rule" && i+1 < len(args) {
			v = args[i+1]
		} else if strings.HasPrefix(a, "--rule=") {
			v = a[len("--rule="):]
		}
		for _, m := range ruleKey.FindAllStringSubmatch(v, -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				out = append(out, m[1])
			}
		}
	}
	if len(out) == 0 {
		out = []string{"(none)"}
	}
	return out
}

type stat struct{ pass, fail, unsupported int }

func main() {
	nameFilter := flag.String("name", "", "only cases whose name contains this")
	ruleFilter := flag.String("rule", "", "only cases that configure this rule")
	show := flag.Int("show", 5, "diffs of the first N failures")
	verbose := flag.Bool("v", false, "list unsupported reasons")
	listFile := flag.String("passed", "", "write the names of passing cases to this file")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: check [-name s] [-rule id] [-show n] [-v] <cases dir>...")
		os.Exit(2)
	}
	total := stat{}
	perRule := map[string]*stat{}
	reasons := map[string]int{}
	reasonCases := map[string][]string{}
	shown := 0
	var passed []string
	for _, dir := range flag.Args() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		var names []string
		for _, e := range entries {
			if n, ok := strings.CutSuffix(e.Name(), ".toml"); ok {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			if *nameFilter != "" && !strings.Contains(name, *nameFilter) {
				continue
			}
			c, err := readCase(dir, name)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				continue
			}
			rs := rulesOf(c.args)
			if *ruleFilter != "" {
				found := false
				for _, r := range rs {
					if r == *ruleFilter {
						found = true
					}
				}
				if !found {
					continue
				}
			}
			res, err := cli.Run(c.args, c.stdin, fakeCWD)
			kind := "pass"
			if err != nil {
				kind = "unsupported"
				var u *rule.Unsupported
				reason := err.Error()
				if errors.As(err, &u) {
					reason = u.Reason
					if i := strings.IndexByte(reason, '\n'); i >= 0 {
						reason = reason[:i]
					}
				}
				reasons[reason]++
				if len(reasonCases[reason]) < 3 {
					reasonCases[reason] = append(reasonCases[reason], name)
				}
			} else {
				stdout := strings.ReplaceAll(res.Stdout, fakeCWD, "[CWD]")
				stderr := strings.ReplaceAll(res.Stderr, fakeCWD, "[CWD]")
				if res.Code != c.code || !matchText(c.stdout, stdout) || !matchText(c.stderr, stderr) {
					kind = "fail"
					if shown < *show {
						shown++
						fmt.Printf("--- FAIL %s/%s\nargs: %q\n", dir, name, c.args)
						if res.Code != c.code {
							fmt.Printf("exit code: want %d, got %d\n", c.code, res.Code)
						}
						if !matchText(c.stdout, stdout) {
							fmt.Printf("stdout:\n%s", diff(c.stdout, stdout))
						}
						if !matchText(c.stderr, stderr) {
							fmt.Printf("stderr:\n%s", diff(c.stderr, stderr))
						}
					}
				}
			}
			if kind == "pass" {
				passed = append(passed, name)
			}
			for _, r := range rs {
				s := perRule[r]
				if s == nil {
					s = &stat{}
					perRule[r] = s
				}
				bump(s, kind)
			}
			bump(&total, kind)
		}
	}
	var ids []string
	for r := range perRule {
		ids = append(ids, r)
	}
	sort.Strings(ids)
	fmt.Println("rule                                     pass   fail  unsup")
	for _, r := range ids {
		s := perRule[r]
		fmt.Printf("%-40s %5d  %5d  %5d\n", r, s.pass, s.fail, s.unsupported)
	}
	if *verbose {
		type kv struct {
			k string
			v int
		}
		var list []kv
		for k, v := range reasons {
			list = append(list, kv{k, v})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].v > list[j].v || list[i].v == list[j].v && list[i].k < list[j].k })
		fmt.Println("unsupported reasons:")
		for _, x := range list {
			fmt.Printf("%6d  %s  (%s)\n", x.v, x.k, strings.Join(reasonCases[x.k], ", "))
		}
	}
	fmt.Printf("total: %d cases, %d pass, %d fail, %d unsupported\n", total.pass+total.fail+total.unsupported, total.pass, total.fail, total.unsupported)
	if *listFile != "" {
		os.WriteFile(*listFile, []byte(strings.Join(passed, "\n")+"\n"), 0o644)
	}
	if total.fail > 0 {
		os.Exit(1)
	}
}

func bump(s *stat, kind string) {
	switch kind {
	case "pass":
		s.pass++
	case "fail":
		s.fail++
	default:
		s.unsupported++
	}
}

// diff is a line diff: the first differing line with context.
func diff(want, got string) string {
	w := strings.Split(want, "\n")
	g := strings.Split(got, "\n")
	i := 0
	for i < len(w) && i < len(g) && w[i] == g[i] {
		i++
	}
	var b strings.Builder
	for k := max(0, i-2); k < i; k++ {
		fmt.Fprintf(&b, "  %s\n", trunc(w[k]))
	}
	for k := i; k < min(len(w), i+3); k++ {
		fmt.Fprintf(&b, "- %s\n", trunc(w[k]))
	}
	for k := i; k < min(len(g), i+3); k++ {
		fmt.Fprintf(&b, "+ %s\n", trunc(g[k]))
	}
	return b.String()
}

func trunc(s string) string {
	if len(s) > 400 {
		// show around the first difference is the caller's job; keep lines readable
		return s[:400] + "..."
	}
	return s
}
