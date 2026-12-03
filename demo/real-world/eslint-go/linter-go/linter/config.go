// Ports the parts of ESLint 10.15.0's configuration a stdin run without a config file uses:
// lib/config/default-config.js, the rule normalization and validation of lib/config/config.js
// (#normalizeRulesConfig, validateRulesConfig, getRuleOptionsSchema, getRuleNumericSeverity),
// lib/config/flat-config-schema.js's assertIsRuleSeverity, lib/shared/severity.js,
// lib/shared/deep-merge-arrays.js and lib/shared/option-utils.js.

package linter

import (
	"sync"

	"eslintgo/jsval"
	"eslintgo/rule"
)

// RuleSetting is a configured rule: severity (0, 1, 2) and options.
type RuleSetting struct {
	ID       string
	Severity int
	Options  []any
}

// Config is the computed config for the file (the part the linter reads).
type Config struct {
	// Rules are config.rules in key order.
	Rules []RuleSetting
	// LanguageOptions: EcmaVersion normalized (2026 for "latest"), SourceType,
	// ParserOptions (with sourceType copied in, as languages/js normalizes), Globals (nil when
	// not configured).
	EcmaVersion   int
	SourceType    string
	ParserOptions *jsval.Object
	Globals       *jsval.Object
	// LinterOptions.
	ReportUnusedDisableDirectives string // "off", "warn", "error"
	ReportUnusedInlineConfigs     string // "off", "warn", "error"
	// RuleDefinition returns the rule for an id: ported rules from the registry; ok false for
	// ids ESLint does not define. A core rule ESLint defines but the port does not gives
	// (nil, true).
	Registry map[string]*rule.Rule
}

// ruleIndex returns the index of the rule in Rules or -1.
func (c *Config) ruleIndex(id string) int {
	for i, r := range c.Rules {
		if r.ID == id {
			return i
		}
	}
	return -1
}

// getRuleDefinition is config.getRuleDefinition: (rule, defined by ESLint).
func (c *Config) getRuleDefinition(id string) (*rule.Rule, bool) {
	if r, ok := c.Registry[id]; ok {
		return r, true
	}
	return nil, coreRuleNames[id]
}

// Severity values: ruleSeverities (flat-config-schema.js) and severities (config.js).
func severityOf(v any) (int, bool) {
	switch x := v.(type) {
	case string:
		switch x {
		case "off":
			return 0, true
		case "warn":
			return 1, true
		case "error":
			return 2, true
		}
	default:
		if f, ok := jsval.Num(v); ok {
			switch f {
			case 0, 1, 2:
				return int(f), true
			}
		}
	}
	return 0, false
}

// NormalizeSeverityToString is normalizeSeverityToString; ok false where the JavaScript
// throws.
func NormalizeSeverityToString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		switch x {
		case "2", "error":
			return "error", true
		case "1", "warn":
			return "warn", true
		case "0", "off":
			return "off", true
		}
	default:
		if f, ok := jsval.Num(v); ok {
			switch f {
			case 2:
				return "error", true
			case 1:
				return "warn", true
			case 0:
				return "off", true
			}
		}
	}
	return "", false
}

func normalizeSeverityToNumber(s string) int {
	switch s {
	case "error":
		return 2
	case "warn":
		return 1
	}
	return 0
}

// asArray is asArray.
func asArray(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return []any{v}
}

func isObjectNotArray(v any) bool {
	_, ok := v.(*jsval.Object)
	return ok
}

func deepMergeObjects(first, second any) any {
	if jsval.IsUndefined(second) {
		return first
	}
	fo, ok1 := first.(*jsval.Object)
	so, ok2 := second.(*jsval.Object)
	if !ok1 || !ok2 {
		return second
	}
	result := fo.Clone()
	for _, k := range so.Keys() {
		result.Set(k, so.Value(k))
	}
	for _, k := range so.Keys() {
		if fo.Has(k) {
			result.Set(k, deepMergeObjects(fo.Value(k), so.Value(k)))
		}
	}
	return result
}

// deepMergeArrays is deepMergeArrays(first, second); a nil slice stands for undefined.
func deepMergeArrays(first, second []any) []any {
	if first == nil || second == nil {
		if second != nil {
			return second
		}
		if first != nil {
			return first
		}
		return []any{}
	}
	out := make([]any, 0, max(len(first), len(second)))
	for i, v := range first {
		var s any = jsval.Undefined
		if i < len(second) {
			s = second[i]
		}
		out = append(out, deepMergeObjects(v, s))
	}
	if len(second) > len(first) {
		out = append(out, second[len(first):]...)
	}
	return out
}

// containsDifferentProperty is option-utils' containsDifferentProperty.
func containsDifferentProperty(input, original any) bool {
	if jsval.StrictEquals(input, original) {
		return false
	}
	if jsval.TypeOf(input) != jsval.TypeOf(original) {
		return true
	}
	ia, iIsArr := input.([]any)
	oa, oIsArr := original.([]any)
	if iIsArr != oIsArr {
		return true
	}
	if iIsArr {
		if len(ia) != len(oa) {
			return true
		}
		for i := range ia {
			if containsDifferentProperty(ia[i], oa[i]) {
				return true
			}
		}
		return false
	}
	if jsval.TypeOf(input) == "object" {
		io, ok1 := input.(*jsval.Object)
		oo, ok2 := original.(*jsval.Object)
		if !ok1 || !ok2 {
			return true
		}
		ik, ok := io.Keys(), oo.Keys()
		if len(ik) != len(ok) {
			return true
		}
		for _, k := range ik {
			if !oo.Has(k) || containsDifferentProperty(io.Value(k), oo.Value(k)) {
				return true
			}
		}
		return false
	}
	return true
}

// ruleMeta caches the parsed schema and default options of a rule.
type ruleMeta struct {
	schema         any // nil: no validation (schema false); else a JSON schema
	defaultOptions []any
}

var (
	metaMu    sync.Mutex
	metaCache = map[*rule.Rule]*ruleMeta{}
)

func parseJSONOrPanic(text, what, id string) any {
	v, err := jsval.ParseJSON(text)
	if err != nil {
		panic("rule " + id + ": invalid " + what + " JSON")
	}
	return v
}

func metaOf(id string, r *rule.Rule) *ruleMeta {
	metaMu.Lock()
	defer metaMu.Unlock()
	if m, ok := metaCache[r]; ok {
		return m
	}
	m := &ruleMeta{}
	noOptions := jsval.Obj("type", "array", "minItems", 0.0, "maxItems", 0.0)
	switch r.Meta.Schema {
	case "":
		m.schema = noOptions
	case "false":
		m.schema = nil
	default:
		s := parseJSONOrPanic(r.Meta.Schema, "schema", id)
		if arr, ok := s.([]any); ok {
			if len(arr) > 0 {
				m.schema = jsval.Obj("type", "array", "items", arr, "minItems", 0.0, "maxItems", float64(len(arr)))
			} else {
				m.schema = noOptions
			}
		} else {
			m.schema = s
		}
	}
	if r.Meta.DefaultOptions != "" {
		d, _ := parseJSONOrPanic(r.Meta.DefaultOptions, "defaultOptions", id).([]any)
		m.defaultOptions = d
	}
	metaCache[r] = m
	return m
}

// defaultOptionsCopy returns a deep copy of the rule's meta.defaultOptions (nil when absent).
func defaultOptionsCopy(id string, r *rule.Rule) []any {
	if r == nil {
		return nil
	}
	d := metaOf(id, r).defaultOptions
	if d == nil {
		return nil
	}
	return jsval.DeepCopy(d).([]any)
}

// validateRuleOptions validates the options: ajv's errors, nil when they match the schema.
func validateRuleOptions(id string, r *rule.Rule, options []any) []ajvError {
	m := metaOf(id, r)
	if m.schema == nil {
		return nil
	}
	return validateSchema(m.schema, options)
}

// NormalizeRule builds a RuleSetting from a configured value (a severity, or an array of
// severity then options) as FlatConfigArray and Config do: the severity must be valid, the
// options are merged with meta.defaultOptions and validated. An error is Unsupported (ESLint
// prints a configuration error).
func NormalizeRule(id string, value any, registry map[string]*rule.Rule) (RuleSetting, error) {
	arr := asArray(value)
	if len(arr) == 0 {
		return RuleSetting{}, &rule.Unsupported{Reason: "empty rule config for " + id}
	}
	sev, ok := severityOf(arr[0])
	if !ok {
		return RuleSetting{}, &rule.Unsupported{Reason: "invalid severity for " + id}
	}
	r, ported := registry[id]
	options := append([]any(nil), jsval.DeepCopy(arr[1:]).([]any)...)
	if ported {
		merged := deepMergeArrays(defaultOptionsCopy(id, r), options)
		if len(merged) > 0 {
			options = merged
		}
	}
	if sev == 0 {
		return RuleSetting{ID: id, Severity: 0, Options: options}, nil
	}
	if !ported {
		return RuleSetting{}, &rule.Unsupported{Reason: "rule not ported: " + id}
	}
	if validateRuleOptions(id, r, options) != nil {
		return RuleSetting{}, &rule.Unsupported{Reason: "invalid options for " + id}
	}
	return RuleSetting{ID: id, Severity: sev, Options: options}, nil
}
