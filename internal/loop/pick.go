package loop

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/profile"
)

// Pick is the function `go` ports, and why.
type Pick struct {
	Function string        `json:"function"`
	File     string        `json:"file"`
	Line     int           `json:"line"`
	TotalPct profile.Float `json:"total_pct"`
	// Batch is the `function:param` the profile advises batching; `bridge --batch` is not built
	// in go-anything yet, so the function is bridged alone and the plan says so.
	Batch *string `json:"batch,omitempty"`
	// Caller is the caller that spends the most time in it: its name and `file:line`.
	Caller *[2]string `json:"caller,omitempty"`
	Why    string     `json:"why"`
}

// batchBuilt says whether `bridge` can bridge a batch (`--batch function:param`). It is not built
// in go-anything yet (rust-anything's codegen_batch); until it is, `go` bridges the function
// alone and says in its plan what it would have batched.
const batchBuilt = false

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func crosses(h *profile.Hot) bool {
	return h.Unit != nil && h.Portable && h.JSOnly == nil && h.Exported && len(h.Params) > 0
}

func eligible(h *profile.Hot) bool { return crosses(h) && !h.MostlyWaits() }

// choose is the function to port: the first hot one (most time, so the outermost loop) that is
// exported by a portable unit, can cross the bridge, and takes arguments to record; or the one
// named by `--function`.
func choose(r *profile.Report, function string) (*Pick, error) {
	if function == "" && float64(r.ChildPct) >= 50 {
		if summary := r.ChildSummary(); summary != "" {
			anyway := ""
			for i := range r.Hot {
				if eligible(&r.Hot[i]) {
					anyway = " To port a function anyway, name it with `--function`."
					break
				}
			}
			return nil, fmt.Errorf("%s %s%s", summary, profile.ChildAdvice, anyway)
		}
	}
	var hot *profile.Hot
	if function != "" {
		for i := range r.Hot {
			if r.Hot[i].Name == function && eligible(&r.Hot[i]) {
				hot = &r.Hot[i]
				break
			}
		}
		if hot == nil {
			for i := range r.Hot {
				if r.Hot[i].Name == function {
					hot = &r.Hot[i]
					break
				}
			}
		}
		if hot == nil {
			return nil, fmt.Errorf("`%s` is not among the hot functions of this run (see `%s profile`)", function, core.Name)
		}
	} else {
		for i := range r.Hot {
			if eligible(&r.Hot[i]) {
				hot = &r.Hot[i]
				break
			}
		}
		if hot == nil {
			if len(r.Hot) == 0 {
				return nil, fmt.Errorf("no hot function to port: the profile found no significant time in the repository's own code. Try a workload that spends more time in that code.")
			}
			for i := range r.Hot {
				if crosses(&r.Hot[i]) && r.Hot[i].MostlyWaits() {
					summary := ""
					if s := r.ChildSummary(); s != "" {
						summary = " " + s
					}
					return nil, fmt.Errorf("no hot function to port: the ones that could cross the bridge mostly wait on child processes.%s %s", summary, profile.ChildAdvice)
				}
			}
			return nil, fmt.Errorf("no hot function to port: none of the %s is exported by a portable unit, can cross the bridge and takes arguments. `%s profile` shows why.",
				count(len(r.Hot), "hot function"), core.Name)
		}
	}
	if !eligible(hot) {
		switch {
		case hot.JSOnly != nil:
			return nil, fmt.Errorf("`%s` cannot be bridged: `bridge` keeps it in %s: %s", hot.Name, r.Language.DisplayName(), *hot.JSOnly)
		case hot.MostlyWaits():
			return nil, fmt.Errorf("`%s` spends %.0f%% of its time waiting on child processes. %s", hot.Name, float64(*hot.ChildPct), profile.ChildAdvice)
		}
		return nil, fmt.Errorf("`%s` cannot be bridged: %s", hot.Name, hot.Advice)
	}
	p := &Pick{Function: hot.Name, File: hot.File, Line: hot.Line, TotalPct: hot.TotalPct, Batch: hot.Batch}
	if len(hot.Callers) > 0 {
		c := hot.Callers[0]
		p.Caller = &[2]string{c.Name, fmt.Sprintf("%s:%d", c.File, c.Line)}
	}
	switch {
	case hot.Batch != nil && batchBuilt:
		p.Why = fmt.Sprintf("%.0f%% of the run; called in a loop by `%s`, so it is bridged with `--batch %s`", float64(hot.TotalPct), callerName(p), *hot.Batch)
	case hot.Batch != nil:
		p.Why = fmt.Sprintf("%.0f%% of the run; called in a loop by `%s`, which `profile` would bridge with `--batch %s`: batches are not built in %s yet, so it is bridged alone",
			float64(hot.TotalPct), callerName(p), *hot.Batch, core.Name)
	default:
		p.Why = fmt.Sprintf("%.0f%% of the run, the outermost portable function", float64(hot.TotalPct))
	}
	return p, nil
}

func callerName(p *Pick) string {
	if p.Caller == nil {
		return "its caller"
	}
	return p.Caller[0]
}

// ModuleName is the port module `go` makes for a function: `fuzzyScore` gets `fuzzy-score-go`.
func ModuleName(function string) string {
	var b strings.Builder
	prev := rune(0)
	for _, r := range function {
		switch {
		case unicode.IsUpper(r):
			if prev != 0 && (unicode.IsLower(prev) || unicode.IsDigit(prev)) {
				b.WriteByte('-')
			}
			b.WriteRune(unicode.ToLower(r))
		case r == '_' || r == '-':
			if prev != 0 && prev != '_' && prev != '-' {
				b.WriteByte('-')
			}
		default:
			b.WriteRune(r)
		}
		prev = r
	}
	return strings.Trim(b.String(), "-") + core.ModuleSuffix
}
