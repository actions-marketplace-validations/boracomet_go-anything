package profile

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// bridgeCommand is the command that ports a unit, as the advice writes it.
func bridgeCommand(root, unit string) string {
	return fmt.Sprintf("%s bridge %s %s", core.Name, shellQuote(root), shellQuote(unit))
}

// hotFunction judges one hot function: where it lives, whether it can cross the bridge, and what
// to do about it.
func hotFunction(root string, l core.Lang, k key, a *acc, totalMs float64, unit *unitRef, export *exportInfo) Hot {
	var callers []Caller
	for ck, c := range a.callers {
		cl := Caller{Name: ck.name, File: ck.file, Line: ck.line, Ms: Float(c.ms)}
		if c.hasCalls {
			n := c.calls
			cl.Calls = &n
		}
		callers = append(callers, cl)
	}
	sort.SliceStable(callers, func(i, j int) bool {
		if callers[i].Ms != callers[j].Ms {
			return callers[i].Ms > callers[j].Ms
		}
		x, y := callers[i], callers[j]
		if x.File != y.File {
			return x.File < y.File
		}
		if x.Line != y.Line {
			return x.Line < y.Line
		}
		return x.Name < y.Name
	})
	if len(callers) > 5 {
		callers = callers[:5]
	}
	if callers == nil {
		callers = []Caller{}
	}
	var calls *uint64
	var nsPerCall *float64
	if a.hasCalls {
		n := a.calls
		calls = &n
		if n > 0 {
			ns := a.totalMs * 1e6 / float64(n)
			nsPerCall = &ns
		}
	}
	totalPct := 100 * a.totalMs / totalMs
	var top *Caller
	if len(callers) > 0 {
		top = &callers[0]
	}
	smallPerCall := (nsPerCall != nil && *nsPerCall < 20_000) ||
		(!a.hasCalls && top != nil && float64(top.Ms) >= 0.5*a.totalMs)
	params := []string{}
	var jsOnly *string
	if export != nil {
		params = append(params, export.params...)
		if export.kept != "" {
			r := export.kept
			jsOnly = &r
		}
	}
	blockedPct := 0.0
	if a.totalMs > 0 {
		blockedPct = min(100*a.blockedMs/a.totalMs, 100)
	}
	// `go` passes over a function that mostly waits, on a child process or on anything else that
	// blocks: the same work in Go still waits.
	var childPct *float64
	if a.totalMs > 0 && (a.waitsMs+a.blockedMs)/a.totalMs >= 0.01 {
		p := min(100*(a.waitsMs+a.blockedMs)/a.totalMs, 100)
		childPct = &p
	}
	handedOff := a.handsOff && a.selfMs < 0.5*a.totalMs
	var batchSpec *string
	langName := l.DisplayName()

	portIt := func(u string) string {
		bridge := bridgeCommand(root, u)
		// A run of 31 ms, or a function under 5% of the run, is noise: the shares of a run this
		// short move by tens of points between runs.
		if totalMs < MinRunMs || totalPct < MinSharePct {
			return fmt.Sprintf("Too little to call hot: %.0f%% of a %.0f ms run. Profile a longer workload (loop it, "+
				"or give it a bigger input) before porting `%s`; if it still stands out, `%s`.",
				totalPct, totalMs, k.name, bridge)
		}
		return fmt.Sprintf("Hot and exported by `%s`: port it (`%s`), then check `%s bench`.", u, bridge, core.Name)
	}

	var advice string
	switch {
	case blockedPct >= 50:
		advice = fmt.Sprintf("Hot, but %.0f%% of its time is spent waiting (a sleep, a blocked read, a lock, a "+
			"queue or a thread): porting will not shorten a wait. Look at what it waits for.", blockedPct)
	case childPct != nil && *childPct >= 50:
		advice = fmt.Sprintf("Hot, but %.0f%% of its time waits on child processes. %s", *childPct, ChildAdvice)
	case handedOff:
		advice = "Hot, but most of its time is spent handing work to threads or a pool, and what runs there is not in " +
			"this profile: profile the workers (a run of the function they call), or port what they call."
	case isTopLevel(k.name, k.line):
		advice = "The file's top level: nothing calls it and there is nothing to port. See the functions it calls."
	case unit != nil && unit.portable && export != nil && jsOnly != nil:
		advice = fmt.Sprintf("Hot, but `bridge` keeps `%s` in %s: %s.", k.name, langName, *jsOnly)
	case unit != nil && unit.portable && export != nil && smallPerCall && top != nil:
		batch := batchParam(root, key{top.File, top.Name, top.Line}, k.name, params)
		if batch != "" {
			spec := k.name + ":" + batch
			batchSpec = &spec
		}
		callsText := ""
		if a.hasCalls {
			callsText = fmt.Sprintf(", %d calls", a.calls)
		}
		// A file's top level is not a function anyone could port with it.
		portableCaller := !isTopLevel(top.Name, top.Line)
		switch {
		case batch != "":
			better := ""
			if portableCaller {
				better = fmt.Sprintf(" Better still, port `%s` with it.", top.Name)
			}
			advice = fmt.Sprintf("Called in a loop by `%s` (%s:%d%s): a call per item would cost more than the work. "+
				"Batch it, keeping the items in Go and spreading the work over all cores with a goroutine pool: "+
				"`%s --batch %s:%s`, then prepare the items once in a `%sIndex` in port/port.go.%s %s",
				top.Name, top.File, top.Line, callsText, bridgeCommand(root, unit.id), k.name, batch,
				pascal(k.name), better, batchNote)
		case portableCaller:
			advice = fmt.Sprintf("Mostly called by `%s` (%s:%d%s): port `%s` together with `%s`, so one call into Go "+
				"does the whole loop.", top.Name, top.File, top.Line, callsText, top.Name, k.name)
		default:
			advice = portIt(unit.id)
		}
	case unit != nil && unit.portable && export != nil:
		advice = portIt(unit.id)
	case unit != nil && unit.portable:
		advice = fmt.Sprintf("Hot inside `%s`: port the exported function that calls it, with it.", unit.id)
	case unit != nil:
		advice = fmt.Sprintf("Hot, but `%s` must stay in the source language (see `%s analyze`).", unit.id, core.Name)
	default:
		advice = "Hot, outside the analyzed units."
	}
	h := Hot{
		Name:     k.name,
		File:     k.file,
		Line:     k.line,
		Exported: export != nil,
		SelfMs:   Float(a.selfMs),
		TotalMs:  Float(a.totalMs),
		TotalPct: Float(totalPct),
		Calls:    calls,
		Callers:  callers,
		Advice:   advice,
		Portable: unit != nil && unit.portable,
		JSOnly:   jsOnly,
		Params:   params,
		Batch:    batchSpec,
	}
	if unit != nil {
		id := unit.id
		h.Unit = &id
	}
	if nsPerCall != nil {
		ns := Float(*nsPerCall)
		h.NsPerCall = &ns
	}
	if childPct != nil {
		p := Float(*childPct)
		h.ChildPct = &p
	}
	return h
}

// batchParam is the argument a caller passes per loop item: an arrow or for-of variable among
// `callee`'s call arguments in the caller's source. Empty when the source does not show one.
func batchParam(root string, caller key, callee string, params []string) string {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(caller.file)))
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	start := max(caller.line-1, 0)
	if start > len(lines) {
		return ""
	}
	body := strings.Join(lines[start:min(start+80, len(lines))], "\n")
	var loopVars []string
	isNameChar := func(c byte) bool {
		return c == '_' || c == '$' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
	}
	for from := 0; ; {
		i := strings.Index(body[from:], "=>")
		if i < 0 {
			break
		}
		i += from
		from = i + 2
		before := strings.TrimRight(strings.TrimRight(body[:i], " \t\r\n"), ")")
		j := len(before)
		for j > 0 && isNameChar(before[j-1]) {
			j--
		}
		if name := before[j:]; name != "" {
			loopVars = append(loopVars, name)
		}
	}
	for _, word := range []string{"const ", "let ", "var ", "for "} {
		for from := 0; ; {
			i := strings.Index(body[from:], word)
			if i < 0 {
				break
			}
			i += from
			from = i + len(word)
			rest := body[i+len(word):]
			n := 0
			for n < len(rest) && (rest[n] == '_' || (rest[n] >= '0' && rest[n] <= '9') ||
				(rest[n] >= 'a' && rest[n] <= 'z') || (rest[n] >= 'A' && rest[n] <= 'Z') || rest[n] >= 0x80) {
				n++
			}
			after := strings.TrimLeft(rest[n:], " \t\r\n")
			if strings.HasPrefix(after, "of ") || strings.HasPrefix(after, "in ") {
				loopVars = append(loopVars, rest[:n])
			}
		}
	}
	more, indexVars := loopVariables(body)
	loopVars = append(loopVars, more...)
	call := strings.Index(body, callee+"(")
	if call < 0 {
		return ""
	}
	argsText := body[call+len(callee)+1:]
	depth := 0
	args := []string{""}
scan:
	for _, c := range argsText {
		switch c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				break scan
			}
			depth--
		case ',':
			if depth == 0 {
				args = append(args, "")
				continue
			}
		}
		args[len(args)-1] += string(c)
	}
	has := func(list []string, s string) bool {
		for _, v := range list {
			if v == s {
				return true
			}
		}
		return false
	}
	// The item itself (`t`), or the item at the loop index (`texts[i]`).
	perItem := func(a string) bool {
		a = strings.TrimSpace(a)
		if has(loopVars, a) {
			return true
		}
		if inner, ok := strings.CutSuffix(a, "]"); ok {
			if list, idx, ok := strings.Cut(inner, "["); ok {
				return list != "" && has(indexVars, strings.TrimSpace(idx))
			}
		}
		return false
	}
	// In nested loops the innermost one runs over the items: its variable is declared last.
	declaredAt := func(a string) int {
		a = strings.TrimSpace(a)
		v := a
		if inner, ok := strings.CutSuffix(a, "]"); ok {
			if _, idx, ok := strings.Cut(inner, "["); ok {
				v = strings.TrimSpace(idx)
			}
		}
		re, err := regexp.Compile(`\b` + regexp.QuoteMeta(v) + `\b`)
		if err != nil {
			return 0
		}
		if loc := re.FindStringIndex(body); loc != nil {
			return loc[0]
		}
		return 0
	}
	position, best := -1, -1
	for i, a := range args {
		if !perItem(a) {
			continue
		}
		if at := declaredAt(a); at >= best {
			position, best = i, at
		}
	}
	if position < 0 || position >= len(params) {
		return ""
	}
	return params[position]
}

// loopVariables finds the loop variables in source: (items, indexes). Items: `for _, t := range`,
// `for (String t : texts)`, `|t|`; indexes: `for i := range`, `for (int i = 0;` (which a JS
// `for (let i = 0; ...)` shares).
func loopVariables(body string) (items, indexes []string) {
	ident := func(s string) string {
		n := 0
		for n < len(s) && (s[n] == '_' || (s[n] >= '0' && s[n] <= '9') || (s[n] >= 'a' && s[n] <= 'z') ||
			(s[n] >= 'A' && s[n] <= 'Z') || s[n] >= 0x80) {
			n++
		}
		return s[:n]
	}
	lastIdent := func(s string) string {
		s = strings.TrimRight(s, " \t\r\n")
		j := len(s)
		for j > 0 && (s[j-1] == '_' || (s[j-1] >= '0' && s[j-1] <= '9') || (s[j-1] >= 'a' && s[j-1] <= 'z') ||
			(s[j-1] >= 'A' && s[j-1] <= 'Z') || s[j-1] >= 0x80) {
			j--
		}
		return s[j:]
	}
	for from := 0; ; {
		i := strings.Index(body[from:], "for")
		if i < 0 {
			break
		}
		i += from
		from = i + 3
		if i > 0 {
			c := body[i-1]
			if c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80 {
				continue
			}
		}
		rest := body[i+3:]
		line := rest
		if j := strings.IndexAny(rest, "{\n"); j >= 0 {
			line = rest[:j]
		}
		if vars, _, ok := strings.Cut(line, ":= range"); ok {
			// Go: `for i, t := range xs` (t is the item), `for i := range xs` (an index).
			parts := strings.Split(vars, ",")
			for p := range parts {
				parts[p] = strings.TrimSpace(parts[p])
			}
			switch len(parts) {
			case 2:
				items = append(items, parts[1])
				indexes = append(indexes, parts[0])
			case 1:
				indexes = append(indexes, parts[0])
			}
		} else if inner, ok := strings.CutPrefix(strings.TrimLeft(line, " \t\r\n"), "("); ok {
			// Java: `for (String t : texts)` or `for (int i = 0; ...)`.
			if decl, _, ok := strings.Cut(inner, " : "); ok && !strings.Contains(decl, ";") {
				items = append(items, lastIdent(decl))
			} else if decl, _, ok := strings.Cut(inner, "="); ok {
				indexes = append(indexes, lastIdent(decl))
			}
		}
	}
	// Ruby blocks: `{ |t| ... }`, `do |t, i|`.
	for from := 0; ; {
		i := strings.IndexByte(body[from:], '|')
		if i < 0 {
			break
		}
		i += from
		from = i + 1
		before := strings.TrimRight(body[:i], " \t\r\n")
		if strings.HasSuffix(before, "{") || strings.HasSuffix(before, "do") {
			if first := ident(strings.TrimLeft(body[i+1:], " \t\r\n")); first != "" {
				items = append(items, first)
			}
		}
	}
	keep := func(list []string) []string {
		var out []string
		for _, v := range list {
			if v != "" && v != "_" {
				out = append(out, v)
			}
		}
		return out
	}
	return keep(items), keep(indexes)
}
