// Package rules holds the ported ESLint 10.15.0 core rules (lib/rules/<name>.js ->
// rules/<name_with_underscores>.go) and the shared helpers of lib/rules/utils.
package rules

import "eslintgo/rule"

// Registry is name -> rule for every ported rule. Each rule file adds itself from an init
// function with register, so rule files can be added without editing this one.
var Registry = map[string]*rule.Rule{}

func register(name string, r *rule.Rule) {
	if _, dup := Registry[name]; dup {
		panic("rules: " + name + " registered twice")
	}
	Registry[name] = r
}
