package explore

import (
	"fmt"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/recording"
)

// machine is the graph as a state machine: the state each call reaches from each state, and each
// call's answer there as `diff` compares it.
type machine struct {
	next      [][]int // unset when nobody looked
	answer    [][]*seen
	tolerance float64
}

type seen struct {
	text  string
	value jsonv.Value
}

func machineOf(g *Graph) *machine {
	n := len(g.Domain.Calls)
	m := &machine{next: make([][]int, len(g.States)), answer: make([][]*seen, len(g.States)), tolerance: g.Compare.FloatTolerance}
	for i := range g.States {
		m.next[i] = make([]int, n)
		for c := range m.next[i] {
			m.next[i][c] = unset
		}
	}
	for _, t := range g.Transitions {
		if t.To != nil {
			m.next[t.From][t.Call] = *t.To
		}
	}
	for i, s := range g.States {
		m.answer[i] = make([]*seen, n)
		for c := range n {
			if s.Failed != nil || c >= len(s.recorded) || !s.recorded[c] || c >= len(s.Answers) {
				continue
			}
			v := g.Compare.answer(s.Answers[c])
			m.answer[i][c] = &seen{text: v.String(), value: v}
		}
	}
	return m
}

func (m *machine) differ(a, b, c int) bool {
	p, q := m.answer[a][c], m.answer[b][c]
	if p == nil || q == nil || p.text == q.text {
		return false
	}
	return m.tolerance == 0 || !mismatch.Same(p.value, q.value, mismatch.Options{FloatTolerance: m.tolerance})
}

func (m *machine) separates(a, b int, calls []int) bool {
	x, y := a, b
	for _, c := range calls {
		if x == y {
			return false
		}
		if m.differ(x, y, c) {
			return true
		}
		p, q := m.next[x][c], m.next[y][c]
		if p == unset || q == unset {
			return false
		}
		x, y = p, q
	}
	return false
}

// separations holds, for each pair of states, the first call of the shortest sequence that tells
// them apart, found breadth first over pairs backwards from the pairs one call tells apart.
type separations struct {
	m     *machine
	size  int
	first []int
}

func separationsOf(m *machine) *separations {
	size := len(m.next)
	calls := 0
	if size > 0 {
		calls = len(m.next[0])
	}
	first := make([]int, size*size)
	for i := range first {
		first[i] = unset
	}
	before := make([][][]int, size)
	for s := range before {
		before[s] = make([][]int, calls)
	}
	for s, row := range m.next {
		for c, to := range row {
			if to != unset {
				before[to][c] = append(before[to][c], s)
			}
		}
	}
	var queue [][2]int
	for a := range size {
		for b := a + 1; b < size; b++ {
			for c := range calls {
				if m.differ(a, b, c) {
					first[a*size+b] = c
					queue = append(queue, [2]int{a, b})
					break
				}
			}
		}
	}
	for len(queue) > 0 {
		a, b := queue[0][0], queue[0][1]
		queue = queue[1:]
		for c := range calls {
			for _, x := range before[a][c] {
				for _, y := range before[b][c] {
					lo, hi := min(x, y), max(x, y)
					if lo != hi && first[lo*size+hi] == unset {
						first[lo*size+hi] = c
						queue = append(queue, [2]int{lo, hi})
					}
				}
			}
		}
	}
	return &separations{m: m, size: size, first: first}
}

func (s *separations) known(a, b int) bool {
	return a != b && s.first[min(a, b)*s.size+max(a, b)] != unset
}

// calls is the shortest call sequence that tells a from b, nil when none does.
func (s *separations) calls(a, b int) []int {
	x, y := a, b
	var calls []int
	for len(calls) < s.size*s.size {
		if !s.known(x, y) {
			return nil
		}
		c := s.first[min(x, y)*s.size+max(x, y)]
		calls = append(calls, c)
		if s.m.differ(x, y, c) {
			return calls
		}
		p, q := s.m.next[x][c], s.m.next[y][c]
		if p == unset || q == unset {
			return nil
		}
		x, y = p, q
	}
	return nil
}

// identify is a few call sequences that between them tell target from every other live state
// some sequence tells it from: the shortest first, each kept only when the ones before it miss a
// state it tells apart.
func (s *separations) identify(target int, live []int) [][]int {
	type other struct {
		calls []int
		state int
	}
	var others []other
	for _, u := range live {
		if u == target {
			continue
		}
		if calls := s.calls(target, u); calls != nil {
			others = append(others, other{calls, u})
		}
	}
	sort.SliceStable(others, func(i, j int) bool {
		if len(others[i].calls) != len(others[j].calls) {
			return len(others[i].calls) < len(others[j].calls)
		}
		return others[i].state < others[j].state
	})
	told := make([]bool, len(others))
	var set [][]int
	for i := range others {
		if told[i] {
			continue
		}
		for j := i; j < len(others); j++ {
			if !told[j] && s.m.separates(target, others[j].state, others[i].calls) {
				told[j] = true
			}
		}
		set = append(set, others[i].calls)
	}
	return set
}

func runLess(a, b run) bool {
	if a.ctor != b.ctor {
		return a.ctor < b.ctor
	}
	for i := 0; i < len(a.path) && i < len(b.path); i++ {
		if a.path[i] != b.path[i] {
			return a.path[i] < b.path[i]
		}
	}
	return len(a.path) < len(b.path)
}

func startsWith(path, prefix []int) bool {
	if len(prefix) > len(path) {
		return false
	}
	for i := range prefix {
		if path[i] != prefix[i] {
			return false
		}
	}
	return true
}

// withoutPrefixes sorts the runs and leaves out each that is the start of another: the longer one
// checks every answer of the shorter.
func withoutPrefixes(runs []run) []run {
	sort.SliceStable(runs, func(i, j int) bool { return runLess(runs[i], runs[j]) })
	var unique []run
	for i, r := range runs {
		if i > 0 && !runLess(runs[i-1], r) && !runLess(r, runs[i-1]) {
			continue
		}
		unique = append(unique, r)
	}
	var out []run
	for i, r := range unique {
		if i+1 < len(unique) && unique[i+1].ctor == r.ctor && startsWith(unique[i+1].path, r.path) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (g *Graph) getPlan() *plan {
	if g.plan == nil {
		g.plan = g.planWithin(MaxScenarios)
	}
	return g.plan
}

func (g *Graph) planWithin(limit int) *plan {
	n := len(g.Domain.Calls)
	var runs []run
	for _, s := range g.States {
		if s.Failed != nil || n == 0 {
			runs = append(runs, run{s.Ctor, append([]int{}, s.Path...)})
		}
	}
	after := func(t Transition) run {
		s := g.States[t.From]
		return run{s.Ctor, append(append([]int{}, s.Path...), t.Call)}
	}
	p := &plan{}
	taken := min(len(g.Transitions), max(limit-len(runs), 0))
	if taken < len(g.Transitions) {
		p.capped = true
		p.untaken = len(g.Transitions) - taken
	}
	for _, t := range g.Transitions[:taken] {
		runs = append(runs, after(t))
	}
	if n == 0 || len(g.Transitions) == 0 || len(g.States) > CheckedStates {
		if len(g.States) > CheckedStates {
			p.capped = true
		}
		p.runs = withoutPrefixes(runs)
		return p
	}
	m := machineOf(g)
	seps := separationsOf(m)
	var live []int
	for _, s := range g.States {
		if s.Failed == nil {
			live = append(live, s.ID)
		}
	}
	for i, a := range live {
		for _, b := range live[i+1:] {
			if !seps.known(a, b) {
				p.alike++
			}
		}
	}
	type target struct {
		transition bool
		run        run
		state      int
	}
	var targets []target
	for _, s := range g.States {
		if s.Failed == nil && len(s.Path) == 0 {
			targets = append(targets, target{false, run{s.Ctor, []int{}}, s.ID})
		}
	}
	for _, t := range g.Transitions {
		if t.To != nil {
			targets = append(targets, target{true, after(t), *t.To})
		}
	}
	budget := max(limit-len(runs), 0)
	added := 0
	sets := map[int][][]int{}
	for _, t := range targets {
		set, ok := sets[t.state]
		if !ok {
			set = seps.identify(t.state, live)
			sets[t.state] = set
		}
		if added+len(set) > budget {
			p.capped = true
			break
		}
		added += len(set)
		for _, calls := range set {
			runs = append(runs, run{t.run.ctor, append(append([]int{}, t.run.path...), calls...)})
		}
		if t.transition && len(set) > 0 {
			p.checked++
		}
	}
	p.runs = withoutPrefixes(runs)
	return p
}

// Scenarios are the runs `record` adds for the class: every transition, followed by the calls
// that tell the state it reaches from the others.
func (g *Graph) Scenarios() []recording.Input {
	p := g.getPlan()
	out := make([]recording.Input, len(p.runs))
	for i, r := range p.runs {
		out[i] = g.Domain.Scenario(g.Class, r.ctor, r.path, nil)
	}
	return out
}

// Summary is the class's line as data.
func (g *Graph) Summary() Summary {
	p := g.getPlan()
	return Summary{Class: g.Class, States: len(g.States), Transitions: len(g.Transitions), Scenarios: len(p.runs),
		Deepest: g.Deepest, Calls: len(g.Domain.Calls), Checked: p.checked, Capped: p.capped, StoppedBy: g.StoppedBy,
		Unrecorded: g.Unrecorded, Alike: p.alike, Untaken: p.untaken, Bounds: g.Bounds}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// SummaryLine is what `record` prints for a class:
// `Lru: 37 states, 370 transitions, reached by up to 2 calls; 1143 scenarios take every
// transition and check the state each one reaches`.
func SummaryLine(s Summary) string {
	return summaryLineWith(s, "--explore-states", "--explore-depth")
}

// ExploreSummaryLine formats a summary using `explore`'s own flag names (`--states`, `--depth`).
func ExploreSummaryLine(s Summary) string {
	return summaryLineWith(s, "--states", "--depth")
}

func summaryLineWith(s Summary, statesFlag, depthFlag string) string {
	var b strings.Builder
	takes := ""
	if s.Scenarios == 1 {
		takes = "s"
	}
	fmt.Fprintf(&b, "%s: %d state%s, %d transition%s, reached by up to %d call%s; %d scenario%s take%s ",
		s.Class, s.States, plural(s.States), s.Transitions, plural(s.Transitions), s.Deepest, plural(s.Deepest),
		s.Scenarios, plural(s.Scenarios), takes)
	if s.Untaken > 0 {
		fmt.Fprintf(&b, "%d of them", s.Transitions-s.Untaken)
	} else {
		b.WriteString("every transition")
	}
	if s.Transitions > 0 && s.Checked == s.Transitions {
		b.WriteString(" and check the state each one reaches")
	} else if s.Checked > 0 {
		fmt.Fprintf(&b, " and check the state %d of them reach", s.Checked)
	}
	if s.Alike > 0 {
		fmt.Fprintf(&b, "; %d pair%s of states no call tells apart", s.Alike, plural(s.Alike))
	}
	for _, bound := range s.StoppedBy {
		switch bound {
		case BoundStates:
			fmt.Fprintf(&b, "; stopped at %d states (`%s`): more states exist", s.Bounds.States, statesFlag)
		case BoundDepth:
			fmt.Fprintf(&b, "; stopped at %d calls (`%s`): deeper states were not looked for", s.Bounds.Depth, depthFlag)
		case BoundRuns:
			fmt.Fprintf(&b, "; stopped after %d runs of the original", MaxRuns)
		}
	}
	if s.Untaken > 0 {
		fmt.Fprintf(&b, "; recording the other %d would pass %d scenarios", s.Untaken, MaxScenarios)
	}
	if s.Capped && s.States > CheckedStates {
		fmt.Fprintf(&b, "; the states transitions reach are checked up to %d states only", CheckedStates)
	} else if s.Capped && s.Untaken == 0 {
		fmt.Fprintf(&b, "; checking the state more transitions reach would pass %d scenarios", MaxScenarios)
	}
	if s.Unrecorded > 0 {
		fmt.Fprintf(&b, "; %d transition%s could not be recorded", s.Unrecorded, plural(s.Unrecorded))
	}
	if s.Missing > 0 {
		verb := "are"
		if s.Missing == 1 {
			verb = "is"
		}
		fmt.Fprintf(&b, "; %d of the scenarios %s not in the recording (left out or timed out), so not every transition above is checked", s.Missing, verb)
	}
	return b.String()
}

func shorten(text string) string {
	r := []rune(text)
	if len(r) <= shownFields {
		return text
	}
	return string(r[:shownFields]) + "..."
}

func argText(v jsonv.Value, python bool) string {
	if v.Kind() == jsonv.Object && len(v.Members()) == 1 {
		if _, ok := v.Get("$undefined"); ok {
			if python {
				return "None"
			}
			return "undefined"
		}
		if n, ok := v.Get("$num"); ok && n.Kind() == jsonv.String {
			return n.Str()
		}
		if f, ok := v.Get("$float"); ok && f.Kind() == jsonv.String && python {
			return f.Str()
		}
	}
	if python {
		return pyValueText(v)
	}
	return v.String()
}

func pyValueText(v jsonv.Value) string {
	switch v.Kind() {
	case jsonv.Null:
		return "None"
	case jsonv.Bool:
		if v.Bool() {
			return "True"
		}
		return "False"
	case jsonv.Array:
		items := v.Items()
		parts := make([]string, len(items))
		for i, it := range items {
			parts[i] = argText(it, true)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case jsonv.Object:
		members := v.Members()
		parts := make([]string, len(members))
		for i, m := range members {
			parts[i] = jsonv.StringValue(m.Key).String() + ": " + argText(m.Value, true)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return v.String()
}

func argsText(args []jsonv.Value, python bool) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = argText(a, python)
	}
	return strings.Join(parts, ", ")
}

// CallText is a call as `explore` shows it: `get("a")`.
func (g *Graph) CallText(call int) string {
	c := g.Domain.Calls[call]
	return fmt.Sprintf("%s(%s)", c.Method, argsText(c.Args, g.Compare.Python))
}

// PathText is the shortest call sequence to a state: `new Lru(2).set("a", 1)` for JS/TS or
// `Toggle(False).name(None)` for Python.
func (g *Graph) PathText(s State) string {
	var b strings.Builder
	if g.Compare.Python {
		fmt.Fprintf(&b, "%s(%s)", g.Class, argsText(g.Domain.Ctors[s.Ctor], true))
	} else {
		fmt.Fprintf(&b, "new %s(%s)", g.Class, argsText(g.Domain.Ctors[s.Ctor], false))
	}
	for _, c := range s.Path {
		b.WriteByte('.')
		b.WriteString(g.CallText(c))
	}
	return b.String()
}

// Dot is the state graph for Graphviz: a node per state, labelled by its shortest call sequence
// and its fields (the start states filled), one edge per pair of states with every call that
// takes it, and a `?` node for a transition nobody looked behind.
func (g *Graph) Dot() string {
	esc := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) }
	var b strings.Builder
	fmt.Fprintf(&b, "digraph \"%s\" {\n", esc(g.Class))
	for _, s := range g.States {
		label := fmt.Sprintf(`S%d\n%s`, s.ID, esc(g.PathText(s)))
		if s.Fields != nil {
			label += `\n` + esc(shorten(s.Fields.String()))
		}
		style := ""
		if len(s.Path) == 0 {
			style = ",style=filled"
		}
		fmt.Fprintf(&b, "  S%d [label=\"%s\"%s];\n", s.ID, label, style)
	}
	type edge struct {
		from   int
		target string
		labels []string
	}
	var edges []edge
	pairs := map[[2]int]int{}
	for _, t := range g.Transitions {
		label := esc(g.CallText(t.Call))
		if t.To != nil {
			key := [2]int{t.From, *t.To}
			if i, ok := pairs[key]; ok {
				edges[i].labels = append(edges[i].labels, label)
				continue
			}
			pairs[key] = len(edges)
			edges = append(edges, edge{t.From, fmt.Sprintf("S%d", *t.To), []string{label}})
			continue
		}
		target := fmt.Sprintf(`"S%d?%d"`, t.From, t.Call)
		fmt.Fprintf(&b, "  %s [label=\"?\",shape=plaintext];\n", target)
		edges = append(edges, edge{t.From, target, []string{label}})
	}
	for _, e := range edges {
		fmt.Fprintf(&b, "  S%d -> %s [label=\"%s\"];\n", e.from, e.target, strings.Join(e.labels, `\n`))
	}
	b.WriteString("}\n")
	return b.String()
}

// Coverage is one row per method: the transitions it has and the new states it found.
type Coverage struct {
	Method      string `json:"method"`
	Calls       int    `json:"calls"`
	Transitions int    `json:"transitions"`
	Found       int    `json:"found"`
}

// Coverage is the transitions and new states of each method.
func (g *Graph) Coverage() []Coverage {
	var rows []Coverage
	row := func(method string) int {
		for i := range rows {
			if rows[i].Method == method {
				return i
			}
		}
		rows = append(rows, Coverage{Method: method})
		return len(rows) - 1
	}
	for _, c := range g.Domain.Calls {
		rows[row(c.Method)].Calls++
	}
	for _, t := range g.Transitions {
		rows[row(g.Domain.Calls[t.Call].Method)].Transitions++
	}
	for _, s := range g.States {
		if len(s.Path) > 0 {
			rows[row(g.Domain.Calls[s.Path[len(s.Path)-1]].Method)].Found++
		}
	}
	return rows
}

// Stuck are the states where every call throws.
func (g *Graph) Stuck() []int {
	out := []int{}
	for _, s := range g.States {
		if s.Failed != nil || len(s.Answers) == 0 {
			continue
		}
		all := true
		for _, a := range s.Answers {
			_, isErr := a.Get("error")
			all = all && isErr
		}
		if all {
			out = append(out, s.ID)
		}
	}
	return out
}

// Alike is the number of pairs of states no call sequence tried tells apart.
func (g *Graph) Alike() int { return g.getPlan().alike }

// Report is what `explore` prints for a class.
func (g *Graph) Report() string {
	var b strings.Builder
	b.WriteString(ExploreSummaryLine(g.Summary()) + "\n")
	var methods []string
	for _, r := range g.Coverage() {
		methods = append(methods, fmt.Sprintf("%s x%d", r.Method, r.Calls))
	}
	var ctors []string
	for _, c := range g.Domain.Ctors {
		ctors = append(ctors, "("+argsText(c, g.Compare.Python)+")")
	}
	fmt.Fprintf(&b, "  calls tried from every state: %d (%s); constructors: %s\n", len(g.Domain.Calls), strings.Join(methods, ", "), strings.Join(ctors, " "))
	b.WriteString("  coverage (transitions, new states found):\n")
	for _, r := range g.Coverage() {
		fmt.Fprintf(&b, "    %-20s %6d %6d\n", r.Method, r.Transitions, r.Found)
	}
	b.WriteString("  states, each by its shortest call sequence:\n")
	for _, s := range g.States {
		line := fmt.Sprintf("    S%-4d %s", s.ID, g.PathText(s))
		if s.Failed != nil {
			line += "  -> throws " + shorten(s.Failed.String())
		} else if s.Fields != nil {
			line += "  " + shorten(s.Fields.String())
		}
		b.WriteString(line + "\n")
	}
	if alike := g.Alike(); alike > 0 {
		pairs := "pairs"
		if alike == 1 {
			pairs = "pair"
		}
		fmt.Fprintf(&b, "  %d %s of states no call sequence tried here tells apart as `diff` compares answers (fields no call shows, or error messages, key order or float digits `diff` does not compare); list such fields under \"ignore\" in %s to merge them\n", alike, pairs, SettingsFile)
	}
	if stuck := g.Stuck(); len(stuck) > 0 {
		var names []string
		for _, s := range stuck {
			names = append(names, fmt.Sprintf("S%d", s))
		}
		fmt.Fprintf(&b, "  every call throws in: %s\n", strings.Join(names, ", "))
	}
	return b.String()
}

// scenarioKey is a scenario's identity: its class, constructor arguments and calls, numbers by
// value and keys sorted, as `fuzz` tells cases apart.
func scenarioKey(class string, ctor, calls []jsonv.Value) string {
	return jsonv.ArrayValue(jsonv.StringValue(class), sorted(exact(jsonv.ArrayValue(ctor...))), sorted(exact(jsonv.ArrayValue(calls...)))).String()
}

// ScenarioKey is the identity of a recorded scenario line.
func ScenarioKey(c core.Case) string { return scenarioKey(c.Class, c.Ctor, c.Calls) }

// RecordedSummaries are the graphs' summaries with the scenarios the recording does not hold
// counted as Missing (left out or timed out).
func RecordedSummaries(graphs []*Graph, recorded []core.Case) []Summary {
	held := map[string]bool{}
	for _, c := range recorded {
		if c.IsScenario() {
			held[ScenarioKey(c)] = true
		}
	}
	out := make([]Summary, 0, len(graphs))
	for _, g := range graphs {
		s := g.Summary()
		for _, in := range g.Scenarios() {
			if !held[scenarioKey(in.Class, in.Ctor, in.Calls)] {
				s.Missing++
			}
		}
		out = append(out, s)
	}
	return out
}
