package cases

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// Dropped is one case `--minimize` finds redundant.
type Dropped struct {
	Line     int    `json:"line"`
	Function string `json:"fn"`
	Reason   string `json:"reason"`
	SameAs   int    `json:"same_as"`
	Source   string `json:"source"`
}

// Minimized is the answer of `cases --minimize`.
type Minimized struct {
	File    string    `json:"file"`
	Cases   int       `json:"cases"`
	Kept    int       `json:"kept"`
	Dropped []Dropped `json:"dropped"`
	Written bool      `json:"written"`
}

// identity is the line without its source and module members: two lines with the same identity
// record the same call with the same outcome. Key order and number spelling are kept as
// written, so two lines are only called equal when they are byte-identical in what they record.
func identity(v jsonv.Value) string {
	var keep []jsonv.Member
	for _, m := range v.Members() {
		if m.Key != "from" && m.Key != "module" {
			keep = append(keep, m)
		}
	}
	return jsonv.ObjectValue(keep...).String()
}

// Plan lists the lines that repeat an earlier line exactly. A recording of this port does not
// say which cases were generated, so no case is dropped for a similar shape.
func Plan(cs []Case) []Dropped {
	first := map[string]Case{}
	var out []Dropped
	for _, c := range cs {
		id := identity(c.Value)
		f, seen := first[id]
		if !seen {
			first[id] = c
			continue
		}
		name, _ := owner(c.Value)
		out = append(out, Dropped{Line: c.Line, Function: name, Reason: "exact duplicate", SameAs: f.Line, Source: SourceKind(c.Value)})
	}
	return out
}

// Minimize reports the duplicate cases of a recording and, with write, rewrites cases.jsonl
// without them (kept lines byte for byte) and refreshes the hash in recorded-from.json, so diff
// and gate still trust the recording.
func Minimize(moduleDir string, write bool) (*Minimized, error) {
	path := filepath.Join(moduleDir, core.CasesFile)
	if write {
		unlock, locked, err := recording.TryLockRecording(moduleDir)
		if err != nil {
			return nil, err
		}
		if !locked {
			return nil, fmt.Errorf("a recording is running in %s; try again when it is done", moduleDir)
		}
		defer unlock()
	}
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("no %s in %s (run `%s record` first)", core.CasesFile, moduleDir, core.Name)
	}
	cs, err := parse(path, text)
	if err != nil {
		return nil, err
	}
	m := &Minimized{File: path, Cases: len(cs), Dropped: Plan(cs)}
	if m.Dropped == nil {
		m.Dropped = []Dropped{}
	}
	m.Kept = m.Cases - len(m.Dropped)
	if write && len(m.Dropped) > 0 {
		gone := map[int]bool{}
		for _, d := range m.Dropped {
			gone[d.Line] = true
		}
		var out bytes.Buffer
		for i, line := range strings.Split(string(text), "\n") {
			if strings.TrimSpace(line) != "" && !gone[i+1] {
				out.WriteString(line + "\n")
			}
		}
		tmp := filepath.Join(moduleDir, fmt.Sprintf(".%s.minimize.%d.tmp", core.CasesFile, os.Getpid()))
		if err := os.WriteFile(tmp, out.Bytes(), 0o644); err != nil {
			return nil, err
		}
		if err := os.Rename(tmp, path); err != nil {
			return nil, err
		}
		if rf, err := recording.ReadRecordedFrom(moduleDir); err == nil {
			rf.Cases = m.Kept
			rf.CasesHash = recording.CasesHash(out.Bytes(), m.Kept)
			if err := recording.SaveRecordedFromRaw(moduleDir, rf); err != nil {
				return nil, err
			}
		}
		m.Written = true
	}
	return m, nil
}

// MinimizeText is the report of `cases --minimize`, largest functions first.
func MinimizeText(m *Minimized) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d of %d %s add nothing new\n", m.File, len(m.Dropped), m.Cases, noun(m.Cases))
	by := map[string][]Dropped{}
	for _, d := range m.Dropped {
		by[d.Function] = append(by[d.Function], d)
	}
	names := make([]string, 0, len(by))
	for n := range by {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if len(by[names[i]]) != len(by[names[j]]) {
			return len(by[names[i]]) > len(by[names[j]])
		}
		return names[i] < names[j]
	})
	for _, n := range names {
		list := by[n]
		fmt.Fprintf(&b, "\n%s: %d dropped\n", n, len(list))
		for i, d := range list {
			if i == 20 {
				fmt.Fprintf(&b, "  ... and %d more\n", len(list)-20)
				break
			}
			fmt.Fprintf(&b, "  line %d: %s, %s (same as line %d)\n", d.Line, d.Source, d.Reason, d.SameAs)
		}
	}
	switch {
	case m.Written:
		fmt.Fprintf(&b, "\nWrote %s: %d %s left. If the original keeps state between calls, record again instead: the cases left were recorded after the dropped ones ran.\n", core.CasesFile, m.Kept, noun(m.Kept))
	case len(m.Dropped) > 0:
		b.WriteString("\nNothing written: run again with --write to drop them.\n")
	}
	return b.String()
}
