package evidence

// The commands, flags and environment variables, bound to the CLI cases.
//
// A case is an `args` and an `env.add`. Nothing here runs anything: the recorded arguments are
// read. When in doubt, the obligation stays without a case.
//
// A case is read only if the registry explains each of its tokens before `--` (readCase, the
// only function that decides this). An unread case credits no command, no flag and no variable;
// the obligation it would have credited says so in its note. The conditions, all necessary:
//
//   - Every token before `--` that starts with `-` and is longer than one character is exactly
//     one spelling of a flag declared for the case's scope, or `--name=value`.
//   - `--help`, `-h`, `--version`, `-V` make the case unread even if the registry declares them.
//   - When the registry declares at least one command: empty `args` are not read; a first word
//     must be a declared command or alias; a command with subcommands needs one of them next.
//   - A positional or an option that takes the rest of the line refuses an option after it.
//
// While the registry has a `flag` site it could not enumerate, no flag is bound by a rule. The
// declared bindings (go/obligations-bindings.toml) remain the way out.
//
// For a case that is read: a command is named by the first words of `args`; a flag is counted if
// written alone or as `--name=value`, before `--`, and not right after an option; a variable set
// to an empty value is not bound.

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// informationalSpellings make the program print something and stop.
var informationalSpellings = []string{"--help", "-h", "--version", "-V"}

type prepared struct {
	reference string
	args      []string
	env       map[string]string
	// unread is why the case is not read, "" if it is. Only the cases that are read credit.
	unread string
}

type command struct {
	id   string
	file string
	name string
	// variants are the ways to write the command: its name, and each alias for its last word.
	variants [][]string
}

// declared is a declared flag: its command (nil if global), its file, its spellings.
type declared struct {
	scope  *string
	file   string
	tokens []string
	// remainder is the name of the positional when it can swallow the options after it.
	remainder *string
	// restOption: an option that can swallow the options written after it.
	restOption bool
}

type winKind int

const (
	winNone winKind = iota
	winOne
	winMany
)

// win is the command that a case names: none, one (the longest), or many of the same length.
type win struct {
	kind    winKind
	command int   // winOne
	all     []int // winMany
	after   int   // the position that follows its words
}

type flagKey struct {
	scope string
	has   bool
	name  string
}

type cliIndex struct {
	cases     []prepared
	commands  []command
	wins      []win
	flagNames map[flagKey]int
	// flagSites: the flag sites the registry could not enumerate (site, reason).
	flagSites             [][2]string
	declared              []declared
	subcommandOwnsOptions bool
	// closed: why the registry does not allow explaining a command line no case records.
	closed string
}

func newCLIIndex(ledger *obligations.Ledger, recorded []RecordedCase) *cliIndex {
	x := &cliIndex{flagNames: map[flagKey]int{}}
	for _, o := range ledger.Obligations {
		if o.Family == obligations.Command {
			x.commands = append(x.commands, command{id: o.ID, file: FileOf(o), name: o.Name, variants: variants(o)})
		}
	}
	for _, o := range ledger.Obligations {
		if o.Family != obligations.Flag {
			continue
		}
		scope, name := scopeAndName(o)
		d := declared{scope: scope, file: FileOf(o), tokens: tokens(o), restOption: o.IsRemainderOption()}
		if o.IsRemainder() {
			w := positionalWord(name)
			d.remainder = &w
		}
		x.declared = append(x.declared, d)
		x.flagNames[keyOf(scope, name)]++
	}
	x.subcommandOwnsOptions = ledger.Language == core.LangPython
	for _, c := range recorded {
		if c.Status.Kind == StatusSkipped {
			continue
		}
		w := winOf(x.commands, c.Args)
		x.cases = append(x.cases, prepared{
			reference: "cli:" + c.Name,
			args:      c.Args,
			env:       c.EnvAdd,
			unread:    readCase(x.commands, x.declared, c.Status, c.Args, w),
		})
		x.wins = append(x.wins, w)
	}
	x.closed = closedReason(ledger)
	for _, u := range ledger.Unresolved {
		if u.Family == obligations.Flag {
			x.flagSites = append(x.flagSites, [2]string{u.Site, u.Reason})
		}
	}
	return x
}

func keyOf(scope *string, name string) flagKey {
	if scope == nil {
		return flagKey{name: name}
	}
	return flagKey{scope: *scope, has: true, name: name}
}

// explains: does the registry explain a command line that no case records? "" only if readCase
// would read it as a case that exits 0 and the registry is closed on commands and flags.
func (x *cliIndex) explains(args []string) string {
	if x.closed != "" {
		return x.closed
	}
	w := winOf(x.commands, args)
	if why := readCase(x.commands, x.declared, RecordedStatus{Kind: StatusCode}, args, w); why != "" {
		return why
	}
	if len(x.commands) == 0 {
		spelled := false
		for _, a := range beforeSeparator(args) {
			name := optionName(a)
			if strings.HasPrefix(a, "-") && len(a) > 1 {
				for _, d := range x.declared {
					if slices.Contains(d.tokens, name) {
						spelled = true
					}
				}
			}
		}
		if !spelled {
			return "the registry lists no command and the line names no declared option"
		}
	}
	return ""
}

// optionName is `--name` of `--name=value`, or the token itself.
func optionName(a string) string {
	if strings.HasPrefix(a, "--") {
		if n, _, ok := strings.Cut(a, "="); ok {
			return n
		}
	}
	return a
}

// unreadNote is the note of an obligation that unread cases would have credited.
func (x *cliIndex) unreadNote(would func(i int, c *prepared) bool) string {
	var found []string
	for i := range x.cases {
		c := &x.cases[i]
		if c.unread != "" && would(i, c) {
			found = append(found, fmt.Sprintf("%s is not read: %s", c.reference, c.unread))
		}
	}
	if len(found) == 0 {
		return ""
	}
	sort.Strings(found)
	more := max(len(found)-3, 0)
	if len(found) > 3 {
		found = found[:3]
	}
	note := strings.Join(found, "; ")
	if more > 0 {
		note += fmt.Sprintf(" (and %d more)", more)
	}
	return note
}

func (x *cliIndex) command(o obligations.Obligation) Verdict {
	candidate := strPtr(commandCandidate(o))
	me := -1
	for i, c := range x.commands {
		if c.id == o.ID {
			me = i
			break
		}
	}
	if me < 0 {
		return Uncovered("not a command the ledger lists", candidate)
	}
	cases, ambiguous := set{}, set{}
	for i, c := range x.cases {
		if c.unread != "" {
			continue
		}
		switch w := x.wins[i]; {
		case w.kind == winOne && w.command == me:
			cases[c.reference] = true
		case w.kind == winMany && slices.Contains(w.all, me):
			ambiguous[c.reference] = true
		}
	}
	if len(cases) > 0 {
		return Matched("cli-command", cases)
	}
	unread := x.unreadNote(func(i int, c *prepared) bool {
		w := x.wins[i]
		byWindow := (w.kind == winOne && w.command == me) || (w.kind == winMany && slices.Contains(w.all, me))
		// A case that puts an option first has no window: it is named if the command (or an
		// alias) appears among its arguments before `--`.
		return byWindow || (startsWithOption(c.args) && namesCommand(&x.commands[me], c.args))
	})
	var note string
	switch {
	case len(ambiguous) > 0:
		note = fmt.Sprintf("%s could run it or another command of the same name: bind a case", Cite(ambiguous))
	case unread != "":
		note = unread + ": bind a case"
	default:
		note = fmt.Sprintf("no recorded case runs `%s`", o.Name)
	}
	return Uncovered(note, candidate)
}

type hit int

const (
	hitAbsent hit = iota
	hitNamed
	hitAfterOption
)

func (x *cliIndex) flag(o obligations.Obligation) Verdict {
	candidate := strPtr(flagCandidate(o))
	uncovered := func(note string) Verdict { return Uncovered(note, candidate) }
	// Refusal first: an unread flag site, anywhere in the registry, removes every automatic
	// binding.
	if len(x.flagSites) > 0 {
		first := x.flagSites[0]
		and := ""
		if more := len(x.flagSites) - 1; more > 0 {
			and = fmt.Sprintf(" (and %d more)", more)
		}
		return uncovered(fmt.Sprintf("a flag declaration is not read (`%s`: %s)%s: what an argument means on this command line is not known: bind a case", first[0], first[1], and))
	}
	scope, name := scopeAndName(o)
	if o.IsPositional() || strings.HasPrefix(name, "<") || strings.HasPrefix(name, "[") {
		return uncovered("a positional argument is not linked automatically: bind a case")
	}
	toks := tokens(o)
	if len(toks) == 0 {
		return uncovered(fmt.Sprintf("`%s` has no spelling the rule can look for in the arguments", name))
	}
	for _, t := range toks {
		if informational(t) {
			return uncovered("help and version cases are not read: bind a case explicitly")
		}
	}
	same, ok := x.flagNames[keyOf(scope, name)]
	if !ok {
		same = 1
	}
	if same > 1 {
		return uncovered(fmt.Sprintf("%d obligations share this name; bind a case explicitly", same))
	}
	var scopeCmds []int
	if scope != nil {
		scopeCmds = scopeCommands(x.commands, o, *scope)
		if len(scopeCmds) == 0 {
			return uncovered(fmt.Sprintf("its command `%s` is not one the ledger lists: bind a case", *scope))
		}
	}
	flagFile := FileOf(o)
	// slice is the arguments where the flag is read for this case, or nil if it is not there.
	slice := func(i int, c *prepared) ([]string, bool) {
		w := x.wins[i]
		if scope == nil {
			switch {
			case w.kind == winOne && x.subcommandOwnsOptions:
				named := &x.commands[w.command]
				shadowed := false
				for _, d := range x.declared {
					if d.file == named.file && d.scope != nil && *d.scope == named.name {
						for _, t := range d.tokens {
							if slices.Contains(toks, t) {
								shadowed = true
							}
						}
					}
				}
				if named.file == flagFile && !shadowed {
					return c.args, true
				}
				return nil, false
			case w.kind == winMany && x.subcommandOwnsOptions:
				return nil, false
			}
			return c.args, true
		}
		if w.kind == winOne && slices.Contains(scopeCmds, w.command) {
			return c.args[w.after:], true
		}
		return nil, false
	}
	cases, afterOption := set{}, set{}
	for i := range x.cases {
		c := &x.cases[i]
		if c.unread != "" {
			continue
		}
		args, ok := slice(i, c)
		if !ok {
			continue
		}
		switch flagHit(args, toks) {
		case hitNamed:
			cases[c.reference] = true
		case hitAfterOption:
			afterOption[c.reference] = true
		}
	}
	if len(cases) == 0 {
		at := ""
		if scope != nil {
			at = fmt.Sprintf(" of `%s`", *scope)
		}
		unread := x.unreadNote(func(i int, c *prepared) bool {
			args, ok := slice(i, c)
			return ok && flagHit(args, toks) != hitAbsent
		})
		if unread != "" {
			return uncovered(unread + ": bind a case")
		}
		if len(afterOption) == 0 {
			return uncovered(fmt.Sprintf("no recorded case passes `%s`%s", name, at))
		}
		return uncovered(fmt.Sprintf("`%s`%s appears only right after an option that may take it as a value (%s)", name, at, Cite(afterOption)))
	}
	return Matched("cli-flag", cases)
}

func (x *cliIndex) env(o obligations.Obligation) Verdict {
	candidate := strPtr(`{"args":[],"env":{` + jstr(o.Name) + `:"<value>"}}`)
	cases, empty := set{}, set{}
	for _, c := range x.cases {
		if c.unread != "" {
			continue
		}
		if v, ok := c.env[o.Name]; ok {
			if strings.TrimSpace(v) != "" {
				cases[c.reference] = true
			} else {
				empty[c.reference] = true
			}
		}
	}
	if len(cases) > 0 {
		return Matched("cli-env", cases)
	}
	unread := x.unreadNote(func(_ int, c *prepared) bool {
		v, ok := c.env[o.Name]
		return ok && strings.TrimSpace(v) != ""
	})
	var note string
	switch {
	case unread != "":
		note = unread + ": bind a case"
	case len(empty) == 0:
		note = fmt.Sprintf("no recorded CLI case sets `%s`", o.Name)
	default:
		note = fmt.Sprintf("`%s` set to an empty value in %s", o.Name, Cite(empty))
	}
	return Uncovered(note, candidate)
}

// closedReason: why the registry's commands and flags do not allow explaining a command line
// (a family absent or open, or an unread site); "" when they allow it.
func closedReason(ledger *obligations.Ledger) string {
	for _, family := range []obligations.Family{obligations.Command, obligations.Flag} {
		var f *obligations.FamilyReport
		for i := range ledger.Families {
			if ledger.Families[i].Family == family {
				f = &ledger.Families[i]
				break
			}
		}
		if f == nil {
			return fmt.Sprintf("the ledger has no %s family", family.Label())
		}
		if f.Completeness.IsOpen() {
			return fmt.Sprintf("the %s family is %s", family.Label(), f.Completeness.Label())
		}
		for _, u := range ledger.Unresolved {
			if u.Family == family {
				return fmt.Sprintf("a %s site is not read (`%s`)", family.Label(), u.Site)
			}
		}
	}
	return ""
}

// readCase: is a case read? "" only if the registry explains each of its tokens before `--`;
// otherwise the reason. Written refusal first.
func readCase(commands []command, flags []declared, status RecordedStatus, args []string, w win) string {
	// 0. A case proves nothing if it does not record exit 0.
	switch status.Kind {
	case StatusCode:
		if status.Code != 0 {
			return fmt.Sprintf("it records exit code %d", status.Code)
		}
	case StatusFailed:
		return "it records a failed run"
	case StatusInterrupted:
		return "it records an interrupted run"
	case StatusSkipped:
		return "it is skipped"
	}
	before := beforeSeparator(args)
	// 2. Help and version: the list removes, it never allows.
	for _, a := range before {
		if informational(a) {
			return fmt.Sprintf("`%s` is a help or version spelling", a)
		}
	}
	// 3. Command words, when the registry declares any.
	if len(commands) > 0 {
		if len(before) == 0 {
			return "it has no arguments before `--`"
		}
		if startsWithOption(args) {
			return "it puts an option before the command"
		}
		if w.kind == winNone {
			return fmt.Sprintf("`%s` is not a declared command or alias", args[0])
		}
		missing, undeclared := subcommandProblem(commands, args, w.after)
		parent := strings.Join(args[:w.after], " ")
		if missing {
			return fmt.Sprintf("`%s` is given no subcommand", parent)
		}
		if undeclared != "" {
			return fmt.Sprintf("`%s` is not a declared subcommand of `%s`", undeclared, parent)
		}
	}
	// 1. Options: each one is a spelling declared for the case's scope.
	spellings := map[string]bool{}
	restOptions := map[string]bool{}
	var swallowing *string
	for _, f := range flags {
		inScope := false
		switch {
		case f.scope == nil:
			inScope = true
		case w.kind == winOne:
			inScope = inCommand(&commands[w.command], f.file, *f.scope)
		case w.kind == winMany:
			for _, c := range w.all {
				if inCommand(&commands[c], f.file, *f.scope) {
					inScope = true
				}
			}
		}
		if inScope {
			for _, t := range f.tokens {
				spellings[t] = true
				if f.restOption {
					restOptions[t] = true
				}
			}
			if swallowing == nil {
				swallowing = f.remainder
			}
		}
	}
	for _, a := range before {
		if !strings.HasPrefix(a, "-") || len(a) < 2 {
			continue
		}
		if !spellings[optionName(a)] {
			return fmt.Sprintf("`%s` is not a declared option", a)
		}
	}
	// 5. An option that takes the rest of the line swallows the options written after it.
	for at, a := range before {
		if !restOptions[optionName(a)] {
			continue
		}
		for _, next := range before[at+1:] {
			if strings.HasPrefix(next, "-") && len(next) > 1 {
				return fmt.Sprintf("`%s` takes the rest of the line: `%s` after it may belong to it", before[at], next)
			}
		}
		break
	}
	// 4. A positional that takes the rest of the line swallows the options after a word.
	if swallowing != nil {
		words := 0
		if w.kind != winNone {
			words = w.after
		}
		var rest []string
		if words <= len(before) {
			rest = before[words:]
		}
		if optionAfterPlainWord(rest) {
			return fmt.Sprintf("its command takes the rest of the line (`%s`): an option after a plain word may belong to it", *swallowing)
		}
	}
	return ""
}

// optionAfterPlainWord: does an option token come after a token that is not one?
func optionAfterPlainWord(tokens []string) bool {
	plain := false
	for _, t := range tokens {
		if strings.HasPrefix(t, "-") && len(t) > 1 {
			if plain {
				return true
			}
		} else {
			plain = true
		}
	}
	return false
}

// positionalWord is the word of a positional written `<rest...>`, `[rest]`, `<rest>`.
func positionalWord(name string) string {
	return strings.TrimSuffix(strings.Trim(name, "<>[]"), "...")
}

// namesCommand: does the command's name, or one of its aliases, appear before `--`?
func namesCommand(c *command, args []string) bool {
	before := beforeSeparator(args)
	for _, v := range c.variants {
		if len(v) == 0 {
			continue
		}
		for i := 0; i+len(v) <= len(before); i++ {
			if slices.Equal(before[i:i+len(v)], v) {
				return true
			}
		}
	}
	return false
}

func inCommand(c *command, file, scope string) bool { return c.file == file && c.name == scope }

// informational: a help or version spelling, alone or as `--name=value`?
func informational(arg string) bool {
	return slices.Contains(informationalSpellings, optionName(arg))
}

// subcommandProblem: are the subcommands declared under the first `after` words satisfied by what
// follows? missing: no word follows; undeclared: the word that follows is not one.
func subcommandProblem(commands []command, args []string, after int) (missing bool, undeclared string) {
	prefix := args[:after]
	var subs [][]string
	for _, c := range commands {
		for _, v := range c.variants {
			if len(v) > after && slices.Equal(v[:after], prefix) {
				subs = append(subs, v)
			}
		}
	}
	if len(subs) == 0 {
		return false, ""
	}
	before := beforeSeparator(args)
	if after >= len(before) || strings.HasPrefix(before[after], "-") {
		return true, ""
	}
	next := before[after]
	for _, v := range subs {
		if v[after] == next {
			return false, ""
		}
	}
	return false, next
}

// beforeSeparator is the arguments before `--`.
func beforeSeparator(args []string) []string {
	if i := slices.Index(args, "--"); i >= 0 {
		return args[:i]
	}
	return args
}

// startsWithOption: is the first argument an option, and not a word, `--` or a lone `-`?
func startsWithOption(args []string) bool {
	return len(args) > 0 && strings.HasPrefix(args[0], "-") && len(args[0]) > 1 && args[0] != "--"
}

// winOf is the command named by the first words of `args`, read from `args[0]`.
func winOf(commands []command, args []string) win {
	if len(args) == 0 || startsWithOption(args) {
		return win{kind: winNone}
	}
	type found struct{ i, n int }
	var all []found
	for i, c := range commands {
		best := -1
		for _, words := range c.variants {
			if len(args) >= len(words) && slices.Equal(args[:len(words)], words) && len(words) > best {
				best = len(words)
			}
		}
		if best >= 0 {
			all = append(all, found{i, best})
		}
	}
	if len(all) == 0 {
		return win{kind: winNone}
	}
	longest := 0
	for _, f := range all {
		longest = max(longest, f.n)
	}
	var winners []int
	for _, f := range all {
		if f.n == longest {
			winners = append(winners, f.i)
		}
	}
	if len(winners) == 1 {
		return win{kind: winOne, command: winners[0], after: longest}
	}
	return win{kind: winMany, all: winners, after: longest}
}

// scopeCommands is the commands of the same file that carry the name `scope`.
func scopeCommands(commands []command, o obligations.Obligation, scope string) []int {
	file := FileOf(o)
	var out []int
	for i, c := range commands {
		if c.file == file && c.name == scope {
			out = append(out, i)
		}
	}
	return out
}

// flagHit: is one of the spellings passed, alone or as `--name=value`, before `--`, and not
// right after an option that could take it as a value?
func flagHit(args, toks []string) hit {
	args = beforeSeparator(args)
	afterOption := false
	for i, a := range args {
		named := false
		for _, t := range toks {
			if a == t || (strings.HasPrefix(t, "--") && strings.HasPrefix(a, t) && strings.HasPrefix(a[len(t):], "=")) {
				named = true
				break
			}
		}
		if !named {
			continue
		}
		free := i == 0
		if !free {
			b := args[i-1]
			free = !strings.HasPrefix(b, "-") || (strings.HasPrefix(b, "--") && strings.Contains(b, "="))
		}
		if free {
			return hitNamed
		}
		afterOption = true
	}
	if afterOption {
		return hitAfterOption
	}
	return hitAbsent
}

// variants is the ways to write a command: its name, and each alias in place of its last word.
func variants(o obligations.Obligation) [][]string {
	words := strings.Fields(o.Name)
	out := [][]string{words}
	for _, alias := range aliases(o) {
		v := slices.Clone(words)
		if len(v) > 0 {
			v = v[:len(v)-1]
		}
		v = append(v, strings.Fields(alias)...)
		if len(v) == 0 {
			continue
		}
		if !slices.ContainsFunc(out, func(x []string) bool { return slices.Equal(x, v) }) {
			out = append(out, v)
		}
	}
	return out
}

// aliases is the aliases a command's detail declares: `alias s, t` (TS) or `aliases: a, b`.
func aliases(o obligations.Obligation) []string {
	var out []string
	detail := ""
	if o.Detail != nil {
		detail = *o.Detail
	}
	for _, segment := range strings.Split(detail, "; ") {
		segment = strings.TrimSpace(segment)
		list, ok := strings.CutPrefix(segment, "aliases: ")
		if !ok {
			list, ok = strings.CutPrefix(segment, "alias ")
		}
		if !ok {
			continue
		}
		for _, a := range strings.Split(list, ",") {
			if a = strings.TrimSpace(a); a != "" {
				out = append(out, a)
			}
		}
	}
	return out
}

// scopeAndName is the scope command and the name of a flag, read from its id
// (`flag:<file>#<command>/<name>` or `flag:<file>#<name>`, suffix `~N` dropped).
func scopeAndName(o obligations.Obligation) (*string, string) {
	file := FileOf(o)
	rest, ok := strings.CutPrefix(o.ID, "flag:"+file+"#")
	if !ok {
		rest = o.Name
	}
	if i := strings.LastIndexByte(rest, '~'); i >= 0 {
		n := rest[i+1:]
		if n != "" && strings.Trim(n, "0123456789") == "" {
			rest = rest[:i]
		}
	}
	if i := strings.LastIndexByte(rest, '/'); i >= 0 {
		s := rest[:i]
		return &s, rest[i+1:]
	}
	return nil, rest
}

// tokens is the words of the form `-x` in the name and detail of a flag: its spellings.
func tokens(o obligations.Obligation) []string {
	var out []string
	detail := ""
	if o.Detail != nil {
		detail = *o.Detail
	}
	parts := append([]string{o.Name}, strings.FieldsFunc(detail, func(c rune) bool {
		return unicode.IsSpace(c) || c == ',' || c == ';'
	})...)
	for _, t := range parts {
		if len(t) > 1 && strings.HasPrefix(t, "-") && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// valueMarker is the value marker of a flag: `<n>` or `[x]` (commander), `(number)` (yargs).
// Only the candidate line uses it.
func valueMarker(o obligations.Obligation) string {
	if o.Detail == nil {
		return ""
	}
	for _, t := range strings.Fields(*o.Detail) {
		inner, ok := "", false
		switch {
		case strings.HasPrefix(t, "<") && strings.HasSuffix(t, ">") && len(t) >= 2:
			inner, ok = t[1:len(t)-1], true
		case strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && len(t) >= 2:
			inner, ok = t[1:len(t)-1], true
		case strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") && len(t) >= 2:
			inner = t[1 : len(t)-1]
			ok = inner != "boolean" && inner != "count"
		}
		if ok && inner != "" {
			return inner
		}
	}
	return ""
}

func commandCandidate(o obligations.Obligation) string {
	args := strings.Fields(o.Name)
	detail := ""
	if o.Detail != nil {
		detail = *o.Detail
	}
	for _, segment := range strings.Split(detail, "; ") {
		if strings.HasPrefix(segment, "<") || strings.HasPrefix(segment, "[") {
			args = append(args, strings.Fields(segment)...)
		}
	}
	return `{"args":` + jlist(args) + `}`
}

func flagCandidate(o obligations.Obligation) string {
	scope, name := scopeAndName(o)
	var args []string
	if scope != nil {
		args = strings.Fields(*scope)
	}
	args = append(args, name)
	if m := valueMarker(o); m != "" {
		args = append(args, "<"+m+">")
	}
	return `{"args":` + jlist(args) + `}`
}
