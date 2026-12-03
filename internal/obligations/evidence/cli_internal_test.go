package evidence

// Ported from the unit tests of rust-anything's src/obligations/evidence/cli.rs.

import (
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

func flagOb(id, name string, detail *string) obligations.Obligation {
	return obligations.Obligation{ID: id, Family: obligations.Flag, Name: name, Site: "cli.ts:1", Detail: detail}
}

func sp(s string) *string { return &s }

func TestAFlagIDGivesItsCommandAndName(t *testing.T) {
	for _, c := range []struct {
		id, name string
		scope    *string
	}{
		{"flag:cli.ts#serve/--port", "--port", sp("serve")},
		{"flag:cli.ts#db migrate/--steps~2", "--steps", sp("db migrate")},
		{"flag:cli.ts#--verbose", "--verbose", nil},
	} {
		scope, name := scopeAndName(flagOb(c.id, c.name, nil))
		if name != c.name || !reflect.DeepEqual(scope, c.scope) {
			t.Errorf("%s: got %v %q", c.id, scope, name)
		}
	}
}

func TestSpellingsComeFromTheNameAndTheAliasesOfTheDetail(t *testing.T) {
	if got := tokens(flagOb("flag:a#--port", "--port", sp("-p <number>"))); !reflect.DeepEqual(got, []string{"--port", "-p"}) {
		t.Errorf("%v", got)
	}
	o := flagOb("flag:a#--debug", "--debug", sp("--no-debug, -d"))
	if got := tokens(o); !reflect.DeepEqual(got, []string{"--debug", "--no-debug", "-d"}) {
		t.Errorf("%v", got)
	}
	if valueMarker(o) != "" {
		t.Error("no marker expected")
	}
}

func TestAValueMarkerIsReadFromCommanderAndYargsFormsOnly(t *testing.T) {
	for detail, want := range map[string]string{"-p <number>": "number", "(number)": "number", "(boolean)": "", "(count)": ""} {
		if got := valueMarker(flagOb("flag:a#--q", "--q", sp(detail))); got != want {
			t.Errorf("%s: %q", detail, got)
		}
	}
}

func TestAFlagIsNamedAloneOrWithAnEqualsSignNeverAfterTheSeparator(t *testing.T) {
	toks := []string{"--port", "-p"}
	for _, c := range []struct {
		args []string
		want hit
	}{
		{[]string{"serve", "--port", "1"}, hitNamed},
		{[]string{"serve", "--port=1"}, hitNamed},
		{[]string{"-p", "1"}, hitNamed},
		{[]string{"serve", "--portal"}, hitAbsent},
		{[]string{"serve", "--", "--port"}, hitAbsent},
		{[]string{"serve", "-p1"}, hitAbsent},
	} {
		if got := flagHit(c.args, toks); got != c.want {
			t.Errorf("%v: %v", c.args, got)
		}
	}
}

func TestAFlagRightAfterAnOptionMayBeItsValue(t *testing.T) {
	toks := []string{"--port"}
	for _, c := range []struct {
		args []string
		want hit
	}{
		{[]string{"d", "--host", "--port"}, hitAfterOption},
		{[]string{"--host", "h", "--port"}, hitNamed},
		{[]string{"--host=h", "--port"}, hitNamed},
		{[]string{"--host", "--port", "x", "--port"}, hitNamed},
	} {
		if got := flagHit(c.args, toks); got != c.want {
			t.Errorf("%v: %v", c.args, got)
		}
	}
}

func decl(scope *string, file string, toks ...string) declared {
	return declared{scope: scope, file: file, tokens: toks}
}

func restDecl(scope *string, file string, toks ...string) declared {
	d := decl(scope, file, toks...)
	d.restOption = true
	return d
}

func testCommand(id, name, site string) command {
	return command{id: id, file: site, name: name, variants: [][]string{strings.Fields(name)}}
}

// registry is `serve` and `db` with `db migrate`, a global `--verbose`/`-v`, `--port`/`-p` and
// `--host` for `serve`, `--steps` for `db migrate`.
func registry() ([]command, []declared) {
	// Two variables, not one return of two literals: gofmt 1.25 and 1.27 indent that differently.
	commands := []command{
		testCommand("command:a#serve", "serve", "a"),
		testCommand("command:a#db", "db", "a"),
		testCommand("command:a#db migrate", "db migrate", "a"),
	}
	flags := []declared{
		decl(nil, "a", "--verbose", "-v"),
		decl(sp("serve"), "a", "--port", "-p"),
		decl(sp("serve"), "a", "--host"),
		decl(sp("db migrate"), "a", "--steps"),
	}
	return commands, flags
}

func read(commands []command, flags []declared, args ...string) string {
	if args == nil {
		args = []string{}
	}
	return readCase(commands, flags, RecordedStatus{Kind: StatusCode}, args, winOf(commands, args))
}

func TestARemainderPositionalRefusesAnOptionAfterAPlainWord(t *testing.T) {
	commands, flags := registry()
	flags = append(flags, declared{scope: sp("serve"), file: "a", remainder: sp("rest")})
	for _, args := range [][]string{{"serve", "src", "x", "--verbose"}, {"serve", "--port", "1", "--verbose"}, {"serve", "x", "-v"}} {
		if why := read(commands, flags, args...); !strings.Contains(why, "takes the rest of the line (`rest`)") {
			t.Errorf("%v: %q", args, why)
		}
	}
	for _, args := range [][]string{{"serve", "--verbose", "src", "x"}, {"serve", "src", "x"}, {"serve", "--verbose"}, {"serve", "src", "--", "--verbose"}, {"serve", "-"}, {"db", "migrate", "x", "--steps", "1"}} {
		if why := read(commands, flags, args...); why != "" {
			t.Errorf("%v: %q", args, why)
		}
	}
}

func TestAGlobalRemainderPositionalCountsFromTheCommandWords(t *testing.T) {
	commands, flags := registry()
	flags = append(flags, declared{file: "a", remainder: sp("rest")})
	if why := read(commands, flags, "serve", "--verbose"); why != "" {
		t.Error(why)
	}
	if read(commands, flags, "serve", "x", "--verbose") == "" {
		t.Error("must be refused")
	}
	global := []declared{{file: "a", tokens: []string{"--fast"}, remainder: sp("rest")}}
	if read(nil, global, "build", "--fast") == "" {
		t.Error("must be refused")
	}
	if why := read(nil, global, "--fast", "build"); why != "" {
		t.Error(why)
	}
}

func TestAnOptionThatTakesTheRestOfTheLineRefusesAnOptionAfterIt(t *testing.T) {
	commands, flags := registry()
	flags = append(flags, restDecl(sp("serve"), "a", "--rest", "-r"))
	for _, args := range [][]string{
		{"serve", "--rest", "x", "--verbose"}, {"serve", "--rest", "--verbose"}, {"serve", "--rest=x", "--port", "1"},
		{"serve", "-r", "x", "-v"}, {"serve", "--port", "1", "--rest", "x", "--host", "h"},
	} {
		if why := read(commands, flags, args...); !strings.Contains(why, "takes the rest of the line") {
			t.Errorf("%v: %q", args, why)
		}
	}
	for _, args := range [][]string{
		{"serve", "--rest", "x", "y"}, {"serve", "--rest"}, {"serve", "--verbose", "--rest", "x"},
		{"serve", "--rest", "x", "--", "--verbose"}, {"serve", "--port", "1"}, {"db", "migrate", "--steps", "1", "-v"},
	} {
		if why := read(commands, flags, args...); why != "" {
			t.Errorf("%v: %q", args, why)
		}
	}
}

func TestAGlobalOptionThatTakesTheRestOfTheLineIsRefusedTheSameWay(t *testing.T) {
	commands, flags := registry()
	flags = append(flags, restDecl(nil, "a", "--rest"))
	if read(commands, flags, "serve", "--rest", "x", "-v") == "" {
		t.Error("must be refused")
	}
	if why := read(commands, flags, "serve", "--rest", "x"); why != "" {
		t.Error(why)
	}
	global := []declared{restDecl(nil, "a", "--rest"), decl(nil, "a", "--fast")}
	if read(nil, global, "--rest", "x", "--fast") == "" {
		t.Error("must be refused")
	}
	if why := read(nil, global, "--fast", "--rest", "x"); why != "" {
		t.Error(why)
	}
}

func TestAnOptionMarkedAsTakingTheRestOfTheLineIsReadFromItsDetail(t *testing.T) {
	marked := func(d *string) bool { return flagOb("flag:a#--rest", "--rest", d).IsRemainderOption() }
	if !marked(sp("takes the rest of the line")) || !marked(sp("-r; takes the rest of the line")) {
		t.Error("marked")
	}
	if marked(sp("-r")) || marked(nil) || marked(sp("takes the rest of the line today")) {
		t.Error("not marked")
	}
	if got := tokens(flagOb("flag:a#--rest", "--rest", sp("-r; takes the rest of the line"))); !reflect.DeepEqual(got, []string{"--rest", "-r"}) {
		t.Errorf("%v", got)
	}
}

func TestTheWordOfAPositionalIsReadFromItsName(t *testing.T) {
	for _, n := range []string{"<rest...>", "[rest...]", "<rest>"} {
		if got := positionalWord(n); got != "rest" {
			t.Errorf("%s: %s", n, got)
		}
	}
}

func TestACaseIsReadOnlyWhenEveryOptionBeforeTheSeparatorIsDeclared(t *testing.T) {
	commands, flags := registry()
	for _, args := range [][]string{{"serve", "-p", "1", "--verbose"}, {"serve", "--port=1", "--host", "h"}, {"serve", "-v"}, {"serve", "--", "--anything", "-fh"}} {
		if why := read(commands, flags, args...); why != "" {
			t.Errorf("%v: %s", args, why)
		}
	}
	for _, args := range [][]string{{"-v", "serve"}, {"--config", "serve"}} {
		if why := read(commands, flags, args...); why != "it puts an option before the command" {
			t.Errorf("%v: %s", args, why)
		}
	}
	for _, args := range [][]string{{"serve", "-pv"}, {"serve", "--por"}, {"serve", "--vers"}, {"serve", "--nope"}, {"serve", "--host", "-h"}, {"serve", "--port", "-5"}, {"serve", "-p=1"}} {
		why := read(commands, flags, args...)
		if !strings.Contains(why, "is not a declared option") && !strings.Contains(why, "help or version") {
			t.Errorf("%v: %q", args, why)
		}
	}
	if read(commands, flags, "db", "--port", "1") == "" || read(commands, flags, "serve", "--steps", "1") == "" {
		t.Error("an option of another command must not be read")
	}
}

func TestAnUndeclaredSpellingIsNotReadEvenIfItLooksLikeADeclaredOne(t *testing.T) {
	commands, flags := registry()
	if read(commands, flags, "serve", "--helpful") == "" {
		t.Error("must be refused")
	}
	flags = append(flags, decl(sp("serve"), "a", "--helpful"))
	if why := read(commands, flags, "serve", "--helpful"); why != "" {
		t.Error(why)
	}
}

func TestHelpAndVersionSpellingsMakeACaseUnreadEvenWhenDeclared(t *testing.T) {
	commands, flags := registry()
	flags = append(flags, decl(nil, "a", "--version", "-V"), decl(nil, "a", "--help", "-h"))
	for _, args := range [][]string{{"serve", "--help"}, {"serve", "-h"}, {"serve", "--version"}, {"serve", "-V"}, {"serve", "--version=1"}, {"serve", "--help=x"}} {
		if why := read(commands, flags, args...); !strings.Contains(why, "help or version") {
			t.Errorf("%v: %q", args, why)
		}
	}
	if why := read(commands, flags, "serve", "--", "--help"); why != "" {
		t.Error(why)
	}
}

func TestAFirstWordMustBeADeclaredCommandAndASubcommandMustBeDeclared(t *testing.T) {
	commands, flags := registry()
	if why := read(commands, flags, "help", "serve"); !strings.Contains(why, "`help` is not a declared command") {
		t.Error(why)
	}
	if read(commands, flags, "help", "--verbose") == "" {
		t.Error("must be refused")
	}
	if why := read(commands, flags); !strings.Contains(why, "no arguments") {
		t.Error(why)
	}
	if why := read(commands, flags, "db", "help"); !strings.Contains(why, "not a declared subcommand of `db`") {
		t.Error(why)
	}
	if why := read(commands, flags, "db", "migrate", "--steps", "2"); why != "" {
		t.Error(why)
	}
	for _, args := range [][]string{{"db"}, {"db", "--verbose"}, {"db", "--", "migrate"}} {
		if why := read(commands, flags, args...); why != "`db` is given no subcommand" {
			t.Errorf("%v: %q", args, why)
		}
	}
	if why := read(commands, flags, "serve", "-"); why != "" {
		t.Error(why)
	}
	if why := read(commands, flags, "serve", "dir"); why != "" {
		t.Error(why)
	}
}

func TestOnlyAnExitCodeOfZeroReadsACase(t *testing.T) {
	commands, flags := registry()
	args := []string{"serve", "--port", "1"}
	w := winOf(commands, args)
	for _, c := range []struct {
		s    RecordedStatus
		want string
	}{
		{RecordedStatus{Kind: StatusCode}, ""},
		{RecordedStatus{Kind: StatusCode, Code: 2}, "it records exit code 2"},
		{RecordedStatus{Kind: StatusCode, Code: 1}, "it records exit code 1"},
		{RecordedStatus{Kind: StatusFailed}, "it records a failed run"},
		{RecordedStatus{Kind: StatusInterrupted}, "it records an interrupted run"},
		{RecordedStatus{Kind: StatusSkipped}, "it is skipped"},
	} {
		if got := readCase(commands, flags, c.s, args, w); got != c.want {
			t.Errorf("%v: %q", c.s, got)
		}
	}
}

func TestAFlagScopedToACommandTheRegistryDoesNotListIsNotDeclared(t *testing.T) {
	if read(nil, []declared{decl(sp("serve"), "a", "--port")}, "--port", "1") == "" {
		t.Error("must be refused")
	}
	if why := read(nil, []declared{decl(nil, "a", "--port")}, "--port", "1"); why != "" {
		t.Error(why)
	}
}

func TestWithoutADeclaredCommandOnlyTheOptionsAreJudged(t *testing.T) {
	flags := []declared{decl(nil, "a", "--verbose")}
	if why := read(nil, flags); why != "" {
		t.Error(why)
	}
	if why := read(nil, flags, "whatever", "--verbose"); why != "" {
		t.Error(why)
	}
	if read(nil, flags, "--nope") == "" || read(nil, flags, "-h") == "" {
		t.Error("must be refused")
	}
}

func TestOnlyALeadingOptionHidesTheCommand(t *testing.T) {
	if !startsWithOption([]string{"--config", "serve"}) || !startsWithOption([]string{"-vc", "serve"}) {
		t.Error("leading option")
	}
	if startsWithOption([]string{"-", "serve"}) || startsWithOption([]string{"serve", "--config"}) || startsWithOption(nil) {
		t.Error("no leading option")
	}
}

func TestAliasesAreReadFromBothDetailForms(t *testing.T) {
	o := flagOb("command:a#serve", "serve", sp("<dir>; alias s, t; default command"))
	o.Family = obligations.Command
	if got := aliases(o); !reflect.DeepEqual(got, []string{"s", "t"}) {
		t.Errorf("%v", got)
	}
	o.Detail = sp("aliases: a, b")
	if got := aliases(o); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("%v", got)
	}
	if got := variants(o); !reflect.DeepEqual(got, [][]string{{"serve"}, {"a"}, {"b"}}) {
		t.Errorf("%v", got)
	}
	sub := flagOb("command:a#db migrate", "db migrate", sp("alias m"))
	sub.Family = obligations.Command
	if got := variants(sub); !reflect.DeepEqual(got, [][]string{{"db", "migrate"}, {"db", "m"}}) {
		t.Errorf("%v", got)
	}
}

func TestACommandIsReadFromTheFirstWordAndTheLongestWins(t *testing.T) {
	commands := []command{testCommand("command:a#db", "db", "a"), testCommand("command:a#db migrate", "db migrate", "a")}
	if w := winOf(commands, []string{"db", "migrate", "--steps"}); w.kind != winOne || w.command != 1 || w.after != 2 {
		t.Errorf("%+v", w)
	}
	for _, args := range [][]string{{"x", "db"}, {"--v", "db"}, {}} {
		if w := winOf(commands, args); w.kind != winNone {
			t.Errorf("%v: %+v", args, w)
		}
	}
}

func TestTheSameCommandInTwoFilesIsNotToldApart(t *testing.T) {
	commands := []command{testCommand("command:a#serve", "serve", "a"), testCommand("command:b#serve", "serve", "b")}
	if w := winOf(commands, []string{"serve"}); w.kind != winMany || w.after != 1 || !reflect.DeepEqual(w.all, []int{0, 1}) {
		t.Errorf("%+v", w)
	}
}
