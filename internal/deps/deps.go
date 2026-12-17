// Package deps provides an offline catalog mapping common npm and PyPI dependencies to Go
// equivalents (standard library first) and concrete behavior differences that matter when porting.
package deps

import (
	"embed"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/core"
)

// Schema is the JSON report schema identifier for `go-anything deps --json`.
const Schema = core.Name + "/deps@1"

// Ecosystem identifies a source package registry.
type Ecosystem string

const (
	EcosystemNPM  Ecosystem = "npm"
	EcosystemPyPI Ecosystem = "pypi"
)

// Evidence levels for a behavior difference entry.
const (
	EvidenceRun        = "run"
	EvidenceUnverified = "unverified"
)

//go:embed catalog/*.toml
var catalogFS embed.FS

// GoOption is one Go package recommendation for a source dependency.
type GoOption struct {
	Pkg    string `toml:"pkg" json:"pkg"`
	Module string `toml:"module,omitempty" json:"module,omitempty"`
	Stdlib bool   `toml:"stdlib" json:"stdlib"`
	When   string `toml:"when" json:"when"`
}

// ModulePath returns the Go module path to verify for a third-party option, or empty for stdlib.
func (g GoOption) ModulePath() string {
	if g.Stdlib {
		return ""
	}
	if g.Module != "" {
		return g.Module
	}
	return g.Pkg
}

// Difference is one concrete Go behavior difference relevant when porting from this package.
type Difference struct {
	Note     string `toml:"note" json:"note"`
	Evidence string `toml:"evidence" json:"evidence"`
	Test     string `toml:"test,omitempty" json:"test,omitempty"`
}

// Entry is a catalog record for one npm or PyPI package.
type Entry struct {
	Ecosystem          Ecosystem    `toml:"-" json:"ecosystem"`
	Name               string       `toml:"name" json:"name"`
	Aliases            []string     `toml:"aliases,omitempty" json:"aliases,omitempty"`
	Category           string       `toml:"category" json:"category"`
	Summary            string       `toml:"summary" json:"summary"`
	NoDirectEquivalent bool         `toml:"no_direct_equivalent,omitempty" json:"no_direct_equivalent,omitempty"`
	Advice             string       `toml:"advice,omitempty" json:"advice,omitempty"`
	Go                 []GoOption   `toml:"go,omitempty" json:"go,omitempty"`
	Differences        []Difference `toml:"differences,omitempty" json:"differences,omitempty"`
	Pitfalls           []string     `toml:"pitfalls,omitempty" json:"pitfalls,omitempty"`
}

type catalogFile struct {
	Ecosystem string  `toml:"ecosystem"`
	Packages  []Entry `toml:"packages"`
}

// Catalog holds the loaded embedded package lookup tables.
type Catalog struct {
	entries []Entry
	byKey   map[Ecosystem]map[string]Entry
}

var (
	defaultOnce sync.Once
	defaultCat  *Catalog
	defaultErr  error
)

// Default returns the embedded catalog, loading it once.
func Default() (*Catalog, error) {
	defaultOnce.Do(func() {
		defaultCat, defaultErr = loadEmbedded()
	})
	return defaultCat, defaultErr
}

func loadEmbedded() (*Catalog, error) {
	files := []string{"catalog/npm.toml", "catalog/pypi.toml"}
	cat := &Catalog{
		byKey: map[Ecosystem]map[string]Entry{
			EcosystemNPM:  {},
			EcosystemPyPI: {},
		},
	}
	for _, path := range files {
		data, err := catalogFS.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", path, err)
		}
		var doc catalogFile
		if err := toml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", path, err)
		}
		eco, err := ParseEcosystem(doc.Ecosystem)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, e := range doc.Packages {
			e.Ecosystem = eco
			cat.entries = append(cat.entries, e)
			norm := NormalizeName(eco, e.Name)
			if _, dup := cat.byKey[eco][norm]; dup {
				return nil, fmt.Errorf("%s: duplicate package %q", path, e.Name)
			}
			cat.byKey[eco][norm] = e
			for _, alias := range e.Aliases {
				aNorm := NormalizeName(eco, alias)
				if _, dup := cat.byKey[eco][aNorm]; dup {
					return nil, fmt.Errorf("%s: duplicate alias %q for %q", path, alias, e.Name)
				}
				cat.byKey[eco][aNorm] = e
			}
		}
	}
	sort.Slice(cat.entries, func(i, j int) bool {
		if cat.entries[i].Ecosystem != cat.entries[j].Ecosystem {
			return cat.entries[i].Ecosystem < cat.entries[j].Ecosystem
		}
		return cat.entries[i].Name < cat.entries[j].Name
	})
	return cat, nil
}

// ParseEcosystem validates an ecosystem string ("npm" or "pypi").
func ParseEcosystem(s string) (Ecosystem, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(EcosystemNPM):
		return EcosystemNPM, nil
	case string(EcosystemPyPI):
		return EcosystemPyPI, nil
	default:
		return "", fmt.Errorf("invalid ecosystem %q (supported: npm, pypi)", s)
	}
}

// NormalizeName canonicalizes a package name for lookup in its ecosystem.
// PyPI follows PEP 503 (runs of '-', '_', '.' collapse to '-', lowercased).
func NormalizeName(eco Ecosystem, name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if eco == EcosystemPyPI {
		parts := strings.FieldsFunc(name, func(r rune) bool {
			return r == '-' || r == '_' || r == '.'
		})
		return strings.Join(parts, "-")
	}
	return name
}

// Lookup finds matching catalog entries for a package name.
// When ecosystem is empty, both npm and pypi are searched.
func (c *Catalog) Lookup(name string, ecosystem string) ([]Entry, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("package name is empty")
	}
	var ecos []Ecosystem
	if ecosystem != "" {
		eco, err := ParseEcosystem(ecosystem)
		if err != nil {
			return nil, err
		}
		ecos = []Ecosystem{eco}
	} else {
		ecos = []Ecosystem{EcosystemNPM, EcosystemPyPI}
	}
	var matches []Entry
	for _, eco := range ecos {
		norm := NormalizeName(eco, name)
		if e, ok := c.byKey[eco][norm]; ok {
			matches = append(matches, e)
		}
	}
	return matches, nil
}

// List returns all catalog entries, optionally filtered by ecosystem.
func (c *Catalog) List(ecosystem string) ([]Entry, error) {
	if ecosystem == "" {
		out := make([]Entry, len(c.entries))
		copy(out, c.entries)
		return out, nil
	}
	eco, err := ParseEcosystem(ecosystem)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, e := range c.entries {
		if e.Ecosystem == eco {
			out = append(out, e)
		}
	}
	return out, nil
}

// LookupReport looks up one package name and returns a structured Report.
func LookupReport(name, ecosystem string) (*Report, error) {
	cat, err := Default()
	if err != nil {
		return nil, err
	}
	entries, err := cat.Lookup(name, ecosystem)
	if err != nil {
		return nil, err
	}
	var eco string
	if ecosystem != "" {
		parsed, _ := ParseEcosystem(ecosystem)
		eco = string(parsed)
	}
	return &Report{
		Schema:    Schema,
		Mode:      "lookup",
		Query:     strings.TrimSpace(name),
		Ecosystem: eco,
		Found:     len(entries) > 0,
		Entries:   entries,
	}, nil
}

// ListReport lists catalog entries and returns a structured Report.
func ListReport(ecosystem string) (*Report, error) {
	cat, err := Default()
	if err != nil {
		return nil, err
	}
	entries, err := cat.List(ecosystem)
	if err != nil {
		return nil, err
	}
	var eco string
	if ecosystem != "" {
		parsed, _ := ParseEcosystem(ecosystem)
		eco = string(parsed)
	}
	npmCount, pypiCount := 0, 0
	for _, e := range entries {
		switch e.Ecosystem {
		case EcosystemNPM:
			npmCount++
		case EcosystemPyPI:
			pypiCount++
		}
	}
	return &Report{
		Schema:    Schema,
		Mode:      "list",
		Ecosystem: eco,
		Entries:   entries,
		Counts: &Counts{
			Total: len(entries),
			NPM:   npmCount,
			PyPI:  pypiCount,
		},
	}, nil
}
