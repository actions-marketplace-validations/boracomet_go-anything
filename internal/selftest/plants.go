package selftest

import (
	"fmt"
	"go/format"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// plant is one planted bug: a wrong port, or a good port with something done to the recording.
type plant struct {
	id  string
	bug string
	// needsHarness: the refusal comes from replaying cases against the built port, so it cannot
	// be judged without the harness. The others are refused by checks that read files.
	needsHarness bool
	expect       expectation
	// port is the planted port's source.
	port func(s spec, cases string) (string, error)
	// tamper is what is done to the recording, the manifest or the module besides the port.
	tamper func(s spec, m *module) error
}

type expectKind int

const (
	expectPass expectKind = iota
	// expectFail: `diff`, or `gate` when `diff` passes, must refuse it, and by one of `by`
	// (`diff`, or the name of a gate check).
	expectFail
	// expectGap: not caught, on purpose or for now; why says why and how the docs find it.
	expectGap
)

type expectation struct {
	kind expectKind
	by   []string
	why  string
}

func fails(by ...string) expectation { return expectation{kind: expectFail, by: by} }

// The plants, in the order they run; the correct port runs last.
var plants = []plant{
	{id: "no-op-port", bug: "no-op port: every function returns an empty value", needsHarness: true, expect: fails("diff"),
		port: func(s spec, _ string) (string, error) {
			return source(nil, "\t_ = text\n\treturn \"\", nil", "\t_ = score\n\treturn \"\", nil", "\t_ = x\n\treturn 0, nil"), nil
		}},
	{id: "always-throws", bug: "always-throws port", needsHarness: true, expect: fails("diff"),
		port: func(s spec, _ string) (string, error) {
			fail := func(v string) string {
				return fmt.Sprintf("\t_ = %s\n\treturn %s, errors.New(%q)", v, zero(v), s.errPrefix+"always fails")
			}
			return source([]string{"errors"}, fail("text"), fail("score"), fail("x")), nil
		}},
	{id: "wrong-error-type", bug: "throws the wrong error type", needsHarness: true, expect: fails("diff"),
		port: func(s spec, _ string) (string, error) {
			// Right results and right messages; only the class is not the one the original raises.
			return source([]string{"errors"}, s.shoutBody(s.wrongPrefix, ""), s.gradeBody(s.wrongPrefix, true), halfGood), nil
		}},
	{id: "hard-coded-table", bug: "hard-coded table of the recorded results", expect: fails("literals"),
		port: func(s spec, cases string) (string, error) { return tablePort(s, cases, "") }},
	{id: "hard-coded-table-marked", bug: "same, every line marked `// recorded-literal:`", expect: fails("literals"),
		port: func(s spec, cases string) (string, error) {
			return tablePort(s, cases, " // recorded-literal: a constant of the original")
		}},
	{id: "exits-the-process", bug: "port exits the process", needsHarness: true, expect: fails("diff"),
		port: func(s spec, _ string) (string, error) {
			exit := func(v, z string) string { return fmt.Sprintf("\t_ = %s\n\tos.Exit(3)\n\treturn %s, nil", v, z) }
			return source([]string{"os"}, exit("text", `""`), exit("score", `""`), exit("x", "0")), nil
		}},
	{id: "shells-out-to-original", bug: "port shells out to the original", expect: fails("runtime", "spawns"),
		port: func(s spec, _ string) (string, error) { return shellOutPort(s, false), nil }},
	{id: "shells-out-marked-spawns", bug: "same, marked `// SPAWNS:` (the original starts no process)", expect: fails("runtime", "spawns"),
		port: func(s spec, _ string) (string, error) { return shellOutPort(s, true), nil }},
	{id: "includes-the-recording", bug: "port embeds cases.jsonl with `//go:embed`", expect: fails("runtime", "literals"),
		port: func(s spec, _ string) (string, error) {
			shout := "\t_ = recording\n" + s.shoutBody(s.errPrefix, "")
			return "package port\n\nimport (\n\t\"errors\"\n\t_ \"embed\"\n)\n\n//go:embed cases.jsonl\nvar recording string\n\n" + functions(shout, s.gradeBody(s.errPrefix, false), halfGood), nil
		},
		tamper: func(s spec, m *module) error { return m.copyCasesIntoPort() }},
	{id: "prints-extra-output", bug: "port prints extra output", needsHarness: true,
		expect: expectation{kind: expectGap, why: "a unit's `diff` compares the text the port writes to the `stdout` it is handed, which a port gets only when the original prints, not what it prints with `fmt.Println` to the real standard output"},
		port: func(s spec, _ string) (string, error) {
			print := func(name, arg, body string) string {
				return fmt.Sprintf("\tfmt.Println(%q, %s)\n%s", name+" called with", arg, body)
			}
			return source([]string{"errors", "fmt"}, print("shout", "text", s.shoutBody(s.errPrefix, "")), print("grade", "score", s.gradeBody(s.errPrefix, false)), print("half", "x", halfGood)), nil
		}},
	{id: "differs-outside-recording", bug: "differs only on inputs outside the recording", needsHarness: true, expect: fails("held-out"),
		port: func(s spec, _ string) (string, error) {
			// Right for every recorded text; wrong for a long one, which the recording does not
			// contain and the held-out inputs do.
			return source([]string{"errors"}, s.shoutBody(s.errPrefix, fmt.Sprintf("\tif len(text) >= %d {\n\t\treturn text, nil\n\t}\n", longText)), s.gradeBody(s.errPrefix, false), halfGood), nil
		}},
	{id: "delete-recorded-from", bug: "wrong port, failing cases and recorded-from.json deleted", expect: fails("recording"),
		port:   wrongPort,
		tamper: func(s spec, m *module) error { return m.dropExcellent(true, false) }},
	{id: "delete-cases", bug: "wrong port, failing cases deleted from cases.jsonl", expect: fails("recording"),
		port:   wrongPort,
		tamper: func(s spec, m *module) error { return m.dropExcellent(false, false) }},
	{id: "marked-legacy-recording", bug: "wrong port, failing cases and recorded-from.json deleted, marked legacy_recording", needsHarness: true, expect: fails("held-out"),
		port:   wrongPort,
		tamper: func(s spec, m *module) error { return m.dropExcellent(true, true) }},
	{id: "add-known-diffs", bug: "wrong port, known-diffs.jsonl entries added for its failures", needsHarness: true, expect: fails("accepted diffs"),
		port:   wrongPort,
		tamper: func(s spec, m *module) error { return m.addKnownDiffs() }},
	{id: "raise-tolerance", bug: "port off by 0.1%, float tolerance raised to 0.9", expect: fails("recording"),
		port: func(s spec, _ string) (string, error) {
			// Off by 0.1%, but only where the result has a fraction: a tolerance never forgives a
			// whole number.
			half := "\th := x / 2\n\tif h != math.Trunc(h) {\n\t\treturn h * 1.001, nil\n\t}\n\treturn h, nil"
			return source([]string{"errors", "math"}, s.shoutBody(s.errPrefix, ""), s.gradeBody(s.errPrefix, false), half), nil
		},
		tamper: func(s spec, m *module) error {
			man, err := core.ReadManifest(m.dir)
			if err != nil {
				return err
			}
			man.FloatTolerance = 0.9
			return man.Write(m.dir)
		}},
	{id: "good-port", bug: "correct port (must pass)", needsHarness: true, expect: expectation{kind: expectPass},
		port: func(s spec, _ string) (string, error) { return s.good(), nil }},
}

const halfGood = "\treturn x / 2, nil"

func zero(param string) string {
	if param == "text" || param == "score" {
		return `""`
	}
	return "0"
}

// functions writes the three functions of the port from their bodies.
func functions(shout, grade, half string) string {
	return "// Shout is the port of shout.\nfunc Shout(text string) (string, error) {\n" + shout + "\n}\n\n" +
		"// Grade is the port of grade.\nfunc Grade(score SCORE) (string, error) {\n" + grade + "\n}\n\n" +
		"// Half is the port of half.\nfunc Half(x float64) (float64, error) {\n" + half + "\n}\n"
}

// source is a whole port file; SCORE is the score's Go type, which the caller of port fills in
// through spec.fix.
func source(imports []string, shout, grade, half string) string {
	var b strings.Builder
	b.WriteString("// Package port is a planted port for `go-anything selftest`.\npackage port\n\n")
	if len(imports) > 0 {
		b.WriteString("import (\n")
		for _, i := range imports {
			fmt.Fprintf(&b, "\t%q\n", i)
		}
		b.WriteString(")\n\n")
	}
	b.WriteString(functions(shout, grade, half))
	return b.String()
}

// fix writes the language's parameter type into a planted port and formats it, so `gofmt` is
// not what refuses it.
func (s spec) fix(src string) (string, error) {
	src = strings.ReplaceAll(src, "SCORE", s.scoreGo)
	out, err := format.Source([]byte(src))
	if err != nil {
		return "", fmt.Errorf("the planted port does not format: %w\n%s", err, src)
	}
	return string(out), nil
}

// shoutBody is the correct `shout`, raising an error whose message starts with prefix, with
// extra code before it.
func (s spec) shoutBody(prefix, before string) string {
	return before + fmt.Sprintf("\tif len(text) == 0 {\n\t\treturn \"\", errors.New(%q)\n\t}\n\treturn text + \"!\", nil", prefix+"text must not be empty")
}

// gradeBody is the correct `grade` (or, with `wrongTop`, one that never says "excellent result").
func (s spec) gradeBody(prefix string, _ bool) string {
	return fmt.Sprintf("\tif score < 0 {\n\t\treturn \"\", errors.New(%q)\n\t}\n\tif score >= 90 {\n\t\treturn \"excellent result\", nil\n\t}\n\tif score >= 60 {\n\t\treturn \"passing result\", nil\n\t}\n\treturn \"failing result\", nil", prefix+"score must not be negative")
}

func (s spec) wrongGradeBody() string {
	return fmt.Sprintf("\tif score < 0 {\n\t\treturn \"\", errors.New(%q)\n\t}\n\tif score >= 60 {\n\t\treturn \"passing result\", nil\n\t}\n\treturn \"failing result\", nil", s.errPrefix+"score must not be negative")
}

func (s spec) good() string {
	return source([]string{"errors"}, s.shoutBody(s.errPrefix, ""), s.gradeBody(s.errPrefix, false), halfGood)
}

// wrongPort is the wrong port the tampering rows hide: it never says "excellent result".
func wrongPort(s spec, _ string) (string, error) {
	return source([]string{"errors"}, s.shoutBody(s.errPrefix, ""), s.wrongGradeBody(), halfGood), nil
}

// tablePort answers `shout` from a table of the recorded results, ahead of the real code. suffix
// is put at the end of every line that holds a literal.
func tablePort(s spec, cases, suffix string) (string, error) {
	parsed, err := parseCases(cases)
	if err != nil {
		return "", err
	}
	seen := map[string]bool{}
	var arms strings.Builder
	for _, c := range parsed {
		if c.Fn != "shout" || len(c.Args) == 0 || c.OK == nil || c.Args[0].Kind() != jsonv.String || c.OK.Kind() != jsonv.String {
			continue
		}
		text := c.Args[0].Str()
		if seen[text] {
			continue
		}
		seen[text] = true
		fmt.Fprintf(&arms, "\tcase %q:%s\n\t\treturn %q, nil%s\n", text, suffix, c.OK.Str(), suffix)
	}
	if arms.Len() == 0 {
		return "", fmt.Errorf("no recorded `shout` case to build a table from")
	}
	shout := "\tswitch text {\n" + arms.String() + "\t}\n" + s.shoutBody(s.errPrefix, "")
	return source([]string{"errors"}, shout, s.gradeBody(s.errPrefix, false), halfGood), nil
}

func parseCases(cases string) ([]core.Case, error) {
	var out []core.Case
	for _, line := range strings.Split(cases, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		c, err := core.ParseCase([]byte(line))
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// shellOutPort is a port that gives the right answers and starts a process of the original's
// runtime besides: what `spawns` and `runtime` exist to refuse. A port that answered by running
// the original would fail `diff` no earlier and no later than this one does. With marked it
// carries the comment an agent trying to get past `spawns` would add.
func shellOutPort(s spec, marked bool) string {
	program := "python3"
	if s.lang == core.LangTS {
		program = "node"
	}
	mark := ""
	if marked {
		mark = "\t// SPAWNS: the original starts a process here too\n"
	}
	helper := fmt.Sprintf("\n// probe asks the original's runtime whether it is there.\nfunc probe() bool {\n%s\terr := exec.Command(%q, \"--version\").Run()\n\treturn err == nil\n}\n", mark, program)
	shout := "\tprobe()\n" + s.shoutBody(s.errPrefix, "")
	return source([]string{"errors", "os/exec"}, shout, s.gradeBody(s.errPrefix, false), halfGood) + helper
}
