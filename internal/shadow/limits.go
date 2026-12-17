package shadow

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

// Limits bound what the shadow compares (rust-anything's `shadow --sample`, `--until` and
// `--side-effects`). They exist for TS/JS and Python shadows; the zero value compares every call.
type Limits struct {
	// Sample is the share of calls compared, above 0 and at most 1; 0 means every call. The
	// others run on the original alone.
	Sample float64
	// Until is the last UTC day compared, YYYY-MM-DD; after it the original runs alone.
	Until string
	// SideEffects names exports or classes that write, send or charge: the original runs alone
	// for them and the port is never called, so nothing happens twice.
	SideEffects []string
}

func (l Limits) zero() bool { return l.Sample == 0 && l.Until == "" && len(l.SideEffects) == 0 }

// resolved is Limits checked against the unit and turned into what the templates hold.
type resolved struct {
	sample, until string // "" when not limited: epoch seconds for until
	side          []string
}

// resolve validates the limits. A side-effect name that is no export or class is refused: a typo
// there would leave a side effect running twice.
func (l Limits) resolve(m *core.Manifest, now time.Time) (resolved, error) {
	var r resolved
	if l.Sample != 0 {
		if math.IsNaN(l.Sample) || l.Sample <= 0 || l.Sample > 1 {
			return r, fmt.Errorf("`--sample` is a share above 0 and at most 1, not %v", l.Sample)
		}
		r.sample = strconv.FormatFloat(l.Sample, 'g', -1, 64)
	}
	if l.Until != "" {
		day, err := time.Parse("2006-01-02", l.Until)
		if err != nil {
			return r, fmt.Errorf("`--until` is a UTC day as YYYY-MM-DD, not %q", l.Until)
		}
		end := day.AddDate(0, 0, 1) // the end of that day is the start of the next
		if !end.After(now) {
			return r, fmt.Errorf("`--until %s` is already past: the shadow would never compare a call", l.Until)
		}
		r.until = strconv.FormatInt(end.Unix(), 10)
	}
	known := map[string]bool{}
	var names []string
	for _, e := range m.Exports {
		known[e.Name] = true
		names = append(names, e.Name)
	}
	for _, c := range m.Classes {
		known[c.Name] = true
		names = append(names, c.Name)
	}
	for _, n := range l.SideEffects {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		if !known[n] {
			sort.Strings(names)
			return r, fmt.Errorf("`--side-effects %s` names no export or class of %s (it has: %s)", n, m.Unit, strings.Join(names, ", "))
		}
		r.side = append(r.side, n)
	}
	return r, nil
}

// python and ts are the values the two templates are filled with.
func (r resolved) python() (sample, until, side string) {
	sample, until, side = r.sample, r.until, "set()"
	if sample == "" {
		sample = "None"
	}
	if until == "" {
		until = "None"
	}
	if len(r.side) > 0 {
		side = "{" + strings.Join(quoteAll(r.side, strconv.Quote), ", ") + "}"
	}
	return sample, until, side
}

func (r resolved) ts() (sample, until, side string) {
	sample, until = r.sample, r.until
	if sample == "" {
		sample = "null"
	}
	if until == "" {
		until = "null"
	} else {
		until += "000" // epoch milliseconds
	}
	return sample, until, jsonList(r.side)
}

// refuse is the error of a language whose shadow has no limits.
func (l Limits) refuse(lang core.Lang) error {
	if l.zero() {
		return nil
	}
	return fmt.Errorf("`--sample`, `--until` and `--side-effects` are for TS/JS and Python shadows; the %s shadow compares every call", lang.DisplayName())
}
