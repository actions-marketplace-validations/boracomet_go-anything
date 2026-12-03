// Ports eslint/lib/linter/linter.js (ESLint 10.15.0): Linter#verify on the path a stdin run
// takes (#flatVerifyWithoutProcessors, runRules, the inline configuration and directive
// handling, _distinguishSuppressedMessages) and Linter#verifyAndFix, with languages/js's
// parse and createSourceCode (lib/languages/js/index.js) and lib/linter/file-context.js.

// Package linter is ESLint's Linter: it parses, runs the rules over the traversal, applies
// inline configuration and disable directives, and runs the fix loop.
package linter

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/parser"
	"eslintgo/rule"
	"eslintgo/scope"
	"eslintgo/source"
)

// Unsupported is the error for a run the port does not answer (it goes to ESLint).
type Unsupported = rule.Unsupported

func unsupported(format string, args ...any) error {
	return &Unsupported{Reason: fmt.Sprintf(format, args...)}
}

// Options are VerifyOptions (and FixOptions for VerifyAndFix).
type Options struct {
	// Filename is the file name given to verify (an absolute path, or cwd's
	// __placeholder__.js for `<text>`); normalizeFilename applies.
	Filename string
	// PhysicalFilename is providedOptions.physicalFilename ("" when undefined).
	PhysicalFilename string
	// AllowInlineConfig: false with --no-inline-config.
	AllowInlineConfig bool
	// RuleFilter is options.ruleFilter (nil: every rule runs).
	RuleFilter func(ruleID string, severity int) bool
	// DisableFixes is options.disableFixes.
	DisableFixes bool
	// FixOff is options.fix === false; Fix is options.fix as a predicate (nil: true).
	FixOff bool
	Fix    func(*Message) bool
}

// Linter is a Linter instance.
type Linter struct {
	cwd                    string
	lastSuppressedMessages []*Message
}

// New returns a Linter with the given cwd.
func New(cwd string) *Linter { return &Linter{cwd: cwd} }

// SuppressedMessages is getSuppressedMessages().
func (l *Linter) SuppressedMessages() []*Message { return l.lastSuppressedMessages }

func init() {
	source.ParseJSONLikeConfig = parseJSONLikeConfig
}

// parseJSONLikeConfig is ConfigCommentParser#parseJSONLikeConfig.
func parseJSONLikeConfig(value string) (*jsval.Object, string, error) {
	items, err := jsval.LevnParse("Object", value)
	if errors.Is(err, jsval.ErrLevnUnsupported) {
		return nil, "", unsupported("levn value in %q", value)
	}
	if err == nil {
		obj, _ := items.(*jsval.Object)
		if obj == nil {
			obj = jsval.NewObject()
		}
		valid := true
		for _, k := range obj.Keys() {
			v := obj.Value(k)
			if a, ok := v.([]any); ok {
				if len(a) == 0 {
					valid = false
					break
				}
				v = a[0]
			}
			if _, ok := severityOf(v); !ok {
				valid = false
				break
			}
		}
		if valid {
			return obj, "", nil
		}
	}
	normalized := normalizeJSONLike(value)
	parsed, perr := jsval.ParseJSON("{" + normalized + "}")
	if perr != nil {
		return nil, "Failed to parse JSON from '" + normalized + "': " + perr.Error(), nil
	}
	obj, _ := parsed.(*jsval.Object)
	return obj, "", nil
}

// normalizeJSONLike is
// `.replace(/(?<![-a-zA-Z0-9/])([-a-zA-Z0-9/]+):/gu, '"$1":').replace(/([\]0-9])\s+(?=")/u, "$1,")`.
func normalizeJSONLike(s string) string {
	isW := func(c byte) bool {
		return c == '-' || c == '/' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	var b strings.Builder
	i := 0
	for i < len(s) {
		if isW(s[i]) && (i == 0 || !isW(s[i-1])) {
			j := i
			for j < len(s) && isW(s[j]) {
				j++
			}
			if j < len(s) && s[j] == ':' {
				b.WriteString(`"` + s[i:j] + `":`)
				i = j + 1
				continue
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	out := b.String()
	// second replace: first match only
	for i := 0; i < len(out); i++ {
		c := out[i]
		if c == ']' || c >= '0' && c <= '9' {
			j := i + 1
			for j < len(out) && isASCIISpaceJS(out, j) > 0 {
				j += isASCIISpaceJS(out, j)
			}
			if j > i+1 && j < len(out) && out[j] == '"' {
				return out[:i+1] + "," + out[j:]
			}
		}
	}
	return out
}

func isASCIISpaceJS(s string, i int) int {
	r := []rune(s[i:min(len(s), i+4)])
	if len(r) > 0 && jsval.IsJSSpace(r[0]) {
		return len(string(r[0]))
	}
	return 0
}

// normalizeFilename converts "/path/to/<text>" to "<text>".
func normalizeFilename(filename string) string {
	parts := strings.Split(filename, string(filepath.Separator))
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] == "<text>" {
			return strings.Join(parts[i:], string(filepath.Separator))
		}
	}
	return filename
}

// recoverUnsupported turns a panic into an error: an *Unsupported from rule.Bail, or any
// other panic (a JavaScript exception the port would raise, or a bug) as Unsupported too.
func recoverUnsupported(err *error) {
	if r := recover(); r != nil {
		if u, ok := r.(*Unsupported); ok {
			*err = u
			return
		}
		*err = &Unsupported{Reason: fmt.Sprintf("panic: %v\n%s", r, debug.Stack())}
	}
}

// parseText is languages/js parse and createSourceCode.
func parseText(text string, cfg *Config) (sc *source.SourceCode, err error) {
	hasBOM := strings.HasPrefix(text, "\xef\xbb\xbf")
	body := strings.TrimPrefix(text, "\xef\xbb\xbf")
	toParse := body
	if strings.HasPrefix(body, "#!") {
		// /^#!([^\r\n  ]*)/ -> //$1
		toParse = "//" + body[2:]
	}
	ef, _ := cfg.ParserOptions.Value("ecmaFeatures").(*jsval.Object)
	jsx := jsval.Truthy(ef.Value("jsx"))
	globalReturn := jsval.Truthy(ef.Value("globalReturn"))
	impliedStrict := jsval.Truthy(ef.Value("impliedStrict"))
	program, perr := parser.Parse(toParse, parser.Options{
		EcmaVersion:   cfg.EcmaVersion,
		SourceType:    cfg.SourceType,
		JSX:           jsx,
		GlobalReturn:  globalReturn,
		ImpliedStrict: impliedStrict,
	})
	if perr != nil {
		return nil, unsupported("parse error: %v", perr)
	}
	sm := scope.Analyze(program, scope.Options{
		EcmaVersion:      cfg.EcmaVersion,
		SourceType:       cfg.SourceType,
		ChildVisitorKeys: ast.VisitorKeys,
		Fallback:         "iteration",
		Nodejs:           globalReturn,
		ImpliedStrict:    impliedStrict,
		IgnoreEval:       true,
		JSX:              jsx,
	})
	return source.New(body, program, hasBOM, sm), nil
}

// Verify is linter.verify(text, config, options): the messages, with the suppressed ones kept
// for SuppressedMessages.
func (l *Linter) Verify(text string, cfg *Config, opts Options) (msgs []*Message, err error) {
	defer recoverUnsupported(&err)
	problems, err := l.flatVerifyWithoutProcessors(text, cfg, opts)
	if err != nil {
		return nil, err
	}
	var messages, suppressed []*Message
	for _, p := range problems {
		if p.Suppressions != nil {
			suppressed = append(suppressed, p)
		} else {
			messages = append(messages, p)
		}
	}
	l.lastSuppressedMessages = suppressed
	return messages, nil
}

// numericSeverity is Config.getRuleNumericSeverity of a configured value.
func numericSeverity(v any) int {
	if a, ok := v.([]any); ok {
		if len(a) == 0 {
			return 0
		}
		v = a[0]
	}
	if s, ok := severityOf(v); ok {
		return s
	}
	if str, ok := v.(string); ok {
		if s, ok := severityOf(strings.ToLower(str)); ok {
			return s
		}
	}
	return 0
}

func ruleValueString(v any) string { return jsval.ToString(v) }

func (l *Linter) flatVerifyWithoutProcessors(text string, cfg *Config, opts Options) ([]*Message, error) {
	filename := normalizeFilename(opts.Filename)
	if filename == "" {
		filename = "<input>"
	}
	reportUnused := cfg.ReportUnusedDisableDirectives
	if reportUnused == "" {
		reportUnused = "off"
	}
	reportUnusedInline := cfg.ReportUnusedInlineConfigs
	if reportUnusedInline == "" {
		reportUnusedInline = "off"
	}

	sc, err := parseText(text, cfg)
	if err != nil {
		return nil, err
	}
	report := &fileReport{
		ruleMapper: func(id string) *rule.Rule {
			r, _ := cfg.getRuleDefinition(id)
			return r
		},
		sourceCode:   sc,
		disableFixes: opts.DisableFixes,
	}

	var globals []source.RawGlobal
	if cfg.Globals != nil {
		for _, k := range cfg.Globals.Keys() {
			globals = append(globals, source.RawGlobal{Name: k, Value: cfg.Globals.Value(k)})
		}
	}
	if msg, ok := sc.ApplyLanguageOptions(source.LanguageOptions{EcmaVersion: cfg.EcmaVersion, SourceType: cfg.SourceType, Globals: globals}); !ok {
		return nil, unsupported("invalid global: %s", msg)
	}

	// mergedInlineConfig.rules: id -> raw array (severity as written, then options)
	type inlineRule struct {
		id    string
		value []any
	}
	var mergedInline []inlineRule
	mergedHas := func(id string) bool {
		for _, r := range mergedInline {
			if r.id == id {
				return true
			}
		}
		return false
	}

	if opts.AllowInlineConfig {
		res, err := sc.ApplyInlineConfig()
		if err != nil {
			return nil, err
		}
		for _, p := range res.Problems {
			loc := p.Loc
			report.addFatal(lintingProblem{Message: p.Message, HasMessage: true, Loc: &loc})
		}
		for _, ic := range res.Configs {
			loc := ic.Loc
			for _, ruleID := range ic.Rules.Keys() {
				ruleValue := ic.Rules.Value(ruleID)
				def, defined := cfg.getRuleDefinition(ruleID)
				if !defined {
					report.addError(lintingProblem{RuleID: ruleID, Loc: &loc})
					continue
				}
				if mergedHas(ruleID) {
					report.addError(lintingProblem{Message: `Rule "` + ruleID + `" is already configured by another configuration comment in the preceding code. This configuration is ignored.`, HasMessage: true, Loc: &loc})
					continue
				}
				ruleOptionsInline := asArray(ruleValue)
				ruleOptions := ruleOptionsInline
				if len(ruleOptions) == 0 {
					return nil, unsupported("empty inline rule config")
				}
				if _, ok := severityOf(ruleOptions[0]); !ok {
					// assertIsRuleSeverity -> InvalidRuleSeverityError
					base := `Expected severity of "off", 0, "warn", 1, "error", or 2. You passed "` + ruleValueString(ruleValue) + `".`
					report.addError(lintingProblem{RuleID: ruleID, Message: "Inline configuration for rule \"" + ruleID + "\" is invalid:\n\t" + base + "\n", HasMessage: true, Loc: &loc})
					continue
				}
				shouldValidate := true
				existing := cfg.ruleIndex(ruleID)
				if len(ruleOptions) == 1 && existing >= 0 {
					ex := cfg.Rules[existing]
					ruleOptions = append([]any{ruleOptions[0]}, ex.Options...)
					if ex.Severity > 0 {
						shouldValidate = false
					}
				} else {
					var defaults []any
					if def != nil {
						defaults = defaultOptionsCopy(ruleID, def)
					} else if len(ruleOptions) > 1 {
						return nil, unsupported("inline options for unported rule %s", ruleID)
					}
					merged := deepMergeArrays(defaults, jsval.DeepCopy(ruleOptions[1:]).([]any))
					if len(merged) > 0 {
						ruleOptions = append([]any{ruleOptions[0]}, merged...)
					}
				}
				if reportUnusedInline != "off" {
					addProblemIfSameSeverityAndOptions(cfg, loc, report, ruleID, ruleOptions, ruleOptionsInline, reportUnusedInline)
				}
				if shouldValidate {
					sev, _ := severityOf(ruleOptions[0])
					isZero := false
					if f, ok := jsval.Num(ruleOptions[0]); ok && f == 0 {
						isZero = true
					}
					if !isZero {
						if def == nil {
							if sev != 0 || len(ruleOptions) > 1 {
								return nil, unsupported("inline config enables unported rule %s", ruleID)
							}
						} else if errs := validateRuleOptions(ruleID, def, ruleOptions[1:]); errs != nil {
							base := jsval.Trim(formatAjvErrors(errs))
							report.addError(lintingProblem{RuleID: ruleID, Message: "Inline configuration for rule \"" + ruleID + "\" is invalid:\n\t" + base + "\n", HasMessage: true, Loc: &loc})
							continue
						}
					}
				}
				mergedInline = append(mergedInline, inlineRule{ruleID, ruleOptions})
			}
		}
	}

	var commentDirectives []*disableDirective
	if opts.AllowInlineConfig {
		dd := sc.GetDisableDirectives()
		for _, p := range dd.Problems {
			loc := p.Loc
			report.addError(lintingProblem{Message: p.Message, HasMessage: true, Loc: &loc})
		}
		for _, d := range dd.Directives {
			list, err := createDisableDirectives(d, func(id string) (bool, error) {
				_, defined := cfg.getRuleDefinition(id)
				return defined, nil
			}, report)
			if err != nil {
				return nil, err
			}
			commentDirectives = append(commentDirectives, list...)
		}
	}

	// configuredRules = Object.assign({}, config.rules, mergedInlineConfig.rules)
	type configured struct {
		id       string
		severity int
		options  []any
	}
	var configuredRules []configured
	for _, r := range cfg.Rules {
		configuredRules = append(configuredRules, configured{r.ID, r.Severity, r.Options})
	}
	for _, ir := range mergedInline {
		c := configured{ir.id, numericSeverity(ir.value), append([]any(nil), ir.value[1:]...)}
		found := false
		for i := range configuredRules {
			if configuredRules[i].id == ir.id {
				configuredRules[i] = c
				found = true
				break
			}
		}
		if !found {
			configuredRules = append(configuredRules, c)
		}
	}

	sc.Finalize()

	// runRules
	v := newVisitor()
	steps := sc.Traverse()
	lo := rule.LanguageOptions{EcmaVersion: cfg.EcmaVersion, SourceType: cfg.SourceType, ParserOptions: cfg.ParserOptions, Globals: cfg.Globals}
	physical := opts.PhysicalFilename
	if physical == "" {
		physical = filename
	}
	for _, cr := range configuredRules {
		if cr.severity == 0 {
			continue
		}
		if opts.RuleFilter != nil && !opts.RuleFilter(cr.id, cr.severity) {
			continue
		}
		def, defined := cfg.getRuleDefinition(cr.id)
		if !defined {
			report.addError(lintingProblem{RuleID: cr.id})
			continue
		}
		if def == nil {
			return nil, unsupported("rule not ported: %s", cr.id)
		}
		id, severity := cr.id, cr.severity
		ctx := rule.NewContext(id, cr.options, func(d rule.Descriptor) {
			problem := report.addRuleMessage(id, severity, d)
			if problem.Fix != nil && def.Meta.Fixable == "" {
				rule.Bail("Fixable rules must set the `meta.fixable` property")
			}
			if problem.Suggestions != nil && !def.Meta.HasSuggestions {
				rule.Bail("Rules with suggestions must set the `meta.hasSuggestions` property to `true`.")
			}
		})
		ctx.Settings = jsval.NewObject()
		ctx.SourceCode = sc
		ctx.Filename = filename
		ctx.PhysicalFilename = physical
		ctx.Cwd = l.cwd
		ctx.LanguageOptions = lo
		listeners := def.Create(ctx)
		if listeners == nil {
			return nil, unsupported("create() for %s did not return an object", id)
		}
		// Go maps have no order; the order of names only matters for equal selectors across
		// rules (rule order) and the sort below is total, so any order within a rule is fine.
		for selector, fn := range listeners {
			v.add(selector, fn)
		}
	}
	traverseSync(steps, v)

	problems := report.messages
	sortMessages(problems)

	rulesToIgnore := map[string]bool{}
	if opts.RuleFilter != nil {
		for _, cr := range configuredRules {
			if cr.severity == 0 {
				continue
			}
			if !opts.RuleFilter(cr.id, cr.severity) {
				rulesToIgnore[cr.id] = true
			}
		}
		if len(rulesToIgnore) > 0 {
			rulesToIgnore[ruleKey("", true)] = true
		}
	}
	return applyDisableDirectives(sc, commentDirectives, opts.DisableFixes, problems, reportUnused, rulesToIgnore), nil
}

// addProblemIfSameSeverityAndOptions is addProblemIfSameSeverityAndOptions.
func addProblemIfSameSeverityAndOptions(cfg *Config, loc ast.SourceLocation, report *fileReport, ruleID string, ruleOptions, ruleOptionsInline []any, severity string) {
	idx := cfg.ruleIndex(ruleID)
	existingSeverity := "off"
	var existingOptions []any
	existingLen := 1
	if idx >= 0 {
		existingSeverity, _ = NormalizeSeverityToString(float64(cfg.Rules[idx].Severity))
		existingOptions = cfg.Rules[idx].Options
		existingLen = 1 + len(existingOptions)
	}
	inlineSeverity, ok := NormalizeSeverityToString(ruleOptions[0])
	if !ok {
		rule.Bail("Invalid severity value")
	}
	if existingSeverity != inlineSeverity {
		return
	}
	already := "is not enabled so can't be turned off"
	if idx >= 0 {
		already = "is already configured to '" + existingSeverity + "'"
	}
	var message string
	if (existingLen == 1 && len(ruleOptions) == 1) || existingSeverity == "off" {
		message = "Unused inline config ('" + ruleID + "' " + already + ")."
	} else if !containsDifferentProperty(ruleOptions[1:], existingOptions) {
		if len(ruleOptionsInline) == 1 {
			message = "Unused inline config ('" + ruleID + "' " + already + ")."
		} else {
			message = "Unused inline config ('" + ruleID + "' " + already + " with the same options)."
		}
	}
	if message != "" {
		l := loc
		switch normalizeSeverityToNumber(severity) {
		case 1:
			report.addWarning(lintingProblem{Message: message, HasMessage: true, Loc: &l})
		case 2:
			report.addError(lintingProblem{Message: message, HasMessage: true, Loc: &l})
		}
	}
}

// FixReport is verifyAndFix's result.
type FixReport struct {
	Fixed    bool
	Messages []*Message
	Output   string
}

// MaxAutofixPasses is MAX_AUTOFIX_PASSES.
const MaxAutofixPasses = 10

// VerifyAndFix is linter.verifyAndFix(text, config, options).
func (l *Linter) VerifyAndFix(text string, cfg *Config, opts Options) (*FixReport, error) {
	var messages []*Message
	var fixedResult fixResult
	fixed := false
	passNumber := 0
	currentText := text
	var previousText, secondPreviousText string
	for {
		passNumber++
		var err error
		messages, err = l.Verify(currentText, cfg, opts)
		if err != nil {
			return nil, err
		}
		fixedResult = applyFixes(currentText, messages, opts.Fix, opts.FixOff)
		if len(messages) == 1 && messages[0].Fatal {
			break
		}
		fixed = fixed || fixedResult.fixed
		secondPreviousText = previousText
		previousText = currentText
		currentText = fixedResult.output
		if passNumber > 1 && currentText == secondPreviousText {
			// ESLint emits a circular-fixes warning on stderr (with the process id).
			return nil, unsupported("circular fixes")
		}
		if !(fixedResult.fixed && passNumber < MaxAutofixPasses) {
			break
		}
	}
	if fixedResult.fixed {
		var err error
		fixedResult.messages, err = l.Verify(currentText, cfg, opts)
		if err != nil {
			return nil, err
		}
	}
	return &FixReport{Fixed: fixed, Messages: fixedResult.messages, Output: currentText}, nil
}
