// Ports eslint/lib/linter/file-report.js and lib/linter/interpolate.js (ESLint 10.15.0).

package linter

import (
	"sort"
	"strconv"
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/source"
)

// Message kinds: the object shape (and JSON key order) each producer gives a message.
const (
	// KindRule is createProblem's: ruleId, severity, message, line, column, messageId?,
	// endLine?, endColumn?, fix?, suggestions?.
	KindRule = iota
	// KindLinting is createLintingProblem's: ruleId, message, line, column, endLine,
	// endColumn, severity (fatal: true appended by addFatal).
	KindLinting
	// KindUnusedDirective is apply-disable-directives' unused directive report: ruleId,
	// message, line, column, severity, fix?.
	KindUnusedDirective
)

// Message is a LintMessage (or SuppressedLintMessage when Suppressions is set).
type Message struct {
	Kind int
	// RuleID is the rule id; "" is null.
	RuleID    string
	Severity  int
	Message   string
	Line      int
	Column    int
	MessageID string
	HasEnd    bool
	EndLine   int
	EndColumn int
	Fix       *rule.Fix
	// Suggestions are the problem's suggestions (nil when there are none).
	Suggestions  []Suggestion
	Fatal        bool
	Suppressions []Suppression
}

// Suggestion is a suggestion as the JSON output shows it.
type Suggestion struct {
	Keys      []string
	MessageID string
	Desc      string
	Data      *jsval.Object
	Fix       rule.Fix
}

// Suppression is a suppression by a directive.
type Suppression struct {
	Kind          string
	Justification string
}

// interpolate is interpolate(text, data): {{ term }} replaced by String(data[term]) when
// `term in data` (own properties, or Object.prototype's).
func interpolate(text string, data *jsval.Object) string {
	if data == nil || !strings.Contains(text, "{{") {
		return text
	}
	var b strings.Builder
	i := 0
	last := 0
	for i+1 < len(text) {
		if text[i] != '{' || text[i+1] != '{' {
			i++
			continue
		}
		j := i + 2
		for j < len(text) && text[j] != '{' && text[j] != '}' {
			j++
		}
		if j == i+2 || j+1 >= len(text) || text[j] != '}' || text[j+1] != '}' {
			i++
			continue
		}
		term := jsval.Trim(text[i+2 : j])
		b.WriteString(text[last:i])
		if v, ok := data.Get(term); ok {
			b.WriteString(jsval.ToString(v))
		} else if p, ok := objectProto[term]; ok {
			b.WriteString(p)
		} else {
			b.WriteString(text[i : j+2])
		}
		i = j + 2
		last = i
	}
	b.WriteString(text[last:])
	return b.String()
}

// objectProto is String() of what every object inherits from Object.prototype.
var objectProto = map[string]string{
	"constructor":          "function Object() { [native code] }",
	"__defineGetter__":     "function __defineGetter__() { [native code] }",
	"__defineSetter__":     "function __defineSetter__() { [native code] }",
	"hasOwnProperty":       "function hasOwnProperty() { [native code] }",
	"__lookupGetter__":     "function __lookupGetter__() { [native code] }",
	"__lookupSetter__":     "function __lookupSetter__() { [native code] }",
	"isPrototypeOf":        "function isPrototypeOf() { [native code] }",
	"propertyIsEnumerable": "function propertyIsEnumerable() { [native code] }",
	"toString":             "function toString() { [native code] }",
	"valueOf":              "function valueOf() { [native code] }",
	"toLocaleString":       "function toLocaleString() { [native code] }",
	"__proto__":            "[object Object]",
}

// fileReport is FileReport.
type fileReport struct {
	messages     []*Message
	ruleMapper   func(string) *rule.Rule
	sourceCode   *source.SourceCode
	disableFixes bool
}

// createMissingRuleMessage is createMissingRuleMessage.
func createMissingRuleMessage(ruleID string) string {
	if r, ok := ruleReplacements[ruleID]; ok {
		return "Rule '" + ruleID + "' was removed and replaced by: " + strings.Join(r, ", ")
	}
	return "Definition for rule '" + ruleID + "' was not found."
}

var defaultErrorLoc = ast.SourceLocation{Start: ast.Position{Line: 1, Column: 0}, End: ast.Position{Line: 1, Column: 1}}

// lintingProblem is createLintingProblem's options: a nil Loc is DEFAULT_ERROR_LOC; an empty
// Message with HasMessage false is the missing-rule message.
type lintingProblem struct {
	RuleID     string
	Loc        *ast.SourceLocation
	Message    string
	HasMessage bool
}

func createLintingProblem(o lintingProblem, severity int) *Message {
	loc := defaultErrorLoc
	if o.Loc != nil {
		loc = *o.Loc
	}
	msg := o.Message
	if !o.HasMessage {
		msg = createMissingRuleMessage(o.RuleID)
	}
	return &Message{
		Kind: KindLinting, RuleID: o.RuleID, Message: msg,
		Line: loc.Start.Line, Column: loc.Start.Column + 1,
		HasEnd: true, EndLine: loc.End.Line, EndColumn: loc.End.Column + 1,
		Severity: severity,
	}
}

func (r *fileReport) addError(o lintingProblem) *Message {
	m := createLintingProblem(o, 2)
	r.messages = append(r.messages, m)
	return m
}

func (r *fileReport) addFatal(o lintingProblem) *Message {
	m := createLintingProblem(o, 2)
	m.Fatal = true
	r.messages = append(r.messages, m)
	return m
}

func (r *fileReport) addWarning(o lintingProblem) *Message {
	m := createLintingProblem(o, 1)
	r.messages = append(r.messages, m)
	return m
}

func bailf(format string, args ...any) { rule.Bail(format, args...) }

// mergeFixes is mergeFixes: several fixes as one.
func mergeFixes(fixes []rule.Fix, sc *source.SourceCode) *rule.Fix {
	if len(fixes) == 0 {
		return nil
	}
	if len(fixes) == 1 {
		f := fixes[0]
		return &f
	}
	fixes = append([]rule.Fix(nil), fixes...)
	sort.SliceStable(fixes, func(i, j int) bool {
		a, b := fixes[i], fixes[j]
		if a.Range[0] != b.Range[0] {
			return a.Range[0] < b.Range[0]
		}
		return a.Range[1] < b.Range[1]
	})
	start := fixes[0].Range[0]
	end := fixes[len(fixes)-1].Range[1]
	var text strings.Builder
	lastPos := -(1 << 53) + 1
	for _, f := range fixes {
		if !(f.Range[0] >= lastPos) {
			bailf("Fix objects must not be overlapped in a report.")
		}
		if f.Range[0] >= 0 {
			text.WriteString(sc.Slice(max(0, start, lastPos), f.Range[0]))
		}
		text.WriteString(f.Text)
		lastPos = f.Range[1]
	}
	text.WriteString(sc.Slice(max(0, start, lastPos), end))
	return &rule.Fix{Range: [2]int{start, end}, Text: text.String()}
}

func normalizeFixes(fix func(*rule.Fixer) []rule.Fix, sc *source.SourceCode) *rule.Fix {
	if fix == nil {
		return nil
	}
	return mergeFixes(fix(&rule.Fixer{}), sc)
}

// addRuleMessage is addRuleMessage(ruleId, severity, descriptor).
func (r *fileReport) addRuleMessage(ruleID string, severity int, d rule.Descriptor) *Message {
	def := r.ruleMapper(ruleID)
	messages := def.Meta.Messages
	if d.Node == nil && d.Token == nil && d.Loc == nil && d.Point == nil {
		bailf("Node must be provided when reporting error if location is not provided")
	}
	// computeMessageFromDescriptor
	var computed string
	switch {
	case d.MessageID != "":
		if messages == nil {
			bailf("context.report() called with a messageId, but no messages were present in the rule metadata.")
		}
		if d.Message != "" {
			bailf("context.report() called with a message and a messageId. Please only pass one.")
		}
		m, ok := messages[d.MessageID]
		if !ok {
			bailf("context.report() called with a messageId of '%s' which is not present in the 'messages' config", d.MessageID)
		}
		computed = m
	case d.Message != "":
		computed = d.Message
	default:
		bailf("Missing `message` property in report() call")
	}
	// validateSuggestions
	for _, s := range d.Suggest {
		if s.MessageID != "" {
			if messages == nil {
				bailf("suggest with messageId but no messages")
			}
			if _, ok := messages[s.MessageID]; !ok {
				bailf("suggest messageId '%s' not in messages", s.MessageID)
			}
			if s.Desc != "" {
				bailf("suggest with both messageId and desc")
			}
		} else if s.Desc == "" {
			bailf("suggest without desc or messageId")
		}
		if s.Fix == nil {
			bailf("suggest without a fix function")
		}
	}
	var loc ast.SourceLocation
	hasEnd := true
	switch {
	case d.Loc != nil:
		loc = *d.Loc
	case d.Point != nil:
		loc.Start = *d.Point
		hasEnd = false
	case d.Node != nil:
		loc = d.Node.Loc
	default:
		loc = d.Token.Loc
	}
	m := &Message{
		Kind: KindRule, RuleID: ruleID, Severity: severity,
		Message:   interpolate(computed, d.Data),
		Line:      loc.Start.Line,
		Column:    loc.Start.Column + 1,
		MessageID: d.MessageID,
	}
	if hasEnd {
		m.HasEnd, m.EndLine, m.EndColumn = true, loc.End.Line, loc.End.Column+1
	}
	if !r.disableFixes {
		m.Fix = normalizeFixes(d.Fix, r.sourceCode)
		for _, s := range d.Suggest {
			desc := s.Desc
			if desc == "" {
				desc = messages[s.MessageID]
			}
			fix := normalizeFixes(s.Fix, r.sourceCode)
			if fix == nil {
				continue
			}
			keys := s.Keys
			if len(keys) == 0 {
				if s.MessageID != "" {
					keys = append(keys, "messageId")
				} else {
					keys = append(keys, "desc")
				}
				if s.Data != nil {
					keys = append(keys, "data")
				}
				keys = append(keys, "fix")
			}
			hasDesc := false
			for _, k := range keys {
				if k == "desc" {
					hasDesc = true
				}
			}
			if !hasDesc {
				keys = append(append([]string(nil), keys...), "desc")
			}
			m.Suggestions = append(m.Suggestions, Suggestion{Keys: keys, MessageID: s.MessageID, Desc: interpolate(desc, s.Data), Data: s.Data, Fix: *fix})
		}
	}
	r.messages = append(r.messages, m)
	return m
}

// updateLocationInformation for JavaScript (lineStart 1, columnStart 0): columns + 1.
func updateLocationInformation(p ast.Position) (int, int) { return p.Line, p.Column + 1 }

// JSValue is the message as the JavaScript object JSON.stringify sees.
func (m *Message) JSValue() any {
	o := jsval.NewObject()
	var ruleID any
	if m.RuleID != "" {
		ruleID = m.RuleID
	}
	o.Set("ruleId", ruleID)
	switch m.Kind {
	case KindRule:
		o.Set("severity", float64(m.Severity))
		o.Set("message", m.Message)
		o.Set("line", float64(m.Line))
		o.Set("column", float64(m.Column))
		if m.MessageID != "" {
			o.Set("messageId", m.MessageID)
		}
		if m.HasEnd {
			o.Set("endLine", float64(m.EndLine))
			o.Set("endColumn", float64(m.EndColumn))
		}
		if m.Fix != nil {
			o.Set("fix", fixValue(*m.Fix))
		}
		if len(m.Suggestions) > 0 {
			var list []any
			for _, s := range m.Suggestions {
				so := jsval.NewObject()
				for _, k := range s.Keys {
					switch k {
					case "messageId":
						so.Set(k, s.MessageID)
					case "desc":
						so.Set(k, s.Desc)
					case "data":
						if s.Data != nil {
							so.Set(k, s.Data)
						}
					case "fix":
						so.Set(k, fixValue(s.Fix))
					}
				}
				list = append(list, so)
			}
			o.Set("suggestions", list)
		}
	case KindLinting:
		o.Set("message", m.Message)
		o.Set("line", float64(m.Line))
		o.Set("column", float64(m.Column))
		o.Set("endLine", float64(m.EndLine))
		o.Set("endColumn", float64(m.EndColumn))
		o.Set("severity", float64(m.Severity))
		if m.Fatal {
			o.Set("fatal", true)
		}
	case KindUnusedDirective:
		o.Set("message", m.Message)
		o.Set("line", float64(m.Line))
		o.Set("column", float64(m.Column))
		o.Set("severity", float64(m.Severity))
		if m.Fix != nil {
			o.Set("fix", fixValue(*m.Fix))
		}
	}
	if m.Suppressions != nil {
		var list []any
		for _, s := range m.Suppressions {
			list = append(list, jsval.Obj("kind", s.Kind, "justification", s.Justification))
		}
		o.Set("suppressions", list)
	}
	return o
}

func fixValue(f rule.Fix) *jsval.Object {
	return jsval.Obj("range", []any{float64(f.Range[0]), float64(f.Range[1])}, "text", f.Text)
}

func itoa(i int) string { return strconv.Itoa(i) }
