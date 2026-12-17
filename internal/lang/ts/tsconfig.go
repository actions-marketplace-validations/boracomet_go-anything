package ts

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/lang"
)

// PathAliases are `compilerOptions.paths` from the nearest `tsconfig.json`: import aliases like
// `~/utils`, with targets as root-relative paths (`*` kept where the pattern had one).
type PathAliases struct {
	Entries []PathEntry
}

// PathEntry is one pattern of `paths` with its targets.
type PathEntry struct {
	Pattern string
	Targets []string
}

// NearestAliases reads the tsconfig closest to `dir` (root-relative), walking up to the root.
func NearestAliases(root, dir string) PathAliases {
	current := strings.TrimRight(dir, "/")
	for {
		candidate := "tsconfig.json"
		if current != "" {
			candidate = current + "/tsconfig.json"
		}
		if isFile(filepath.Join(root, filepath.FromSlash(candidate))) {
			if cfg := loadConfig(root, candidate, 0, map[string]bool{}, map[string]bool{}); cfg != nil {
				return cfg.aliases(root)
			}
			return PathAliases{}
		}
		if current == "" {
			return PathAliases{}
		}
		if i := strings.LastIndex(current, "/"); i >= 0 {
			current = current[:i]
		} else {
			current = ""
		}
	}
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// Candidates lists the root-relative base paths an import specifier may point at, in tsconfig
// order.
func (a PathAliases) Candidates(specifier string) []string {
	var best *PathEntry
	bestWeight := -1
	bestStar := ""
	for i := range a.Entries {
		e := &a.Entries[i]
		weight, star, ok := -1, "", false
		if prefix, suffix, hasStar := strings.Cut(e.Pattern, "*"); hasStar {
			if rest, found := strings.CutPrefix(specifier, prefix); found {
				if star2, found := strings.CutSuffix(rest, suffix); found {
					weight, star, ok = len(prefix), star2, true
				}
			}
		} else if e.Pattern == specifier {
			weight, ok = 1<<30, true
		}
		// TS picks the pattern with the longest prefix.
		if ok && weight > bestWeight {
			best, bestWeight, bestStar = e, weight, star
		}
	}
	if best == nil {
		return nil
	}
	out := make([]string, len(best.Targets))
	for i, t := range best.Targets {
		out[i] = strings.Replace(t, "*", bestStar, 1)
	}
	return out
}

type tsconfig struct {
	baseURL    string
	hasBaseURL bool
	paths      *tsPaths
}

type tsPaths struct {
	dir     string
	entries []PathEntry
}

func (c *tsconfig) overlay(later *tsconfig) {
	if later.hasBaseURL {
		c.baseURL, c.hasBaseURL = later.baseURL, true
	}
	if later.paths != nil {
		c.paths = later.paths
	}
}

func (c *tsconfig) aliases(root string) PathAliases {
	if c.paths == nil {
		return PathAliases{}
	}
	base := c.paths.dir
	if c.hasBaseURL {
		base = c.baseURL
	}
	entries := make([]PathEntry, len(c.paths.entries))
	for i, e := range c.paths.entries {
		targets := make([]string, 0, len(e.Targets))
		for _, t := range e.Targets {
			if path, ok := projectTarget(root, base, t); ok {
				targets = append(targets, path)
			}
		}
		entries[i] = PathEntry{e.Pattern, targets}
	}
	return PathAliases{Entries: entries}
}

func loadConfig(root, rel string, depth int, visited, active map[string]bool) *tsconfig {
	if depth > 8 || len(visited) >= 64 || active[rel] {
		return nil
	}
	active[rel] = true
	visited[rel] = true
	defer delete(active, rel)

	rootCanon, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil
	}
	candCanon, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil || !(candCanon == rootCanon || strings.HasPrefix(candCanon, rootCanon+string(filepath.Separator))) {
		return nil
	}
	data, err := os.ReadFile(candCanon)
	if err != nil {
		return nil
	}
	json, err := jsonv.Parse(stripJSONC(data))
	if err != nil {
		return nil
	}
	dir := lang.Dir(rel)
	var extends []string
	if v, ok := json.Get("extends"); ok {
		switch v.Kind() {
		case jsonv.String:
			extends = []string{v.Str()}
		case jsonv.Array:
			for _, it := range v.Items() {
				if it.Kind() == jsonv.String {
					extends = append(extends, it.Str())
				}
			}
		}
	}
	cfg := &tsconfig{}
	for _, parent := range extends {
		if !strings.HasPrefix(parent, ".") {
			continue
		}
		target, ok := joinChecked(dir, parent)
		if !ok {
			continue
		}
		if !strings.HasSuffix(target, ".json") && !strings.HasSuffix(target, ".jsonc") {
			target += ".json"
		}
		if p := loadConfig(root, target, depth+1, visited, active); p != nil {
			cfg.overlay(p)
		}
	}
	later := &tsconfig{}
	if opts, ok := json.Get("compilerOptions"); ok {
		if b, ok := opts.Get("baseUrl"); ok && b.Kind() == jsonv.String {
			if joined, ok := joinChecked(dir, b.Str()); ok {
				later.baseURL, later.hasBaseURL = joined, true
			}
		}
		if p, ok := opts.Get("paths"); ok && p.Kind() == jsonv.Object {
			paths := &tsPaths{dir: dir}
			for _, m := range p.Members() {
				e := PathEntry{Pattern: m.Key}
				if m.Value.Kind() == jsonv.Array {
					for _, t := range m.Value.Items() {
						if t.Kind() == jsonv.String {
							e.Targets = append(e.Targets, t.Str())
						}
					}
				}
				paths.entries = append(paths.entries, e)
			}
			later.paths = paths
		}
	}
	cfg.overlay(later)
	return cfg
}

// joinChecked is `dir/rel` with `.` and `..` collapsed; ok is false when `..` escapes above the
// root.
func joinChecked(dir, rel string) (string, bool) {
	var parts []string
	for _, p := range strings.FieldsFunc(dir, func(r rune) bool { return r == '/' || r == '\\' }) {
		parts = append(parts, p)
	}
	for _, p := range strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' }) {
		switch p {
		case ".":
		case "..":
			if len(parts) == 0 {
				return "", false
			}
			parts = parts[:len(parts)-1]
		default:
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "/"), true
}

// projectTarget is a `paths` target as a root-relative path. An absolute target (it may hold a
// wildcard) loses the project's prefix before it is normalized; one outside the project is dropped,
// and no external file is looked at.
func projectTarget(root, base, target string) (string, bool) {
	if !filepath.IsAbs(target) {
		s, ok := joinChecked(base, target)
		return s, ok
	}
	for _, prefix := range []string{absPath(root), canonPath(root)} {
		if prefix == "" {
			continue
		}
		if rel, err := filepath.Rel(prefix, target); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return joinChecked("", filepath.ToSlash(rel))
		}
	}
	return "", false
}

func absPath(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	return a
}

func canonPath(p string) string {
	c, err := filepath.EvalSymlinks(p)
	if err != nil {
		return ""
	}
	return c
}

// stripJSONC turns the JSON-with-comments of a tsconfig into JSON: comments and trailing commas
// go, strings stay as they are. (The reference reads JSON5; tsconfig files use no more than
// this.)
func stripJSONC(data []byte) []byte {
	out := make([]byte, 0, len(data))
	data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
	for i := 0; i < len(data); i++ {
		c := data[i]
		switch {
		case c == '"':
			out = append(out, c)
			for i++; i < len(data); i++ {
				out = append(out, data[i])
				if data[i] == '\\' && i+1 < len(data) {
					i++
					out = append(out, data[i])
				} else if data[i] == '"' {
					break
				}
			}
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				i++
			}
			out = append(out, '\n')
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			i += 2
			for i+1 < len(data) && !(data[i] == '*' && data[i+1] == '/') {
				i++
			}
			i++
		case c == ',':
			// A trailing comma: the next significant character closes the container.
			j := i + 1
			for j < len(data) {
				if data[j] == ' ' || data[j] == '\n' || data[j] == '\r' || data[j] == '\t' {
					j++
				} else if data[j] == '/' && j+1 < len(data) && data[j+1] == '/' {
					for j < len(data) && data[j] != '\n' {
						j++
					}
				} else if data[j] == '/' && j+1 < len(data) && data[j+1] == '*' {
					j += 2
					for j+1 < len(data) && !(data[j] == '*' && data[j+1] == '/') {
						j++
					}
					j += 2
				} else {
					break
				}
			}
			if j < len(data) && (data[j] == '}' || data[j] == ']') {
				continue
			}
			out = append(out, c)
		default:
			out = append(out, c)
		}
	}
	return out
}
