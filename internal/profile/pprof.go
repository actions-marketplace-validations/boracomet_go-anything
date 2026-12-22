// Offline CPU profiles exported by Pyroscope or another pprof producer,
// ported from rust-anything's src/profile/pprof.rs (MIT).
// Wire numbers follow https://github.com/google/pprof/blob/main/proto/profile.proto.
// Decode only the tables needed for symbolized stacks using the standard library.
package profile

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
)

const (
	pprofLimit      = 16 * 1024 * 1024
	pprofMaxStack   = 1024
	pprofMaxRows    = 500_000
	pprofMaxNumbers = 8 * 1024 * 1024
	pprofMaxFrames  = 16 * 1024 * 1024
	pprofMaxMemory  = 128 * 1024 * 1024
)

// PprofInfo describes an offline CPU profile imported from a pprof file.
// Wall duration, when present, differs from the sum of CPU samples on multiple cores.
type PprofInfo struct {
	DurationMs *Float   `json:"duration_ms"`
	SampleType string   `json:"sample_type"`
	Warnings   []string `json:"warnings"`
}

type pprofProfile struct {
	types         []pprofValueType
	samples       []pprofSample
	locations     []pprofLocation
	functions     []pprofFunction
	strings       []string
	durationNanos int64
}

type pprofValueType struct {
	kind int64
	unit int64
}

type pprofSample struct {
	locations []uint64
	values    []int64
}

type pprofLocation struct {
	id    uint64
	lines []pprofLine
}

type pprofLine struct {
	function uint64
	line     int64
}

type pprofFunction struct {
	id       uint64
	name     int64
	filename int64
	start    int64
}

func decodeVarint(buf []byte) (uint64, []byte, error) {
	v, n := binary.Uvarint(buf)
	if n <= 0 {
		return 0, nil, errors.New("invalid or truncated pprof varint")
	}
	return v, buf[n:], nil
}

func decodeKey(buf []byte) (field uint64, wire uint64, rest []byte, err error) {
	k, rest, err := decodeVarint(buf)
	if err != nil {
		return 0, 0, nil, err
	}
	field = k >> 3
	wire = k & 7
	if field == 0 {
		return 0, 0, nil, errors.New("invalid pprof field number 0")
	}
	return field, wire, rest, nil
}

func decodeDelimited(buf []byte) ([]byte, []byte, error) {
	n, rest, err := decodeVarint(buf)
	if err != nil {
		return nil, nil, err
	}
	if n > uint64(len(rest)) {
		return nil, nil, errors.New("truncated pprof field")
	}
	return rest[:n], rest[n:], nil
}

func skipField(wire uint64, buf []byte) ([]byte, error) {
	switch wire {
	case 0:
		_, rest, err := decodeVarint(buf)
		return rest, err
	case 1:
		if len(buf) < 8 {
			return nil, errors.New("truncated pprof fixed64 field")
		}
		return buf[8:], nil
	case 2:
		_, rest, err := decodeDelimited(buf)
		return rest, err
	case 5:
		if len(buf) < 4 {
			return nil, errors.New("truncated pprof fixed32 field")
		}
		return buf[4:], nil
	default:
		return nil, fmt.Errorf("unsupported pprof wire type %d", wire)
	}
}

// preflightPprof bounds repeated empty messages (2 wire bytes each) and packed varints
// (1 wire byte each) before decoding allocates slices.
func preflightPprof(buf []byte) error {
	rows, lines, numbers := 0, 0, 0
	for len(buf) > 0 {
		table, wire, rest, err := decodeKey(buf)
		if err != nil {
			return err
		}
		buf = rest
		rows++
		if rows > pprofMaxRows {
			return errors.New("too many pprof rows")
		}
		if (table != 2 && table != 4) || wire != 2 {
			buf, err = skipField(wire, buf)
			if err != nil {
				return err
			}
			continue
		}
		row, rest, err := decodeDelimited(buf)
		if err != nil {
			return err
		}
		buf = rest
		depth, values := 0, 0
		for len(row) > 0 {
			tag, w, rrest, err := decodeKey(row)
			if err != nil {
				return err
			}
			row = rrest
			switch {
			case table == 2 && (tag == 1 || tag == 2):
				count := 0
				switch w {
				case 0:
					row, err = skipField(0, row)
					if err != nil {
						return err
					}
					count = 1
				case 2:
					packed, prest, err := decodeDelimited(row)
					if err != nil {
						return err
					}
					row = prest
					for len(packed) > 0 {
						_, packed, err = decodeVarint(packed)
						if err != nil {
							return err
						}
						count++
					}
				default:
					return errors.New("invalid pprof sample field")
				}
				numbers += count
				if numbers > pprofMaxNumbers {
					return errors.New("too many pprof sample entries")
				}
				if tag == 1 {
					depth += count
				} else {
					values += count
					if values > pprofMaxRows {
						return errors.New("too many pprof sample values")
					}
				}
			case table == 4 && tag == 4:
				lines++
				if lines > pprofMaxRows {
					return errors.New("too many pprof lines")
				}
				depth++
				row, err = skipField(w, row)
				if err != nil {
					return err
				}
			default:
				row, err = skipField(w, row)
				if err != nil {
					return err
				}
			}
			if depth > pprofMaxStack {
				return fmt.Errorf("pprof stack exceeds %d frames", pprofMaxStack)
			}
		}
	}
	return nil
}

func decodePprof(buf []byte) (*pprofProfile, error) {
	p := &pprofProfile{}
	for len(buf) > 0 {
		field, wire, rest, err := decodeKey(buf)
		if err != nil {
			return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
		}
		buf = rest
		switch field {
		case 1:
			if wire != 2 {
				return nil, errors.New("decoding pprof protobuf: invalid sample_type wire type")
			}
			sub, r, err := decodeDelimited(buf)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
			buf = r
			vt, err := decodeValueType(sub)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
			p.types = append(p.types, vt)
		case 2:
			if wire != 2 {
				return nil, errors.New("decoding pprof protobuf: invalid sample wire type")
			}
			sub, r, err := decodeDelimited(buf)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
			buf = r
			s, err := decodeSample(sub)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
			p.samples = append(p.samples, s)
		case 4:
			if wire != 2 {
				return nil, errors.New("decoding pprof protobuf: invalid location wire type")
			}
			sub, r, err := decodeDelimited(buf)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
			buf = r
			loc, err := decodeLocation(sub)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
			p.locations = append(p.locations, loc)
		case 5:
			if wire != 2 {
				return nil, errors.New("decoding pprof protobuf: invalid function wire type")
			}
			sub, r, err := decodeDelimited(buf)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
			buf = r
			fn, err := decodeFunction(sub)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
			p.functions = append(p.functions, fn)
		case 6:
			if wire != 2 {
				return nil, errors.New("decoding pprof protobuf: invalid string_table wire type")
			}
			sub, r, err := decodeDelimited(buf)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
			buf = r
			if !utf8.Valid(sub) {
				return nil, errors.New("decoding pprof protobuf: invalid UTF-8 in string table")
			}
			p.strings = append(p.strings, string(sub))
		case 10:
			if wire != 0 {
				return nil, errors.New("decoding pprof protobuf: invalid duration_nanos wire type")
			}
			v, r, err := decodeVarint(buf)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
			buf = r
			p.durationNanos = int64(v)
		default:
			buf, err = skipField(wire, buf)
			if err != nil {
				return nil, fmt.Errorf("decoding pprof protobuf: %w", err)
			}
		}
	}
	return p, nil
}

func decodeValueType(buf []byte) (pprofValueType, error) {
	var vt pprofValueType
	for len(buf) > 0 {
		field, wire, rest, err := decodeKey(buf)
		if err != nil {
			return vt, err
		}
		buf = rest
		switch field {
		case 1:
			if wire != 0 {
				return vt, errors.New("invalid ValueType.type wire type")
			}
			v, r, err := decodeVarint(buf)
			if err != nil {
				return vt, err
			}
			buf, vt.kind = r, int64(v)
		case 2:
			if wire != 0 {
				return vt, errors.New("invalid ValueType.unit wire type")
			}
			v, r, err := decodeVarint(buf)
			if err != nil {
				return vt, err
			}
			buf, vt.unit = r, int64(v)
		default:
			buf, err = skipField(wire, buf)
			if err != nil {
				return vt, err
			}
		}
	}
	return vt, nil
}

func decodeSample(buf []byte) (pprofSample, error) {
	var s pprofSample
	for len(buf) > 0 {
		field, wire, rest, err := decodeKey(buf)
		if err != nil {
			return s, err
		}
		buf = rest
		switch field {
		case 1:
			switch wire {
			case 0:
				v, r, err := decodeVarint(buf)
				if err != nil {
					return s, err
				}
				buf = r
				s.locations = append(s.locations, v)
			case 2:
				packed, r, err := decodeDelimited(buf)
				if err != nil {
					return s, err
				}
				buf = r
				for len(packed) > 0 {
					v, pr, err := decodeVarint(packed)
					if err != nil {
						return s, err
					}
					packed = pr
					s.locations = append(s.locations, v)
				}
			default:
				return s, errors.New("invalid Sample.location_id wire type")
			}
		case 2:
			switch wire {
			case 0:
				v, r, err := decodeVarint(buf)
				if err != nil {
					return s, err
				}
				buf = r
				s.values = append(s.values, int64(v))
			case 2:
				packed, r, err := decodeDelimited(buf)
				if err != nil {
					return s, err
				}
				buf = r
				for len(packed) > 0 {
					v, pr, err := decodeVarint(packed)
					if err != nil {
						return s, err
					}
					packed = pr
					s.values = append(s.values, int64(v))
				}
			default:
				return s, errors.New("invalid Sample.value wire type")
			}
		default:
			buf, err = skipField(wire, buf)
			if err != nil {
				return s, err
			}
		}
	}
	return s, nil
}

func decodeLocation(buf []byte) (pprofLocation, error) {
	var loc pprofLocation
	for len(buf) > 0 {
		field, wire, rest, err := decodeKey(buf)
		if err != nil {
			return loc, err
		}
		buf = rest
		switch field {
		case 1:
			if wire != 0 {
				return loc, errors.New("invalid Location.id wire type")
			}
			v, r, err := decodeVarint(buf)
			if err != nil {
				return loc, err
			}
			buf, loc.id = r, v
		case 4:
			if wire != 2 {
				return loc, errors.New("invalid Location.line wire type")
			}
			sub, r, err := decodeDelimited(buf)
			if err != nil {
				return loc, err
			}
			buf = r
			ln, err := decodeLine(sub)
			if err != nil {
				return loc, err
			}
			loc.lines = append(loc.lines, ln)
		default:
			buf, err = skipField(wire, buf)
			if err != nil {
				return loc, err
			}
		}
	}
	return loc, nil
}

func decodeLine(buf []byte) (pprofLine, error) {
	var ln pprofLine
	for len(buf) > 0 {
		field, wire, rest, err := decodeKey(buf)
		if err != nil {
			return ln, err
		}
		buf = rest
		switch field {
		case 1:
			if wire != 0 {
				return ln, errors.New("invalid Line.function_id wire type")
			}
			v, r, err := decodeVarint(buf)
			if err != nil {
				return ln, err
			}
			buf, ln.function = r, v
		case 2:
			if wire != 0 {
				return ln, errors.New("invalid Line.line wire type")
			}
			v, r, err := decodeVarint(buf)
			if err != nil {
				return ln, err
			}
			buf, ln.line = r, int64(v)
		default:
			buf, err = skipField(wire, buf)
			if err != nil {
				return ln, err
			}
		}
	}
	return ln, nil
}

func decodeFunction(buf []byte) (pprofFunction, error) {
	var fn pprofFunction
	for len(buf) > 0 {
		field, wire, rest, err := decodeKey(buf)
		if err != nil {
			return fn, err
		}
		buf = rest
		switch field {
		case 1:
			if wire != 0 {
				return fn, errors.New("invalid Function.id wire type")
			}
			v, r, err := decodeVarint(buf)
			if err != nil {
				return fn, err
			}
			buf, fn.id = r, v
		case 2:
			if wire != 0 {
				return fn, errors.New("invalid Function.name wire type")
			}
			v, r, err := decodeVarint(buf)
			if err != nil {
				return fn, err
			}
			buf, fn.name = r, int64(v)
		case 4:
			if wire != 0 {
				return fn, errors.New("invalid Function.filename wire type")
			}
			v, r, err := decodeVarint(buf)
			if err != nil {
				return fn, err
			}
			buf, fn.filename = r, int64(v)
		case 5:
			if wire != 0 {
				return fn, errors.New("invalid Function.start_line wire type")
			}
			v, r, err := decodeVarint(buf)
			if err != nil {
				return fn, err
			}
			buf, fn.start = r, int64(v)
		default:
			buf, err = skipField(wire, buf)
			if err != nil {
				return fn, err
			}
		}
	}
	return fn, nil
}

func readPprof(r io.Reader) (*pprofProfile, error) {
	raw, err := io.ReadAll(io.LimitReader(r, pprofLimit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > pprofLimit {
		return nil, errors.New("pprof input exceeds 16 MiB")
	}
	if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
		gz, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("decompressing pprof gzip: %w", err)
		}
		decoded, err := io.ReadAll(io.LimitReader(gz, pprofLimit+1))
		if err != nil {
			_ = gz.Close()
			return nil, fmt.Errorf("decompressing pprof gzip: %w", err)
		}
		if len(decoded) > pprofLimit {
			_ = gz.Close()
			return nil, errors.New("pprof exceeds 16 MiB after decompression")
		}
		if err := gz.Close(); err != nil {
			return nil, fmt.Errorf("decompressing pprof gzip: %w", err)
		}
		raw = decoded
	}
	if err := preflightPprof(raw); err != nil {
		return nil, err
	}
	return decodePprof(raw)
}

func safePprofLabel(label string) bool {
	for _, r := range label {
		if r == '`' || r == '|' || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func isFileURL(u string) bool {
	return len(u) >= 7 && strings.EqualFold(u[:7], "file://")
}

func isLocalFileURL(u string) bool {
	if !isFileURL(u) {
		return false
	}
	rest := u[7:]
	host := rest
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		host = rest[:i]
	}
	if host == "" || strings.EqualFold(host, "localhost") {
		return true
	}
	// Some V8 profiles percent-encode the entire absolute path.
	if strings.Contains(rest, "/") || !strings.Contains(rest, "%") {
		return false
	}
	decoded := percentDecode(rest)
	return (strings.HasPrefix(decoded, "/") && !strings.HasPrefix(decoded, "//")) || hasDrive(decoded)
}

func pprofFileURLPath(u, base string) (string, bool) {
	if !isLocalFileURL(u) {
		return "", false
	}
	path := u[7:]
	if i := strings.IndexByte(path, '/'); i >= 0 {
		if strings.EqualFold(path[:i], "localhost") {
			path = path[i:]
		}
	} else if strings.EqualFold(path, "localhost") {
		path = "/"
	}
	path = percentDecode(path)
	if strings.HasPrefix(path, "/") && hasDrive(path[1:]) && hasDrive(base) {
		return path[1:], true
	}
	return path, true
}

func langExtensions(l core.Lang) []string {
	switch l {
	case core.LangTS:
		return []string{"ts", "mts", "cts", "js", "mjs", "cjs", "tsx", "jsx", "vue", "svelte", "astro"}
	case core.LangPython:
		return []string{"py"}
	case core.LangRuby:
		return []string{"rb"}
	case core.LangJava:
		return []string{"java"}
	case core.LangKotlin:
		return []string{"kt"}
	case core.LangC:
		return []string{"c", "h"}
	case core.LangPHP:
		return []string{"php"}
	case core.LangCSharp:
		return []string{"cs"}
	case core.LangPowerShell:
		return []string{"ps1", "psm1"}
	case core.LangSwift:
		return []string{"swift"}
	case core.LangRust:
		return []string{"rs"}
	default:
		return nil
	}
}

func hasLangExt(path string, exts []string) bool {
	ext := strings.TrimPrefix(filepath.Ext(path), ".")
	if ext == "" {
		return false
	}
	for _, e := range exts {
		if ext == e {
			return true
		}
	}
	return false
}

// stripDirPrefix strips base from path by path components, using `/` separators.
// Unlike strings.TrimPrefix, `/apps/a.py` does not match `/app`.
func stripDirPrefix(path, base string) (string, bool) {
	// Trim trailing slashes from base unless base is "/".
	for len(base) > 1 && strings.HasSuffix(base, "/") {
		base = base[:len(base)-1]
	}
	if base == "" {
		return path, true
	}
	if base == "/" {
		if !strings.HasPrefix(path, "/") {
			return "", false
		}
		return strings.TrimLeft(path, "/"), true
	}
	if path == base {
		return "", true
	}
	if !strings.HasPrefix(path, base+"/") {
		return "", false
	}
	return strings.TrimLeft(path[len(base)+1:], "/"), true
}

func hasParentDirComponent(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

// pprofLocal maps a frame's filename to a repository-relative path without guessing by basename.
// Unmatched frames return ("", false) and still contribute to total sample time.
func pprofLocal(canonRoot, file, prefix string, l core.Lang) (string, bool) {
	if isFileURL(file) && !isLocalFileURL(file) {
		return "", false
	}
	baseForURL := canonRoot
	if prefix != "" {
		baseForURL = prefix
	}
	raw := file
	if decoded, ok := pprofFileURLPath(file, baseForURL); ok {
		raw = decoded
	}
	if strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, `\\`) || !safePprofLabel(raw) {
		return "", false
	}
	// Reject other URL schemes before the filesystem can collapse "://" into ":/".
	if scheme, _, found := strings.Cut(raw, "://"); found && !strings.Contains(scheme, "/") && !hasDrive(raw) {
		return "", false
	}
	normalize := func(s string) string {
		if runtime.GOOS == "windows" || hasDrive(s) {
			return strings.ReplaceAll(s, `\`, "/")
		}
		return s
	}
	clean := normalize(raw)
	var rel string
	if prefix != "" {
		normPrefix := normalize(prefix)
		stripped, ok := stripDirPrefix(clean, normPrefix)
		if !ok || stripped == "" {
			return "", false
		}
		rel = stripped
	} else {
		if runtime.GOOS != "windows" && hasDrive(raw) {
			return "", false
		}
		rel = clean
	}
	exts := langExtensions(l)
	if hasParentDirComponent(rel) || !hasLangExt(rel, exts) {
		return "", false
	}
	var candidate string
	if strings.HasPrefix(rel, "/") || (runtime.GOOS == "windows" && hasDrive(rel)) {
		candidate = rel
	} else {
		candidate = filepath.Join(canonRoot, rel)
	}
	target, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", false
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return "", false
	}
	st, err := os.Stat(target)
	if err != nil || !st.Mode().IsRegular() || !hasLangExt(target, exts) {
		return "", false
	}
	relKey, err := filepath.Rel(canonRoot, target)
	if err != nil || relKey == "." || relKey == ".." || strings.HasPrefix(relKey, ".."+string(filepath.Separator)) || filepath.IsAbs(relKey) {
		return "", false
	}
	if runtime.GOOS == "windows" {
		relKey = strings.ReplaceAll(relKey, `\`, "/")
	}
	if !safePprofLabel(relKey) ||
		strings.HasPrefix(relKey, "<") ||
		strings.HasPrefix(relKey, "~") ||
		(runtime.GOOS == "windows" && strings.Contains(relKey, ":")) ||
		hasDrive(relKey) {
		return "", false
	}
	for _, part := range strings.Split(relKey, "/") {
		switch part {
		case "node_modules", "site-packages", "dist-packages", ".venv", "venv", "vendor", "gems":
			return "", false
		}
	}
	return relKey, true
}

func importPprofProfile(canonRoot string, p *pprofProfile, l core.Lang, prefix string) (*Report, error) {
	if len(p.strings) == 0 || p.strings[0] != "" {
		return nil, errors.New("invalid pprof string table")
	}
	getStr := func(idx int64) (string, error) {
		if idx < 0 || idx >= int64(len(p.strings)) {
			return "", errors.New("invalid pprof string index")
		}
		return p.strings[idx], nil
	}
	cpuCol := -1
	for i, vt := range p.types {
		kind, err := getStr(vt.kind)
		if err != nil {
			return nil, err
		}
		unit, err := getStr(vt.unit)
		if err != nil {
			return nil, err
		}
		if kind == "cpu" && unit == "nanoseconds" {
			if cpuCol >= 0 {
				return nil, errors.New("ambiguous CPU sample columns")
			}
			cpuCol = i
		}
	}
	if cpuCol < 0 {
		return nil, errors.New("expected a pprof CPU profile with cpu/nanoseconds samples")
	}

	// If a producer omits start_line, group the function's PCs at its earliest known line.
	firstLine := map[uint64]int{}
	locations := make(map[uint64][]pprofLine, len(p.locations))
	for _, loc := range p.locations {
		for _, ln := range loc.lines {
			if ln.line > 0 && ln.line <= int64(^uint32(0)) {
				at := int(ln.line)
				if prev, ok := firstLine[ln.function]; !ok || at < prev {
					firstLine[ln.function] = at
				}
			}
		}
		if loc.id == 0 {
			return nil, errors.New("invalid or duplicate pprof location id")
		}
		if _, dup := locations[loc.id]; dup {
			return nil, errors.New("invalid or duplicate pprof location id")
		}
		locations[loc.id] = loc.lines
	}

	remaining := pprofMaxMemory
	symbols := make(map[uint64]int, len(p.functions)) // funcID -> interned key index (or -1 if outside repo)
	fileCache := map[int64]string{}
	fileMatched := map[int64]bool{}
	intern := map[key]int{}
	var keys []key

	for _, fn := range p.functions {
		if fn.id == 0 {
			return nil, errors.New("invalid or duplicate pprof function id")
		}
		if _, dup := symbols[fn.id]; dup {
			return nil, errors.New("invalid or duplicate pprof function id")
		}
		name, err := getStr(fn.name)
		if err != nil {
			return nil, err
		}
		filename, err := getStr(fn.filename)
		if err != nil {
			return nil, err
		}
		if len(name) > 16384 || len(filename) > 4096 || !safePprofLabel(name) || !safePprofLabel(filename) {
			return nil, errors.New("invalid pprof symbol or path")
		}
		matched, cached := fileMatched[fn.filename]
		var localFile string
		if cached {
			localFile = fileCache[fn.filename]
		} else {
			localFile, matched = pprofLocal(canonRoot, filename, prefix, l)
			fileMatched[fn.filename] = matched
			fileCache[fn.filename] = localFile
		}
		pathLen := max(len(filename), len(localFile))
		cost := len(name) + pathLen + 64
		if cost > remaining {
			return nil, errors.New("pprof symbol table too large")
		}
		remaining -= cost

		if !matched || name == "" {
			symbols[fn.id] = -1
			continue
		}
		at := 0
		if fn.start > 0 && fn.start <= int64(^uint32(0)) {
			at = int(fn.start)
		} else if ln, ok := firstLine[fn.id]; ok {
			at = ln
		}
		k := key{file: localFile, name: name, line: at}
		idx, ok := intern[k]
		if !ok {
			idx = len(keys)
			intern[k] = idx
			keys = append(keys, k)
		}
		symbols[fn.id] = idx
	}

	type edgeKey struct{ callee, caller int }
	fnAcc := map[int]*acc{}
	callerEdges := map[edgeKey]float64{}
	framesLeft := pprofMaxFrames
	stack := make([]int, 0, 64)
	totalMs := 0.0

	for _, sample := range p.samples {
		if len(sample.values) != len(p.types) {
			return nil, errors.New("wrong number of pprof sample values")
		}
		ns := sample.values[cpuCol]
		if ns < 0 {
			return nil, errors.New("negative CPU samples cannot be ranked")
		}
		stack = stack[:0]
		// pprof puts the leaf and innermost inlined frame first.
		// Keep -1 for unresolved frames so callers do not inherit library self time.
		for _, locID := range sample.locations {
			lines, ok := locations[locID]
			if !ok {
				return nil, errors.New("unknown pprof location")
			}
			depth := max(len(lines), 1)
			if len(stack)+depth > pprofMaxStack {
				return nil, fmt.Errorf("pprof stack exceeds %d frames", pprofMaxStack)
			}
			if depth > framesLeft {
				return nil, errors.New("too many expanded pprof frames")
			}
			framesLeft -= depth
			if len(lines) == 0 {
				stack = append(stack, -1)
				continue
			}
			for _, ln := range lines {
				symIdx, ok := symbols[ln.function]
				if !ok {
					return nil, errors.New("unknown pprof function")
				}
				stack = append(stack, symIdx)
			}
		}
		if ns == 0 {
			continue
		}
		ms := float64(ns) / 1_000_000.0
		totalMs += ms

		// Walk root-first; count each function once per sample (recursion) with nearest named caller.
		seen := make(map[int]struct{}, len(stack))
		named := -1
		for i := len(stack) - 1; i >= 0; i-- {
			id := stack[i]
			if id < 0 {
				continue
			}
			caller := -1
			if named >= 0 && named != id {
				caller = named
			}
			if !strings.HasPrefix(keys[id].name, "(anonymous)") {
				named = id
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			a := fnAcc[id]
			if a == nil {
				a = &acc{callers: map[key]*callerAcc{}}
				fnAcc[id] = a
			}
			a.totalMs += ms
			if caller >= 0 {
				ek := edgeKey{callee: id, caller: caller}
				if _, exists := callerEdges[ek]; !exists {
					cost := len(keys[caller].file) + len(keys[caller].name) + 128
					if cost > remaining {
						return nil, errors.New("pprof caller table too large")
					}
					remaining -= cost
				}
				callerEdges[ek] += ms
			}
		}
		if len(stack) > 0 && stack[0] >= 0 {
			leaf := stack[0]
			a := fnAcc[leaf]
			if a == nil {
				a = &acc{callers: map[key]*callerAcc{}}
				fnAcc[leaf] = a
			}
			a.selfMs += ms
		}
	}

	if !(totalMs > 0) {
		return nil, errors.New("pprof contains no positive CPU samples")
	}
	if len(fnAcc) == 0 {
		return nil, errors.New("no sampled functions matched files in this repository. Check --lang and --strip-prefix and export a symbolized CPU profile")
	}

	for ek, ms := range callerEdges {
		a := fnAcc[ek.callee]
		if a == nil {
			a = &acc{callers: map[key]*callerAcc{}}
			fnAcc[ek.callee] = a
		}
		a.caller(keys[ek.caller]).ms += ms
	}
	functions := make(map[key]*acc, len(fnAcc))
	for id, a := range fnAcc {
		functions[keys[id]] = a
	}

	r := buildReport(canonRoot, l, nil, functions, 0, totalMs)
	var durationMs *Float
	if p.durationNanos > 0 {
		d := Float(float64(p.durationNanos) / 1_000_000.0)
		durationMs = &d
	}
	warnings := []string{
		"Percentages use sampled CPU time. Wait time and call counts are unavailable in CPU samples.",
	}
	switch {
	case durationMs == nil:
		warnings = append(warnings, "The export has no wall duration. Check the recording interval before trusting the ranking.")
	case float64(*durationMs) < ShortRunMs:
		warnings = append(warnings, "The wall duration is short. Profile a longer workload before trusting the ranking.")
	}
	r.Pprof = &PprofInfo{
		DurationMs: durationMs,
		SampleType: "cpu/nanoseconds",
		Warnings:   warnings,
	}
	return r, nil
}

// ImportPprof reads a local symbolized pprof CPU profile (protobuf, optionally gzip)
// without executing a workload. Use "-" for pprofPath to read from stdin.
func ImportPprof(root, pprofPath string, l core.Lang, stripPrefix string, stdin io.Reader) (*Report, error) {
	abs, err := resolveWorkloadRoot(root, "profile")
	if err != nil {
		return nil, err
	}
	canonRoot, err := filepath.EvalSymlinks(abs)
	if err != nil {
		canonRoot = abs
	}
	if l == "" {
		a, ok := analyze.Detect(canonRoot)
		if !ok {
			return nil, errors.New("could not detect project language for pprof. Specify --lang")
		}
		l = a.Lang()
	}
	var reader io.Reader
	if pprofPath == "-" {
		if stdin == nil {
			stdin = os.Stdin
		}
		reader = stdin
	} else {
		f, err := os.Open(pprofPath)
		if err != nil {
			return nil, fmt.Errorf("opening %s: %w", pprofPath, err)
		}
		defer f.Close()
		reader = f
	}
	prof, err := readPprof(reader)
	if err != nil {
		return nil, err
	}
	return importPprofProfile(canonRoot, prof, l, stripPrefix)
}

// Frame is a function on a stack of a pprof profile, at the line it was at.
type Frame struct {
	Function string
	File     string
	Line     int
	// Start is the line the function begins on, 0 when the profile does not say.
	Start int
}

// Stack is a sample: its frames, the innermost first, inlined ones included, and its value.
type Stack struct {
	Frames []Frame
	Value  int64
}

// Stacks reads the samples of one type ("cpu", "alloc_space") of a pprof profile.
func Stacks(r io.Reader, sampleType string) ([]Stack, error) {
	p, err := readPprof(r)
	if err != nil {
		return nil, err
	}
	text := func(i int64) string {
		if i < 0 || i >= int64(len(p.strings)) {
			return ""
		}
		return p.strings[i]
	}
	at := -1
	for i, t := range p.types {
		if text(t.kind) == sampleType {
			at = i
		}
	}
	if at < 0 {
		return nil, fmt.Errorf("the profile has no %s samples", sampleType)
	}
	functions := map[uint64]pprofFunction{}
	for _, f := range p.functions {
		functions[f.id] = f
	}
	locations := map[uint64][]Frame{}
	for _, l := range p.locations {
		for _, ln := range l.lines {
			f := functions[ln.function]
			locations[l.id] = append(locations[l.id], Frame{Function: text(f.name), File: text(f.filename), Line: int(ln.line), Start: int(f.start)})
		}
	}
	var out []Stack
	for _, s := range p.samples {
		if at >= len(s.values) || s.values[at] == 0 {
			continue
		}
		stack := Stack{Value: s.values[at]}
		for _, id := range s.locations {
			stack.Frames = append(stack.Frames, locations[id]...)
		}
		out = append(out, stack)
	}
	return out, nil
}
