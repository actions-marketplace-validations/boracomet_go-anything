package obligations

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/java"
	"github.com/boracomet/go-anything/internal/lang/kotlin"
)

// otherFacts are what a file of a language other than TS/JS and Python offers, as its plugin
// reads it: every exported function, a class without methods, and each method as `Class.method`
// (rust-anything's `other_facts`). Whether an export can cross the bridge does not matter here:
// a kept one is an obligation of the app too. Java and Kotlin are read file by file; the other
// plugins answer for the file as a unit, and a file they refuse offers nothing named.
func otherFacts(an lang.Analyzer, root, p string, data []byte) *fileFacts {
	out := &fileFacts{}
	if facts := an.Scan(p, string(data)); facts != nil {
		out.ParseErrors = facts.ParseErrors
	}
	add := func(name string, line int, detail string) {
		n := named{Name: name, Line: line}
		if detail != "" {
			d := detail
			n.Detail = &d
		}
		out.Named = append(out.Named, n)
	}
	switch an.Lang() {
	case core.LangJava:
		for _, f := range java.FileExports(p, data) {
			add(f.Name, f.Line, "")
		}
		return out
	case core.LangKotlin:
		fns, _ := kotlin.Read(p, data)
		for _, f := range fns {
			add(f.Name, f.Line, "")
		}
		return out
	}
	ux, err := an.Exports(root, p)
	if err != nil || ux == nil {
		return out
	}
	for _, e := range ux.Exports {
		add(e.Name, e.Line, "")
	}
	for _, c := range ux.Classes {
		if len(c.Methods) == 0 {
			add(c.Name, c.Line, "class")
		}
		for _, m := range c.Methods {
			add(c.Name+"."+strings.TrimPrefix(m.Name, c.Name+"."), m.Line, "")
		}
	}
	for _, k := range ux.Kept {
		detail := ""
		if strings.HasPrefix(k.Reason, "class: ") {
			detail = "class"
		}
		add(k.Name, k.Line, detail)
	}
	return out
}
