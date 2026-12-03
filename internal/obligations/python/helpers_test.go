package python

// The helpers of the reference's `python/tests.rs`, shared by the tests of every detector file:
// small snippets run through the detector and read back as lists of strings.

import (
	"fmt"
	"sort"

	"github.com/boracomet/go-anything/internal/obligations"
)

func run(source string) obligations.Surface { return surface("app.py", source) }

// found is the items found for a family, `scope/name`, sorted.
func found(source string, family obligations.Family) []string {
	out := []string{}
	for _, f := range run(source).Found {
		if f.Family != family {
			continue
		}
		if f.Scope != "" {
			out = append(out, f.Scope+"/"+f.Name)
		} else {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

// unresolved is the reasons of the unenumerated sites of a family, sorted.
func unresolved(source string, family obligations.Family) []string {
	out := []string{}
	for _, u := range run(source).Unresolved {
		if u.Family == family {
			out = append(out, u.Reason)
		}
	}
	sort.Strings(out)
	return out
}

// detail is the detail of the first item of a family with that name, and whether it has one.
func detail(source string, family obligations.Family, name string) (string, bool) {
	for _, f := range run(source).Found {
		if f.Family == family && f.Name == name {
			return f.Detail, f.Detail != ""
		}
	}
	return "", false
}

// sites are every unenumerated site, as `family reason`, sorted.
func sites(source string) []string {
	out := []string{}
	for _, u := range run(source).Unresolved {
		out = append(out, fmt.Sprintf("%s %s", u.Family, u.Reason))
	}
	sort.Strings(out)
	return out
}

// unknown is the packages nothing classifies, with the line of their first import.
func unknown(source string) []string {
	out := []string{}
	for _, p := range run(source).UnknownPackages {
		out = append(out, fmt.Sprintf("%s:%d", p.Package, p.Line))
	}
	return out
}

func none() []string { return []string{} }
