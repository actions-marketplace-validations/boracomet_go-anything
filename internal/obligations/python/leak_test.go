package python

// The leak tests of rust-anything's `python/tests.rs`: a tracked object that leaves the file, or
// enters it, without being consumed by a recognised form leaves a site. The parsers are read by
// the argparse detector (argparse.go), so these pass only with the whole package in place.

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

func TestAParserHandedToCodeElsewhereIsASite(t *testing.T) {
	source := `import argparse
import plugins
p = argparse.ArgumentParser()
p.add_argument('--known')
plugins.extend(p)
p.parse_args()
`
	eq(t, "flags", found(source, obligations.Flag), []string{"--known"})
	reason := "argparse parser p is passed to plugins.extend; what is added to it there is not enumerated"
	eq(t, "flag sites", unresolved(source, obligations.Flag), []string{reason})
	eq(t, "command sites", unresolved(source, obligations.Command), []string{reason})
}

func TestALocalHelperIsFollowedUntilItHandsTheParserOn(t *testing.T) {
	kept := `import argparse
def add(parser):
    parser.add_argument('--x')
p = argparse.ArgumentParser()
add(p)
p.parse_args()
`
	// The helper keeps the parser: only the usual site of a parser received as a parameter remains.
	eq(t, "kept", unresolved(kept, obligations.Flag), []string{"flag is added to a parser passed as a parameter; its command is not known"})
	handed := `import argparse
import plugins
def add(parser):
    plugins.extend(parser)
p = argparse.ArgumentParser()
add(p)
p.parse_args()
`
	eq(t, "handed", unresolved(handed, obligations.Flag), []string{
		"argparse parser p is passed to add, which hands it on to code outside this file; what is added to it there is not enumerated",
	})
}

func TestAParserBuiltByAFactoryAndHandedOnIsASite(t *testing.T) {
	source := `import argparse
import plugins
def build():
    p = argparse.ArgumentParser()
    p.add_argument('--x')
    return p
plugins.register(build())
`
	found := false
	for _, r := range unresolved(source, obligations.Flag) {
		found = found || strings.HasPrefix(r, "argparse parser build() is passed to plugins.register")
	}
	if !found {
		t.Errorf("%v", unresolved(source, obligations.Flag))
	}
}

func TestAParserStoredOnAnotherObjectIsASite(t *testing.T) {
	source := `import argparse
import registry
p = argparse.ArgumentParser()
registry.parser = p
p.parse_args()
`
	eq(t, "unresolved", unresolved(source, obligations.Flag), []string{
		"argparse parser p is stored in registry.parser; what is added to it there is not enumerated",
	})
}

func TestAParserStoredInACollectionOrUsedInAnOddExpressionIsASite(t *testing.T) {
	collection := "import argparse\np = argparse.ArgumentParser()\nparsers = [p]\n"
	if n := len(unresolved(collection, obligations.Flag)); n != 1 {
		t.Errorf("collection: %d sites %v", n, run(collection).Unresolved)
	}
	assert := "import argparse\np = argparse.ArgumentParser()\nx = p or None\n"
	// A boolean expression only looks at the object.
	eq(t, "boolean", unresolved(assert, obligations.Flag), none())
	odd := "import argparse\np = argparse.ArgumentParser()\nx = p + 1\n"
	got := unresolved(odd, obligations.Flag)
	if len(got) != 1 || !strings.Contains(got[0], "used in an expression of kind binary operator") {
		t.Errorf("odd: %v", got)
	}
}

func TestAParserPassedToAHarmlessBuiltinIsConsumed(t *testing.T) {
	source := "import argparse\np = argparse.ArgumentParser()\nprint(p)\nrepr(p)\nlen([])\nisinstance(p, object)\n"
	eq(t, "unresolved", unresolved(source, obligations.Flag), none())
}

func TestManyReferencesToATrackedParserStayLinear(t *testing.T) {
	source := "import argparse\np = argparse.ArgumentParser()\n" + strings.Repeat("p.add_argument('--x')\n", deep) + "p.parse_args()\n"
	eq(t, "flags", found(source, obligations.Flag), []string{"--x"})
	nested := "import argparse\np = argparse.ArgumentParser()\nx = " + strings.Repeat("(", deep) + "p" + strings.Repeat(")", deep) + "\n"
	run(nested)
}

func TestAFunctionThatCallsItselfDoesNotLoopWhenFollowingAParameter(t *testing.T) {
	source := `import argparse
def walk(parser, n):
    if n:
        walk(parser, n - 1)
    parser.add_argument('--x')
p = argparse.ArgumentParser()
walk(p, 3)
`
	run(source)
	deepChain := "import argparse\nimport plugins\ndef a(p):\n    b(p)\ndef b(p):\n    c(p)\ndef c(p):\n    d(p)\ndef d(p):\n    e(p)\ndef e(p):\n    plugins.x(p)\nq = argparse.ArgumentParser()\na(q)\n"
	// Beyond the hops the answer is yes: the safe side.
	if n := len(unresolved(deepChain, obligations.Flag)); n != 1 {
		t.Errorf("chain: %d sites %v", n, run(deepChain).Unresolved)
	}
}
