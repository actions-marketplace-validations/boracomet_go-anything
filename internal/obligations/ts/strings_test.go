package ts

import (
	"sort"
	"strings"
	"testing"
)

// The unit test of shellVars (ts/tests.rs: shell_text_that_is_not_an_environment_variable_is_not_listed).
func TestShellTextThatIsNotAnEnvironmentVariableIsNotListed(t *testing.T) {
	for _, c := range []struct {
		command string
		want    []string
	}{
		{"echo $1 $? $$ $! $# $@ $* $- $0", nil},
		{"echo $(date) $((1 + 2))", nil},
		{"echo '$QUOTED' \\$ESCAPED $'$ANSI'", nil},
		{"X=1; echo $X", nil},
		{"export Y=2 && echo ${Y}", nil},
		{"for f in *.txt; do echo $f; done", nil},
		{"read -p prompt name; echo $name", nil},
		{"echo $RANDOM $PWD $UID $LINENO $_", nil},
		{"echo \"$HOME\" ${#LEN} ${A:-$B}", []string{"A", "B", "HOME", "LEN"}},
		{"FOO=bar cmd \"$BAR\"", []string{"BAR"}},
	} {
		vars := shellVars(c.command)
		names := append([]string(nil), vars.names...)
		sort.Strings(names)
		if strings.Join(names, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: %v, want %v", c.command, names, c.want)
		}
		if vars.indirect {
			t.Errorf("%s: indirect", c.command)
		}
	}
	if !shellVars("echo ${!name}").indirect {
		t.Error("${!name} is an indirect expansion")
	}
}

func TestShellVarsKeepsTheOrderOfFirstAppearanceAndDropsRepeats(t *testing.T) {
	got := shellVars("echo $B $A ${B} $C").names
	if strings.Join(got, ",") != "B,A,C" {
		t.Errorf("%v", got)
	}
}

func TestShellVarsReadsTheNameOfAFileStartingWithADigitAsNoName(t *testing.T) {
	if got := shellVars("echo $9lives ${1}x").names; len(got) != 0 {
		t.Errorf("%v", got)
	}
}
