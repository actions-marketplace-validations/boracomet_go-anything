package profile

// Source maps (version 3): where a position in generated JavaScript came from. The counterpart
// of rust-anything's `sourcemap.rs`.
//
// `profile` runs what the project runs, often JavaScript compiled from TypeScript (`node
// dist/cli.js`). V8's profile names the compiled file; the map the compiler wrote for it names
// the TypeScript source and line, which is what `analyze`, `bridge` and `go` work on. Only the
// map a script names in its `sourceMappingURL` comment is read: a `.map` file beside a script
// that does not name it may be from another build.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// maxMapBytes is the largest script or map read; a bigger one is left unmapped and the reason
// names this limit.
const maxMapBytes = 64 << 20

type mapSegment struct {
	// column is the 0-based generated column.
	column int
	// hasSource is false for a segment that maps to no source.
	hasSource         bool
	source, line, col int
}

// sourceMap is a parsed version 3 map.
type sourceMap struct {
	// sources holds each source as a file, "" when it names none (a `webpack://` URL, null).
	sources []string
	// contents is the text each source had when the map was written, when the map embeds it.
	contents []*string
	// ignored marks the sources the map lists as third-party (`ignoreList`).
	ignored []bool
	// lines are the segments of each generated line, by column.
	lines [][]mapSegment
}

// original is where a generated position came from.
type original struct {
	file string
	// line and column are 0-based, as V8 and the map count them.
	line, column int
	// source is the source's index in the map, for changed.
	source  int
	ignored bool
}

// sourceMapForScript is the map script names in its `sourceMappingURL` comment. (nil, nil) when
// it names none; an error with the reason when it names one that cannot be read or is not a map
// this reads.
func sourceMapForScript(script string) (*sourceMap, error) {
	text, err := readLimited(script, "the script")
	if err != nil {
		return nil, err
	}
	u := mappingURL(text)
	if u == "" {
		return nil, nil
	}
	dir := filepath.Dir(script)
	if data, ok := strings.CutPrefix(u, "data:"); ok {
		j, err := dataURL(data)
		if err != nil {
			return nil, err
		}
		return parseSourceMap(j, dir)
	}
	var p string
	switch {
	case strings.HasPrefix(u, "file://"):
		p, _ = fileURLPath(u, dir)
	case strings.Contains(u, "://"):
		return nil, fmt.Errorf("its map is at `%s`, not in a file", u)
	default:
		p = existingOrDecoded(dir, u)
	}
	p = normalizePath(p)
	j, err := readLimited(p, fmt.Sprintf("its map `%s`", u))
	if err != nil {
		return nil, err
	}
	return parseSourceMap(j, filepath.Dir(p))
}

// parseSourceMap reads a map whose relative sources are relative to base, the folder the map
// is in.
func parseSourceMap(text, base string) (*sourceMap, error) {
	// A map may start with `)]}'` on a line of its own, against cross-site script inclusion.
	if rest, ok := strings.CutPrefix(text, ")]}"); ok {
		_, text, _ = strings.Cut(rest, "\n")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, fmt.Errorf("its map is not JSON: %v", err)
	}
	if _, ok := raw["sections"]; ok {
		return nil, errors.New("its map is an index map (`sections`), which is not read")
	}
	var version json.Number
	if v, ok := raw["version"]; ok {
		_ = json.Unmarshal(v, &version)
	}
	if version.String() != "3" {
		shown := "null"
		if v, ok := raw["version"]; ok {
			shown = string(v)
		}
		return nil, fmt.Errorf("its map is version %s, and only version 3 is read", shown)
	}
	var mappings string
	if v, ok := raw["mappings"]; !ok || json.Unmarshal(v, &mappings) != nil {
		return nil, errors.New("its map has no `mappings` text")
	}
	var root string
	_ = json.Unmarshal(raw["sourceRoot"], &root)
	var listed []*string
	if v, ok := raw["sources"]; !ok || json.Unmarshal(v, &listed) != nil {
		return nil, errors.New("its map has no `sources` list")
	}
	m := &sourceMap{ignored: make([]bool, len(listed))}
	for _, s := range listed {
		if s == nil {
			m.sources = append(m.sources, "")
			continue
		}
		m.sources = append(m.sources, sourcePath(root, *s, base))
	}
	_ = json.Unmarshal(raw["sourcesContent"], &m.contents)
	for _, name := range []string{"ignoreList", "x_google_ignoreList"} {
		var list []int
		if json.Unmarshal(raw[name], &list) != nil {
			continue
		}
		for _, i := range list {
			if i >= 0 && i < len(m.ignored) {
				m.ignored[i] = true
			}
		}
	}
	lines, err := decodeMappings(mappings, len(m.sources))
	if err != nil {
		return nil, err
	}
	m.lines = lines
	return m, nil
}

// original is the original of a generated position (0-based line and column): the greatest
// mapped position at or before it, across lines. ok is false when there is none, or when it
// maps to no source or to one that is not a file.
func (m *sourceMap) original(line, column int) (original, bool) {
	if line < 0 || len(m.lines) == 0 {
		return original{}, false
	}
	for l := min(line, len(m.lines)-1); l >= 0; l-- {
		segs := m.lines[l]
		var seg mapSegment
		if l == line {
			i := sort.Search(len(segs), func(i int) bool { return segs[i].column > column })
			if i == 0 {
				continue
			}
			seg = segs[i-1]
		} else {
			if len(segs) == 0 {
				continue
			}
			seg = segs[len(segs)-1]
		}
		if !seg.hasSource || seg.source >= len(m.sources) || m.sources[seg.source] == "" {
			return original{}, false
		}
		return original{file: m.sources[seg.source], line: seg.line, column: seg.col, source: seg.source,
			ignored: m.ignored[seg.source]}, true
	}
	return original{}, false
}

// onlySource is the map's only source, when it has exactly one that is a file: a compiler that
// writes one script per source (tsc) gives the script's top level to it.
func (m *sourceMap) onlySource() (int, string, bool) {
	if len(m.sources) == 1 && m.sources[0] != "" {
		return 0, m.sources[0], true
	}
	return 0, "", false
}

// changed reports whether source index on disk differs from the text the map embeds for it: the
// script was built from another version of it. ok is false when the map does not embed the text
// or the file cannot be read.
func (m *sourceMap) changed(index int) (changed, ok bool) {
	if index >= len(m.contents) || m.contents[index] == nil || index >= len(m.sources) || m.sources[index] == "" {
		return false, false
	}
	now, err := os.ReadFile(m.sources[index])
	if err != nil {
		return false, false
	}
	return string(now) != *m.contents[index], true
}

func readLimited(p, what string) (string, error) {
	st, err := os.Stat(p)
	if err != nil {
		return "", fmt.Errorf("%s cannot be read: %v", what, err)
	}
	if st.Size() > maxMapBytes {
		return "", fmt.Errorf("%s is %d bytes, over the %d-byte limit for reading source maps", what, st.Size(), maxMapBytes)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("%s cannot be read: %v", what, err)
	}
	return strings.ToValidUTF8(string(b), "�"), nil
}

// mappingURL is the URL in the script's last `//# sourceMappingURL=` comment (or the older
// `//@`), when a line starts with one.
func mappingURL(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimLeft(lines[i], " \t\r")
		rest, ok := strings.CutPrefix(line, "//#")
		if !ok {
			rest, ok = strings.CutPrefix(line, "//@")
		}
		if !ok {
			continue
		}
		u, ok := strings.CutPrefix(strings.TrimLeft(rest, " \t"), "sourceMappingURL=")
		if !ok {
			continue
		}
		if u = strings.TrimSpace(u); u != "" {
			return u
		}
	}
	return ""
}

// dataURL is the JSON of a `data:` URL, after `data:`.
func dataURL(data string) (string, error) {
	meta, payload, ok := strings.Cut(data, ",")
	if !ok {
		return "", errors.New("its inline map is a `data:` URL without a `,`")
	}
	isB64 := false
	for _, p := range strings.Split(meta, ";") {
		if strings.EqualFold(p, "base64") {
			isB64 = true
		}
	}
	var b []byte
	if isB64 {
		clean := strings.Map(func(r rune) rune {
			switch r {
			case ' ', '\t', '\r', '\n':
				return -1
			case '-':
				return '+'
			case '_':
				return '/'
			}
			return r
		}, payload)
		clean = strings.TrimRight(clean, "=")
		d, err := base64.RawStdEncoding.DecodeString(clean)
		if err != nil {
			return "", fmt.Errorf("its inline map is not base64: %v", err)
		}
		b = d
	} else {
		b = []byte(percentDecode(payload))
	}
	if !utf8Valid(b) {
		return "", errors.New("its inline map is not UTF-8 text")
	}
	return string(b), nil
}

func utf8Valid(b []byte) bool { return strings.ToValidUTF8(string(b), "") == string(b) }

// sourcePath joins the map's `sourceRoot` and a source, and resolves it against the map's
// folder. "" for a source that is not a file (`webpack://`, `http://`).
func sourcePath(root, source, base string) string {
	joined := source
	switch {
	case root == "":
	case strings.HasSuffix(root, "/"):
		joined = root + source
	default:
		joined = root + "/" + source
	}
	if strings.HasPrefix(joined, "file://") {
		p, ok := fileURLPath(joined, base)
		if !ok {
			return ""
		}
		return normalizePath(p)
	}
	if strings.Contains(joined, "://") || strings.HasPrefix(joined, "data:") {
		return ""
	}
	return normalizePath(existingOrDecoded(base, joined))
}

// existingOrDecoded is a relative URL as a path under dir: as written when that file exists (a
// compiler that does not percent-encode), else percent-decoded.
func existingOrDecoded(dir, u string) string {
	if filepath.IsAbs(u) {
		return u
	}
	raw := filepath.Join(dir, filepath.FromSlash(u))
	if _, err := os.Stat(raw); err == nil {
		return raw
	}
	if dec, err := url.PathUnescape(u); err == nil {
		u = dec
	}
	return filepath.Join(dir, filepath.FromSlash(u))
}

// normalizePath is `a/./b/../c` as `a/c`, without asking the file system.
func normalizePath(p string) string {
	if p == "" {
		return ""
	}
	return filepath.FromSlash(path.Clean(filepath.ToSlash(p)))
}

func decodeMappings(mappings string, sources int) ([][]mapSegment, error) {
	bad := func(what string) error { return fmt.Errorf("its map's `mappings` %s", what) }
	var lines [][]mapSegment
	// Every field but the generated column runs on across lines.
	var source, line, column int64
	for _, text := range strings.Split(mappings, ";") {
		var segs []mapSegment
		var generated int64
		for _, seg := range strings.Split(text, ",") {
			if seg == "" {
				continue
			}
			var fields [5]int64
			n := 0
			rest := seg
			for rest != "" {
				if n == len(fields) {
					return nil, bad("hold a segment with more than 5 fields")
				}
				v, tail, err := vlq(rest)
				if err != nil {
					return nil, bad(err.Error())
				}
				fields[n], rest = v, tail
				n++
			}
			generated += fields[0]
			s := mapSegment{}
			switch n {
			case 1:
			case 4, 5:
				source += fields[1]
				line += fields[2]
				column += fields[3]
				if source < 0 || line < 0 || column < 0 {
					return nil, bad("go below zero")
				}
				if source >= int64(sources) {
					return nil, bad(fmt.Sprintf("name source %d of a list of %d", source, sources))
				}
				s = mapSegment{hasSource: true, source: int(source), line: int(line), col: int(column)}
			default:
				return nil, bad(fmt.Sprintf("hold a segment with %d fields", n))
			}
			if generated < 0 {
				return nil, bad("go below zero")
			}
			s.column = int(generated)
			segs = append(segs, s)
		}
		sort.SliceStable(segs, func(i, j int) bool { return segs[i].column < segs[j].column })
		lines = append(lines, segs)
	}
	return lines, nil
}

func b64digit(b byte) (int64, bool) {
	switch {
	case b >= 'A' && b <= 'Z':
		return int64(b - 'A'), true
	case b >= 'a' && b <= 'z':
		return int64(b-'a') + 26, true
	case b >= '0' && b <= '9':
		return int64(b-'0') + 52, true
	case b == '+' || b == '-':
		return 62, true
	case b == '/' || b == '_':
		return 63, true
	}
	return 0, false
}

// vlq reads one base64 VLQ number and returns the rest.
func vlq(s string) (int64, string, error) {
	var value int64
	shift := 0
	for i := 0; ; i++ {
		if i >= len(s) {
			return 0, "", errors.New("end inside a number")
		}
		d, ok := b64digit(s[i])
		if !ok {
			return 0, "", fmt.Errorf("hold `%c`", s[i])
		}
		if shift > 55 {
			return 0, "", errors.New("hold a number too large to be a position")
		}
		value |= (d & 31) << shift
		shift += 5
		if d&32 == 0 {
			s = s[i+1:]
			break
		}
	}
	if value&1 == 1 {
		return -(value >> 1), s, nil
	}
	return value >> 1, s, nil
}

// placed is where to report a frame of a script.
type placed struct {
	// file is "" for "at the script itself": it names no map, or the map gives no source.
	file string
	line int // 1-based
	// library: the source is a library the script carries (on the map's `ignoreList`, or under
	// `node_modules`): not the repository's code.
	library bool
}

// scriptMaps are the source maps of the scripts a profile ran, each read once, and what they
// were used for.
type scriptMaps struct {
	read map[string]*readMap
	used map[string]*ScriptMap
}

type readMap struct {
	m   *sourceMap
	err error
}

// place says where to report the frame V8 gives at line and column (0-based) of script (from
// the root, as relative gives it).
func (s *scriptMaps) place(root, script string, line, column int) placed {
	switch strings.ToLower(filepath.Ext(script)) {
	case ".js", ".mjs", ".cjs":
	default:
		return placed{}
	}
	if s.read == nil {
		s.read, s.used = map[string]*readMap{}, map[string]*ScriptMap{}
	}
	rm, ok := s.read[script]
	if !ok {
		path := script
		if !filepath.IsAbs(path) && !hasDrive(path) {
			path = filepath.Join(root, filepath.FromSlash(script))
		}
		m, err := sourceMapForScript(path)
		if m == nil && err == nil {
			rm = nil
		} else {
			rm = &readMap{m, err}
		}
		s.read[script] = rm
	}
	if rm == nil {
		return placed{}
	}
	used := s.used[script]
	if used == nil {
		used = &ScriptMap{Script: script}
		s.used[script] = used
	}
	if rm.err != nil {
		used.Unmapped = rm.err.Error()
		return placed{}
	}
	m := rm.m
	// V8 puts a script's top level at its first position, which a compiler maps to no source;
	// one script per source (tsc) gives it to that source.
	orig, ok := m.original(line, column)
	if !ok && line == 0 && column == 0 {
		if i, f, one := m.onlySource(); one {
			orig, ok = original{file: f, source: i}, true
		}
	}
	if !ok {
		return placed{}
	}
	if orig.ignored {
		return placed{library: true}
	}
	if st, err := os.Stat(orig.file); err != nil || !st.Mode().IsRegular() {
		if used.Unmapped == "" {
			used.Unmapped = fmt.Sprintf("it names `%s`, which is not on this machine", orig.file)
		}
		return placed{}
	}
	file, ok := relative(root, orig.file)
	if !ok {
		return placed{library: true}
	}
	if !contains2(used.Sources, file) {
		used.Sources = append(used.Sources, file)
		if c, known := m.changed(orig.source); known && c {
			used.ChangedSinceBuild = append(used.ChangedSinceBuild, file)
		}
	}
	return placed{file: file, line: orig.line + 1}
}

func contains2(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// summary is the maps used, by script.
func (s *scriptMaps) summary() []ScriptMap {
	var names []string
	for n := range s.used {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []ScriptMap
	for _, n := range names {
		out = append(out, *s.used[n])
	}
	return out
}
