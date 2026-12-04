// A JSON Schema (draft-04) validator that behaves as ajv 6.15.0 does with ESLint's options
// (lib/shared/ajv.js: useDefaults, verbose, not allErrors): the same verdict, the same errors
// in the same order (node_modules/ajv/lib/compile/rules.js's keyword groups and
// lib/dotjs/*.js's code), for the keywords the ported rules' schemas use. A keyword outside
// them bails (the run goes to ESLint).

package linter

import (
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"eslintgo/jsval"
	"eslintgo/rule"
)

// ajvError is one of validate.errors.
type ajvError struct {
	keyword            string
	message            string
	data               any
	schema             any
	parentSchema       *jsval.Object
	additionalProperty string
}

type ajvRun struct {
	errs    []ajvError
	aborted bool
}

// fail is def.error: outside a composite rule the first error ends the validation with
// itself as the only error.
func (a *ajvRun) fail(e ajvError, composite bool) {
	if !composite {
		a.errs = []ajvError{e}
		a.aborted = true
		return
	}
	a.errs = append(a.errs, e)
}

var ruleGroups = []struct {
	typ   string
	rules []string
}{
	{"number", []string{"maximum", "minimum", "multipleOf", "format"}},
	{"string", []string{"maxLength", "minLength", "pattern", "format"}},
	{"array", []string{"maxItems", "minItems", "items", "contains", "uniqueItems"}},
	{"object", []string{"maxProperties", "minProperties", "required", "dependencies", "propertyNames", "properties"}},
	{"", []string{"$ref", "const", "enum", "not", "anyOf", "oneOf", "allOf", "if"}},
}

// implements: properties implements additionalProperties and patternProperties; maximum
// exclusiveMaximum; minimum exclusiveMinimum.
var ruleImplements = map[string][]string{
	"properties": {"additionalProperties", "patternProperties"},
	"maximum":    {"exclusiveMaximum"},
	"minimum":    {"exclusiveMinimum"},
}

var knownKeywords = map[string]bool{
	"type": true, "$comment": true, "$schema": true, "$id": true, "id": true, "title": true,
	"description": true, "default": true, "definitions": true, "examples": true,
	"additionalItems": true, "additionalProperties": true, "exclusiveMaximum": true, "exclusiveMinimum": true,
}

func init() {
	for _, g := range ruleGroups {
		for _, r := range g.rules {
			knownKeywords[r] = true
		}
	}
}

func shouldUseRule(s *jsval.Object, kw string) bool {
	if v, ok := s.Get(kw); ok && !jsval.IsUndefined(v) {
		return true
	}
	for _, k := range ruleImplements[kw] {
		if s.Has(k) {
			return true
		}
	}
	return false
}

func dataIs(t string, data any) bool {
	switch t {
	case "null":
		return data == nil
	case "boolean":
		_, ok := data.(bool)
		return ok
	case "string":
		_, ok := data.(string)
		return ok
	case "number":
		_, ok := jsval.Num(data)
		return ok
	case "integer":
		f, ok := jsval.Num(data)
		return ok && f == math.Trunc(f) && !math.IsInf(f, 0)
	case "array":
		_, ok := data.([]any)
		return ok
	case "object":
		_, ok := data.(*jsval.Object)
		return ok
	}
	rule.Bail("schema type %q", t)
	return false
}

// deepEqual is ajv's equal (fast-deep-equal) on JSON values.
func deepEqual(a, b any) bool {
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !deepEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case *jsval.Object:
		y, ok := b.(*jsval.Object)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for _, k := range x.Keys() {
			if !y.Has(k) || !deepEqual(x.Value(k), y.Value(k)) {
				return false
			}
		}
		return true
	}
	if fa, ok := jsval.Num(a); ok {
		fb, ok := jsval.Num(b)
		return ok && fa == fb
	}
	return jsval.StrictEquals(a, b)
}

func typeMessage(t any) string {
	switch x := t.(type) {
	case string:
		return "should be " + x
	case []any:
		parts := make([]string, len(x))
		for i, p := range x {
			parts[i] = jsval.ToString(p)
		}
		return "should be " + strings.Join(parts, ",")
	}
	return "should be " + jsval.ToString(t)
}

func typeMatches(t any, data any) bool {
	switch x := t.(type) {
	case string:
		return dataIs(x, data)
	case []any:
		for _, p := range x {
			if s, _ := p.(string); dataIs(s, data) {
				return true
			}
		}
		return false
	}
	rule.Bail("schema type")
	return false
}

// validate is one schema's generated code (validate.jst); it returns whether no error was
// added. After a.aborted nothing more runs.
func (a *ajvRun) validate(schemaV any, data any, composite bool) bool {
	if b, ok := schemaV.(bool); ok {
		if !b {
			rule.Bail("false schema")
		}
		return true
	}
	s, ok := schemaV.(*jsval.Object)
	if !ok {
		rule.Bail("schema is not an object")
	}
	for _, k := range s.Keys() {
		if !knownKeywords[k] {
			rule.Bail("schema keyword %q", k)
		}
	}
	for _, k := range []string{"$ref", "format", "pattern", "patternProperties", "dependencies", "propertyNames", "contains", "if", "multipleOf"} {
		if s.Has(k) {
			rule.Bail("schema keyword %q", k)
		}
	}
	start := len(a.errs)
	typeSchema, hasType := s.Get("type")
	if arr, isArr := typeSchema.([]any); isArr && len(arr) == 1 {
		typeSchema = arr[0]
	}
	typeStr, typeIsString := typeSchema.(string)
	groupFor := func(t string) int {
		for i, g := range ruleGroups {
			if g.typ == t && t != "" {
				return i
			}
		}
		return -1
	}
	groupUsed := func(i int) bool {
		for _, r := range ruleGroups[i].rules {
			if shouldUseRule(s, r) {
				return true
			}
		}
		return false
	}
	upfront := false
	if hasType {
		if !typeIsString {
			upfront = true // array of types
		} else if g := groupFor(typeStr); g < 0 || !groupUsed(g) {
			upfront = true // integer, boolean, null (RULES.types[t] === true), or group not used
		}
		if upfront && !typeMatches(typeSchema, data) {
			a.fail(ajvError{keyword: "type", message: typeMessage(typeSchema), data: data, schema: typeSchema, parentSchema: s}, composite)
			if a.aborted {
				return false
			}
		}
	}
	for gi, g := range ruleGroups {
		if !groupUsed(gi) {
			continue
		}
		if g.typ != "" {
			if dataIs(g.typ, data) {
				a.runRules(s, g.rules, data, composite)
			} else if hasType && typeIsString && typeStr == g.typ {
				a.fail(ajvError{keyword: "type", message: typeMessage(typeSchema), data: data, schema: typeSchema, parentSchema: s}, composite)
			}
		} else {
			a.runRules(s, g.rules, data, composite)
		}
		if a.aborted {
			return false
		}
		if len(a.errs) != start {
			break
		}
	}
	return len(a.errs) == start
}

func (a *ajvRun) runRules(s *jsval.Object, rules []string, data any, composite bool) {
	for _, kw := range rules {
		if !shouldUseRule(s, kw) {
			continue
		}
		before := len(a.errs)
		a.runRule(s, kw, data, composite)
		if a.aborted || len(a.errs) != before {
			return
		}
	}
}

func numStr(f float64) string { return jsval.NumberToString(f) }

func (a *ajvRun) runRule(s *jsval.Object, kw string, data any, composite bool) {
	fail := func(keyword, message string, schema any) {
		a.fail(ajvError{keyword: keyword, message: message, data: data, schema: schema, parentSchema: s}, composite)
	}
	switch kw {
	case "maximum", "minimum":
		f, _ := jsval.Num(data)
		limit, ok := jsval.Num(s.Value(kw))
		if !ok {
			rule.Bail("schema %s", kw)
		}
		exclusive := jsval.Truthy(s.Value("exclusive" + strings.ToUpper(kw[:1]) + kw[1:]))
		var okv bool
		var op string
		if kw == "maximum" {
			if exclusive {
				okv, op = f < limit, "<"
			} else {
				okv, op = f <= limit, "<="
			}
		} else {
			if exclusive {
				okv, op = f > limit, ">"
			} else {
				okv, op = f >= limit, ">="
			}
		}
		if !okv {
			fail(kw, "should be "+op+" "+numStr(limit), s.Value(kw))
		}
	case "maxLength", "minLength":
		n := float64(utf8.RuneCountInString(data.(string)))
		limit, _ := jsval.Num(s.Value(kw))
		if kw == "maxLength" && n > limit {
			fail(kw, "should NOT be longer than "+numStr(limit)+" characters", limit)
		}
		if kw == "minLength" && n < limit {
			fail(kw, "should NOT be shorter than "+numStr(limit)+" characters", limit)
		}
	case "maxItems", "minItems":
		n := float64(len(data.([]any)))
		limit, _ := jsval.Num(s.Value(kw))
		if kw == "maxItems" && n > limit {
			fail(kw, "should NOT have more than "+numStr(limit)+" items", limit)
		}
		if kw == "minItems" && n < limit {
			fail(kw, "should NOT have fewer than "+numStr(limit)+" items", limit)
		}
	case "maxProperties", "minProperties":
		n := float64(data.(*jsval.Object).Len())
		limit, _ := jsval.Num(s.Value(kw))
		if kw == "maxProperties" && n > limit {
			fail(kw, "should NOT have more than "+numStr(limit)+" properties", limit)
		}
		if kw == "minProperties" && n < limit {
			fail(kw, "should NOT have fewer than "+numStr(limit)+" properties", limit)
		}
	case "items":
		arr := data.([]any)
		switch items := s.Value("items").(type) {
		case []any:
			ai, hasAI := s.Get("additionalItems")
			if b, isBool := ai.(bool); hasAI && isBool && !b {
				if len(arr) > len(items) {
					a.fail(ajvError{keyword: "additionalItems", message: "should NOT have more than " + numStr(float64(len(items))) + " items", data: arr, schema: false, parentSchema: s}, composite)
					return
				}
			}
			for i, it := range items {
				if len(arr) > i {
					if !a.validate(it, arr[i], composite) {
						return
					}
				}
			}
			if hasAI {
				if _, isBool := ai.(bool); !isBool && len(arr) > len(items) {
					for i := len(items); i < len(arr); i++ {
						if !a.validate(ai, arr[i], composite) {
							return
						}
					}
				}
			}
		default:
			for _, x := range arr {
				if !a.validate(items, x, composite) {
					return
				}
			}
		}
	case "uniqueItems":
		if !jsval.Truthy(s.Value("uniqueItems")) {
			return
		}
		arr := data.([]any)
		if len(arr) <= 1 {
			return
		}
		var itemType any
		if is, ok := s.Value("items").(*jsval.Object); ok {
			itemType = is.Value("type")
		}
		typeList, typeIsArray := itemType.([]any)
		useEqual := jsval.IsUndefined(itemType) || itemType == "object" || itemType == "array"
		if typeIsArray {
			for _, t := range typeList {
				if t == "object" || t == "array" {
					useEqual = true
				}
			}
		}
		if useEqual {
			for i := len(arr) - 1; i >= 0; i-- {
				for j := i - 1; j >= 0; j-- {
					if deepEqual(arr[i], arr[j]) {
						a.fail(ajvError{keyword: "uniqueItems", message: "should NOT have duplicate items (items ## " + numStr(float64(j)) + " and " + numStr(float64(i)) + " are identical)", data: data, schema: true, parentSchema: s}, composite)
						return
					}
				}
			}
			return
		}
		indices := map[string]int{}
		for i := len(arr) - 1; i >= 0; i-- {
			item := arr[i]
			if !typeMatches(itemType, item) {
				continue
			}
			key := jsval.ToString(item)
			if str, ok := item.(string); ok && typeIsArray {
				key = `"` + str
			}
			if j, ok := indices[key]; ok {
				a.fail(ajvError{keyword: "uniqueItems", message: "should NOT have duplicate items (items ## " + numStr(float64(j)) + " and " + numStr(float64(i)) + " are identical)", data: data, schema: true, parentSchema: s}, composite)
				return
			}
			indices[key] = i
		}
	case "required":
		obj := data.(*jsval.Object)
		req, _ := s.Value("required").([]any)
		for _, r := range req {
			name := jsval.ToString(r)
			if v, ok := obj.Get(name); !ok || jsval.IsUndefined(v) {
				fail("required", "should have required property '"+propertyPath(name)+"'", req)
				return
			}
		}
	case "properties":
		obj := data.(*jsval.Object)
		props, _ := s.Value("properties").(*jsval.Object)
		if ap, hasAP := s.Get("additionalProperties"); hasAP {
			for _, key := range obj.Keys() {
				if props != nil && props.Has(key) {
					continue
				}
				if b, isBool := ap.(bool); isBool {
					if !b {
						a.fail(ajvError{keyword: "additionalProperties", message: "should NOT have additional properties", data: data, schema: false, parentSchema: s, additionalProperty: key}, composite)
						return
					}
					continue
				}
				if !a.validate(ap, obj.Value(key), composite) {
					return
				}
			}
		}
		if props != nil {
			for _, key := range props.Keys() {
				if v, ok := obj.Get(key); ok && !jsval.IsUndefined(v) {
					if !a.validate(props.Value(key), v, composite) {
						return
					}
				}
			}
		}
	case "const":
		if !deepEqual(s.Value("const"), data) {
			fail("const", "should be equal to constant", s.Value("const"))
		}
	case "enum":
		list, _ := s.Value("enum").([]any)
		for _, x := range list {
			if deepEqual(x, data) {
				return
			}
		}
		fail("enum", "should be equal to one of the allowed values", list)
	case "not":
		errs := len(a.errs)
		valid := a.validate(s.Value("not"), data, true)
		a.errs = a.errs[:errs]
		if valid {
			fail("not", "should NOT be valid", s.Value("not"))
		}
	case "anyOf":
		list, _ := s.Value("anyOf").([]any)
		errs := len(a.errs)
		valid := false
		for _, sch := range list {
			if a.validate(sch, data, true) {
				valid = true
				break
			}
		}
		if valid {
			a.errs = a.errs[:errs]
			return
		}
		e := ajvError{keyword: "anyOf", message: "should match some schema in anyOf", data: data, schema: list, parentSchema: s}
		a.errs = append(a.errs, e)
		if !composite {
			a.aborted = true
		}
	case "oneOf":
		list, _ := s.Value("oneOf").([]any)
		errs := len(a.errs)
		passing := 0
		for _, sch := range list {
			if a.validate(sch, data, true) {
				passing++
				if passing > 1 {
					break
				}
			}
		}
		if passing == 1 {
			a.errs = a.errs[:errs]
			return
		}
		e := ajvError{keyword: "oneOf", message: "should match exactly one schema in oneOf", data: data, schema: list, parentSchema: s}
		a.errs = append(a.errs, e)
		if !composite {
			a.aborted = true
		}
	case "allOf":
		list, _ := s.Value("allOf").([]any)
		for _, sch := range list {
			if !a.validate(sch, data, composite) {
				return
			}
		}
	default:
		rule.Bail("schema keyword %q", kw)
	}
}

var identLike = regexp.MustCompile(`^[a-zA-Z_$][a-zA-Z0-9_$]*$`)

// propertyPath is ajv's getPath for a property name without jsonPointers.
func propertyPath(name string) string {
	if identLike.MatchString(name) {
		return "." + name
	}
	return "['" + strings.ReplaceAll(strings.ReplaceAll(name, `\`, `\\`), "'", `\'`) + "']"
}

// fillDefaults applies useDefaults: properties with a default, before an object is validated
// (only outside composite rules, as ajv does).
func fillDefaults(schemaV any, data any, composite bool) {
	s, ok := schemaV.(*jsval.Object)
	if !ok {
		return
	}
	if obj, isObj := data.(*jsval.Object); isObj && !composite {
		if props, ok := s.Value("properties").(*jsval.Object); ok {
			for _, name := range props.Keys() {
				ps, _ := props.Value(name).(*jsval.Object)
				if ps != nil && ps.Has("default") {
					if v, ok := obj.Get(name); !ok || jsval.IsUndefined(v) {
						obj.Set(name, jsval.DeepCopy(ps.Value("default")))
					}
				}
			}
		}
	}
	if arr, isArr := data.([]any); isArr && !composite {
		if items, ok := s.Value("items").([]any); ok {
			for i, it := range items {
				if is, _ := it.(*jsval.Object); is != nil && is.Has("default") && i >= len(arr) {
					rule.Bail("tuple default")
				}
			}
		}
	}
}

// hasDefaults says whether a schema uses `default` anywhere (useDefaults is then not ported
// beyond simple properties).
func hasDefaults(v any) bool {
	switch x := v.(type) {
	case *jsval.Object:
		if x.Has("default") {
			return true
		}
		for _, k := range x.Keys() {
			if k == "enum" || k == "const" {
				continue
			}
			if hasDefaults(x.Value(k)) {
				return true
			}
		}
	case []any:
		for _, e := range x {
			if hasDefaults(e) {
				return true
			}
		}
	}
	return false
}

// validateSchema validates data (rule options) against a rule's options schema: the errors
// in ajv's order (nil when valid).
func validateSchema(schema any, data any) []ajvError {
	if hasDefaults(schema) {
		rule.Bail("schema with defaults")
	}
	_ = fillDefaults
	a := &ajvRun{}
	a.validate(schema, data, false)
	if len(a.errs) == 0 {
		return nil
	}
	return a.errs
}

// formatAjvErrors is validateRulesConfig's message for the errors (without the `Key "rules":
// Key "<id>":\n` prefix).
func formatAjvErrors(errs []ajvError) string {
	var b strings.Builder
	for _, e := range errs {
		data, ok := jsval.Stringify(e.data)
		if !ok {
			data = "undefined"
		}
		if e.keyword == "additionalProperties" && e.schema == false && e.parentSchema != nil {
			if props, ok := e.parentSchema.Value("properties").(*jsval.Object); ok {
				var expected []string
				for _, k := range props.Keys() {
					expected = append(expected, `"`+k+`"`)
				}
				b.WriteString("\tValue " + data + " " + e.message + ".\n\t\tUnexpected property \"" + e.additionalProperty + "\". Expected properties: " + strings.Join(expected, ", ") + ".\n")
				continue
			}
		}
		b.WriteString("\tValue " + data + " " + e.message + ".\n")
	}
	return b.String()
}
