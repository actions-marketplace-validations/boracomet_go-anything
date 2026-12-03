// Ports eslint/lib/cli.js's execute on the stdin path (ESLint 10.15.0), with
// lib/shared/translate-cli-options.js, the parts of lib/eslint/eslint.js (lintText,
// getErrorResults, processLintReport) and lib/eslint/eslint-helpers.js (verifyText,
// getFixerForFixTypes, createIgnoreResult's conditions) it runs, lib/config/default-config.js
// and lib/shared/message-counts.js, and bin/eslint.js's stdin reading and exit code.

// Package cli answers `eslint --no-config-lookup ... --stdin` runs as ESLint does, or says
// it does not (an *Unsupported error: the run goes to ESLint).
package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"eslintgo/jsval"
	"eslintgo/linter"
	"eslintgo/rule"
	"eslintgo/rules"
	_ "eslintgo/rules/all"
)

// Result is what the process prints and its exit code.
type Result struct {
	Stdout string
	Stderr string
	Code   int
}

// Unsupported is the error for a run this port does not answer.
type Unsupported = rule.Unsupported

func unsupported(format string, args ...any) error {
	return &Unsupported{Reason: fmt.Sprintf(format, args...)}
}

// supportedOptions are the options this port answers; any other on the command line is
// Unsupported.
var supportedOptions = map[string]bool{
	"config-lookup": true, "global": true, "parser-options": true, "rule": true,
	"fix-dry-run": true, "fix-type": true, "stdin": true, "stdin-filename": true, "quiet": true,
	"max-warnings": true, "format": true, "color": true, "inline-config": true,
	"report-unused-disable-directives": true, "report-unused-disable-directives-severity": true,
	"report-unused-inline-configs": true, "exit-on-fatal-error": true,
}

// Run is cli.execute(argv, stdin) as bin/eslint.js runs it in cwd: args are the arguments
// after `eslint`.
func Run(args []string, stdin string, cwd string) (res Result, err error) {
	defer func() {
		if r := recover(); r != nil {
			if u, ok := r.(*Unsupported); ok {
				err = u
				return
			}
			err = unsupported("panic: %v", r)
		}
		if err == nil {
			// Node writes a string to stdout and stderr as UTF-8 with every lone surrogate
			// replaced by U+FFFD; the port's strings keep them as WTF-8.
			res.Stdout = wellFormed(res.Stdout)
			res.Stderr = wellFormed(res.Stderr)
		}
	}()
	for _, a := range args {
		switch a {
		case "--debug", "--init", "--mcp":
			return Result{}, unsupported("option %s", a)
		}
	}
	hasStdin := false
	for _, a := range args {
		if a == "--stdin" {
			hasStdin = true
		}
	}
	if !hasStdin {
		return Result{}, unsupported("not a --stdin run")
	}
	if !utf8.ValidString(stdin) {
		return Result{}, unsupported("stdin is not UTF-8")
	}
	opts, perr := parseArgs(args)
	if perr != nil {
		return Result{}, unsupported("options: %v", perr)
	}
	for name := range opts.set {
		if !supportedOptions[name] {
			return Result{}, unsupported("option --%s", name)
		}
	}
	if len(opts.positional) > 0 {
		return Result{}, unsupported("file arguments")
	}
	if jsval.Truthy(opts.get("config-lookup")) {
		return Result{}, unsupported("config lookup")
	}
	if !jsval.Truthy(opts.get("stdin")) {
		return Result{}, unsupported("--stdin off")
	}
	fixDryRun := jsval.Truthy(opts.get("fix-dry-run"))
	quiet := jsval.Truthy(opts.get("quiet"))
	maxWarnings, _ := jsval.Num(opts.get("max-warnings"))
	format, _ := opts.get("format").(string)
	if format != "json" && format != "stylish" {
		return Result{}, unsupported("format %q", format)
	}

	// cli.execute's checks (the fix-type one prints and exits 2).
	fixType := opts.get("fix-type")
	if !jsval.IsUndefined(fixType) && !fixDryRun {
		return Result{Stderr: "The --fix-type option requires either --fix or --fix-dry-run.\n", Code: 2}, nil
	}
	reportUnusedDD := opts.get("report-unused-disable-directives")
	reportUnusedDDSev := opts.get("report-unused-disable-directives-severity")
	if jsval.Truthy(reportUnusedDD) && !jsval.IsUndefined(reportUnusedDDSev) {
		return Result{Stderr: "The --report-unused-disable-directives option and the --report-unused-disable-directives-severity option cannot be used together.\n", Code: 2}, nil
	}

	// ESLint's constructor validates fixTypes.
	var fixTypes map[string]bool
	if !jsval.IsUndefined(fixType) {
		list, ok := fixType.([]any)
		if !ok {
			return Result{}, unsupported("fix-type value")
		}
		fixTypes = map[string]bool{}
		for _, t := range list {
			s, _ := t.(string)
			switch s {
			case "directive", "problem", "suggestion", "layout":
				fixTypes[s] = true
			default:
				return Result{}, unsupported("invalid fix type")
			}
		}
	}

	// lintText: the file name and its config.
	filePath, hasFilePath := opts.get("stdin-filename").(string)
	if hasFilePath && filePath == "" {
		return Result{}, unsupported("empty --stdin-filename")
	}
	name := "__placeholder__.js"
	if hasFilePath {
		name = filePath
	}
	resolved := filepath.Join(cwd, name)
	if filepath.IsAbs(name) {
		resolved = filepath.Clean(name)
	}
	rel, rerr := filepath.Rel(cwd, resolved)
	if rerr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == "." {
		return Result{}, unsupported("file outside the working directory")
	}
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		if strings.HasPrefix(seg, ".") || seg == "node_modules" {
			return Result{}, unsupported("dot or node_modules path")
		}
	}
	ext := filepath.Ext(resolved)
	cfg := &linter.Config{Registry: rules.Registry, EcmaVersion: 2026}
	switch ext {
	case ".js", ".mjs":
		cfg.SourceType = "module"
	case ".cjs":
		cfg.SourceType = "commonjs"
	default:
		return Result{}, unsupported("file extension %q", ext)
	}

	// translateOptions: languageOptions.
	if g := opts.get("global"); !jsval.IsUndefined(g) {
		globals := jsval.NewObject()
		for _, n := range g.([]any) {
			s := n.(string)
			if strings.HasSuffix(s, ":true") {
				globals.Set(s[:len(s)-5], "writable")
			} else {
				globals.Set(s, "readonly")
			}
		}
		cfg.Globals = globals
	}
	parserOptions := jsval.NewObject()
	if po := opts.get("parser-options"); !jsval.IsUndefined(po) {
		obj, ok := po.(*jsval.Object)
		if !ok {
			return Result{}, unsupported("parser options")
		}
		for _, k := range obj.Keys() {
			if k != "ecmaFeatures" {
				return Result{}, unsupported("parser option %s", k)
			}
			ef, ok := obj.Value(k).(*jsval.Object)
			if !ok {
				return Result{}, unsupported("ecmaFeatures")
			}
			for _, f := range ef.Keys() {
				if _, isBool := ef.Value(f).(bool); !isBool || (f != "jsx" && f != "globalReturn") {
					return Result{}, unsupported("ecmaFeatures.%s", f)
				}
			}
			parserOptions.Set(k, ef.Clone())
		}
	}
	// languages/js normalizeLanguageOptions
	parserOptions.Set("sourceType", cfg.SourceType)
	if cfg.SourceType == "module" {
		if ef, ok := parserOptions.Value("ecmaFeatures").(*jsval.Object); ok && jsval.Truthy(ef.Value("globalReturn")) {
			ef.Set("globalReturn", false)
		}
	}
	cfg.ParserOptions = parserOptions

	// linterOptions
	cfg.ReportUnusedDisableDirectives = "warn" // default config: reportUnusedDisableDirectives: 1
	if jsval.Truthy(reportUnusedDD) {
		cfg.ReportUnusedDisableDirectives = "error"
	} else if !jsval.IsUndefined(reportUnusedDDSev) {
		s, ok := linter.NormalizeSeverityToString(reportUnusedDDSev)
		if !ok {
			return Result{}, unsupported("severity")
		}
		cfg.ReportUnusedDisableDirectives = s
	}
	cfg.ReportUnusedInlineConfigs = "off"
	if v := opts.get("report-unused-inline-configs"); !jsval.IsUndefined(v) {
		s, ok := linter.NormalizeSeverityToString(v)
		if !ok {
			return Result{}, unsupported("severity")
		}
		cfg.ReportUnusedInlineConfigs = s
	}

	// rules
	if r := opts.get("rule"); !jsval.IsUndefined(r) {
		obj, ok := r.(*jsval.Object)
		if !ok {
			return Result{}, unsupported("rule value")
		}
		for _, id := range obj.Keys() {
			if id == "__proto__" {
				return Result{}, unsupported("__proto__ rule")
			}
			setting, err := linter.NormalizeRule(id, obj.Value(id), rules.Registry)
			if err != nil {
				return Result{}, err
			}
			if setting.Severity > 0 {
				if def := rules.Registry[id]; def.Meta.Deprecated != "" || len(def.Meta.ReplacedBy) > 0 {
					return Result{}, unsupported("deprecated rule %s", id)
				}
			}
			cfg.Rules = append(cfg.Rules, setting)
		}
	}

	// ruleFilter, fix
	var ruleFilter func(string, int) bool
	if quiet && maxWarnings == -1 {
		ruleFilter = func(_ string, severity int) bool { return severity == 2 }
	}
	lopts := linter.Options{
		AllowInlineConfig: jsval.Truthy(opts.get("inline-config")),
		RuleFilter:        ruleFilter,
	}
	if hasFilePath {
		lopts.Filename = resolved
	} else {
		lopts.Filename = filepath.Join(cwd, "__placeholder__.js")
	}
	if !fixDryRun {
		lopts.FixOff = true
	} else {
		var fix func(*linter.Message) bool
		if quiet {
			fix = func(m *linter.Message) bool { return m.Severity == 2 }
		}
		if fixTypes != nil {
			orig := fix
			fix = func(m *linter.Message) bool {
				// shouldMessageBeFixed
				ok := false
				if m.RuleID == "" {
					ok = fixTypes["directive"]
				} else if def := rules.Registry[m.RuleID]; def != nil {
					ok = fixTypes[def.Meta.Type]
				}
				return ok && (orig == nil || orig(m))
			}
		}
		lopts.Fix = fix
	}

	l := linter.New(cwd)
	fr, verr := l.VerifyAndFix(stdin, cfg, lopts)
	if verr != nil {
		var u *Unsupported
		if errors.As(verr, &u) {
			return Result{}, u
		}
		return Result{}, verr
	}
	result := &LintResult{Messages: fr.Messages, SuppressedMessages: l.SuppressedMessages()}
	if result.Messages == nil {
		result.Messages = []*linter.Message{}
	}
	if hasFilePath {
		result.FilePath = resolved
	} else {
		result.FilePath = "<text>"
	}
	for _, m := range result.Messages {
		if m.Fatal || m.Severity == 2 {
			result.ErrorCount++
			if m.Fatal {
				result.FatalErrorCount++
			}
			if m.Fix != nil {
				result.FixableErrorCount++
			}
		} else {
			result.WarningCount++
			if m.Fix != nil {
				result.FixableWarningCount++
			}
		}
	}
	if fr.Fixed {
		out := fr.Output
		result.Output = &out
	}
	if result.ErrorCount+result.WarningCount > 0 && result.Output == nil {
		src := stdin
		result.Source = &src
	}

	results := []*LintResult{result}
	resultsToPrint := results
	if quiet {
		resultsToPrint = getErrorResults(results)
	}
	errorCount, fatalErrorCount, warningCount := result.ErrorCount, result.FatalErrorCount, result.WarningCount
	tooManyWarnings := maxWarnings >= 0 && float64(warningCount) > maxWarnings

	var color *bool
	if c, ok := opts.get("color").(bool); ok {
		color = &c
	}
	var output string
	if format == "json" {
		output = formatJSON(resultsToPrint)
	} else {
		output = formatStylish(resultsToPrint, color)
	}
	var res2 Result
	if output != "" {
		res2.Stdout = output + "\n"
	}
	if errorCount == 0 && tooManyWarnings {
		res2.Stderr += "ESLint found too many warnings (maximum: " + jsval.NumberToString(maxWarnings) + ").\n"
	}
	if jsval.Truthy(opts.get("exit-on-fatal-error")) && fatalErrorCount > 0 {
		res2.Code = 2
		return res2, nil
	}
	if errorCount > 0 || tooManyWarnings {
		res2.Code = 1
	}
	return res2, nil
}

// getErrorResults is ESLint.getErrorResults.
func getErrorResults(results []*LintResult) []*LintResult {
	var filtered []*LintResult
	for _, r := range results {
		var msgs, sup []*linter.Message
		for _, m := range r.Messages {
			if m.Severity == 2 {
				msgs = append(msgs, m)
			}
		}
		for _, m := range r.SuppressedMessages {
			if m.Severity == 2 {
				sup = append(sup, m)
			}
		}
		if len(msgs) > 0 {
			c := *r
			c.Messages = msgs
			c.SuppressedMessages = sup
			c.ErrorCount = len(msgs)
			c.WarningCount = 0
			c.FixableWarningCount = 0
			filtered = append(filtered, &c)
		}
	}
	return filtered
}

// wellFormed replaces each WTF-8 lone surrogate (ED A0..BF xx) with U+FFFD.
func wellFormed(s string) string {
	i := strings.Index(s, "\xed")
	if i < 0 {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0xED && i+2 < len(s) && s[i+1] >= 0xA0 && s[i+1] <= 0xBF {
			b.WriteString("\uFFFD")
			i += 2
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
