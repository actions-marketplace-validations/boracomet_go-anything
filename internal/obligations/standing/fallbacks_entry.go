package standing

// One line of the fallbacks journal, and the strict reader that reads it.
//
// The same reader serves the journal the front door writes and the file `--write` stores
// (`go/obligations-fallbacks.jsonl`): a line it does not understand is a fault, never an ignored
// line. All faults are listed at once, with `file:line`, and nothing is applied if there is one:
// a badly read entry would make what blocks look absent.
//
// The shape is the one the front door's journal writer writes by hand (fallbacks_door.go):
//
//	{"v":1,"kind":"cli","args":["build","--out","d"],"status":0}
//	{"v":1,"kind":"cli","args":["fmt"],"stdin_bytes":12,"stdin_fnv":"af63dc4c8601ec8c","status":0}
//	{"v":1,"kind":"http","method":"GET","path":"/a?b=1","status":200}
//	{"v":1,"kind":"skipped","bytes":70000,"fnv":"af63dc4c8601ec8c"}

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
)

// Measure is the length and the FNV-1a digest of a stdin or a body, as the journal writes them
// (the reference's `evidence::Digest`).
type Measure = evidence.Digest

// IdentityKind is the kind of a journal line.
type IdentityKind int

const (
	IdentityCLI IdentityKind = iota
	IdentityHTTP
	// IdentitySkipped: a fallback too long to be written (or a request without a path): only its
	// size is known. Never recorded nor explained, only a waiver covers it.
	IdentitySkipped
	// IdentityTruncated: a journal that reached its bound: the following fallbacks were not
	// written. The identity is the size read. Same fate as skipped.
	IdentityTruncated
)

// Identity is what identifies an entry: what the front door handed back to the original,
// without the status. Only the fields of its Kind are set.
type Identity struct {
	Kind IdentityKind
	// CLI: the arguments; Lossy when an argument is not UTF-8 (Args then does not say which).
	Args  []string
	Lossy bool
	Stdin *Measure
	// HTTP: the method, the path and the query as the server received them, the body.
	Method string
	Path   string
	Body   *Measure
	// Skipped and truncated: the size and the digest of what was not written.
	Bytes uint64
	FNV   string
}

func fbCompareMeasure(a, b *Measure) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	if a.Bytes != b.Bytes {
		if a.Bytes < b.Bytes {
			return -1
		}
		return 1
	}
	return strings.Compare(a.FNV, b.FNV)
}

func fbCompareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case !a:
		return -1
	}
	return 1
}

// compareIdentity orders identities as the reference derives it: by kind, then field by field.
func compareIdentity(a, b *Identity) int {
	if a.Kind != b.Kind {
		if a.Kind < b.Kind {
			return -1
		}
		return 1
	}
	switch a.Kind {
	case IdentityCLI:
		for i := 0; i < len(a.Args) && i < len(b.Args); i++ {
			if c := strings.Compare(a.Args[i], b.Args[i]); c != 0 {
				return c
			}
		}
		if len(a.Args) != len(b.Args) {
			if len(a.Args) < len(b.Args) {
				return -1
			}
			return 1
		}
		if c := fbCompareBool(a.Lossy, b.Lossy); c != 0 {
			return c
		}
		return fbCompareMeasure(a.Stdin, b.Stdin)
	case IdentityHTTP:
		if c := strings.Compare(a.Method, b.Method); c != 0 {
			return c
		}
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return fbCompareMeasure(a.Body, b.Body)
	}
	if a.Bytes != b.Bytes {
		if a.Bytes < b.Bytes {
			return -1
		}
		return 1
	}
	return strings.Compare(a.FNV, b.FNV)
}

func fbMeasureDebug(m *Measure) string {
	if m == nil {
		return "None"
	}
	return fmt.Sprintf("Some(Digest { bytes: %d, fnv: %q })", m.Bytes, m.FNV)
}

// String is the identity as the reference's Debug shows it, for the collision faults.
func (id *Identity) String() string {
	switch id.Kind {
	case IdentityCLI:
		args := make([]string, len(id.Args))
		for i, a := range id.Args {
			args[i] = strconv.Quote(a)
		}
		return fmt.Sprintf("Cli { args: [%s], lossy: %t, stdin: %s }", strings.Join(args, ", "), id.Lossy, fbMeasureDebug(id.Stdin))
	case IdentityHTTP:
		return fmt.Sprintf("Http { method: %q, path: %q, body: %s }", id.Method, id.Path, fbMeasureDebug(id.Body))
	case IdentitySkipped:
		return fmt.Sprintf("Skipped { bytes: %d, fnv: %q }", id.Bytes, id.FNV)
	}
	return fmt.Sprintf("Truncated { bytes: %d, fnv: %q }", id.Bytes, id.FNV)
}

// Entry is a distinct entry of the journal, with what the original answered.
type Entry struct {
	Identity Identity
	// Status is the code returned (CLI) or the status of the response (HTTP, nil if the
	// original did not answer).
	Status *uint16
}

// Served: did the original serve the entry? Exit 0, or a 2xx response. Otherwise it refused
// it, and it says nothing about what the program must do.
func (e *Entry) Served() bool {
	if e.Status == nil {
		return false
	}
	switch e.Identity.Kind {
	case IdentityCLI:
		return *e.Status == 0
	case IdentityHTTP:
		return *e.Status >= 200 && *e.Status < 300
	}
	return false
}

// KindName is `cli`, `http`, `skipped` or `truncated`: the kind of the line.
func (e *Entry) KindName() string {
	switch e.Identity.Kind {
	case IdentityCLI:
		return "cli"
	case IdentityHTTP:
		return "http"
	case IdentitySkipped:
		return "skipped"
	}
	return "truncated"
}

// IsUnreadable: an entry nothing is known about (too long, or after the end of a full journal).
func (e *Entry) IsUnreadable() bool {
	return e.Identity.Kind == IdentitySkipped || e.Identity.Kind == IdentityTruncated
}

// fbQuote writes s as serde_json writes a string: `"` and `\` escaped, \b \f \n \r \t, the
// other control characters as \u00XX, everything else as is.
func fbQuote(dst *strings.Builder, s string) {
	dst.WriteByte('"')
	for _, c := range s {
		switch c {
		case '"':
			dst.WriteString(`\"`)
		case '\\':
			dst.WriteString(`\\`)
		case '\b':
			dst.WriteString(`\b`)
		case '\f':
			dst.WriteString(`\f`)
		case '\n':
			dst.WriteString(`\n`)
		case '\r':
			dst.WriteString(`\r`)
		case '\t':
			dst.WriteString(`\t`)
		default:
			if c < 0x20 {
				fmt.Fprintf(dst, `\u%04x`, c)
			} else {
				dst.WriteRune(c)
			}
		}
	}
	dst.WriteByte('"')
}

func fbQuotes(dst *strings.Builder, list []string) {
	dst.WriteByte('[')
	for i, s := range list {
		if i > 0 {
			dst.WriteByte(',')
		}
		fbQuote(dst, s)
	}
	dst.WriteByte(']')
}

func fbMeasureCanonical(dst *strings.Builder, m *Measure) {
	if m == nil {
		dst.WriteString("null,null")
		return
	}
	fmt.Fprintf(dst, "%d,", m.Bytes)
	fbQuote(dst, m.FNV)
}

// ID is `fallback:cli#<16 hex>` or `fallback:http#<16 hex>` (or skipped, truncated): the
// FNV-1a fingerprint of a canonical form of the identity (the status is not part of it).
func (e *Entry) ID() string {
	var b strings.Builder
	b.WriteByte('[')
	id := &e.Identity
	switch id.Kind {
	case IdentityCLI:
		fbQuotes(&b, id.Args)
		fmt.Fprintf(&b, ",%t,", id.Lossy)
		fbMeasureCanonical(&b, id.Stdin)
	case IdentityHTTP:
		fbQuote(&b, id.Method)
		b.WriteByte(',')
		fbQuote(&b, id.Path)
		b.WriteByte(',')
		fbMeasureCanonical(&b, id.Body)
	default:
		fmt.Fprintf(&b, "%d,", id.Bytes)
		fbQuote(&b, id.FNV)
	}
	b.WriteByte(']')
	return "fallback:" + e.KindName() + "#" + journalFNV([]byte(b.String()))
}

// Digest is the 16 digits of the id, to name a case.
func (e *Entry) Digest() string {
	id := e.ID()
	if i := strings.LastIndexByte(id, '#'); i >= 0 {
		return id[i+1:]
	}
	return ""
}

// Summary is a readable line: the command line or the request.
func (e *Entry) Summary() string {
	id := &e.Identity
	switch id.Kind {
	case IdentityCLI:
		words := make([]string, len(id.Args))
		for i, a := range id.Args {
			words[i] = fbShown(a)
		}
		return strings.Join(words, " ")
	case IdentityHTTP:
		return id.Method + " " + id.Path
	case IdentitySkipped:
		return fmt.Sprintf("<a fallback of %d bytes (fnv %s), too long to be journaled>", id.Bytes, id.FNV)
	}
	return fmt.Sprintf("<the journal was cut after %d bytes (fnv %s)>", id.Bytes, id.FNV)
}

// StoredLine is the line `--write` stores: the identity and the status only, in the order the
// front door writes them.
func (e *Entry) StoredLine() string {
	var b strings.Builder
	b.WriteString(`{"v":1,"kind":`)
	fbQuote(&b, e.KindName())
	id := &e.Identity
	switch id.Kind {
	case IdentityCLI:
		b.WriteString(`,"args":`)
		fbQuotes(&b, id.Args)
		if id.Lossy {
			b.WriteString(`,"lossy":true`)
		}
		if id.Stdin != nil {
			fmt.Fprintf(&b, `,"stdin_bytes":%d,"stdin_fnv":`, id.Stdin.Bytes)
			fbQuote(&b, id.Stdin.FNV)
		}
	case IdentityHTTP:
		b.WriteString(`,"method":`)
		fbQuote(&b, id.Method)
		b.WriteString(`,"path":`)
		fbQuote(&b, id.Path)
		if id.Body != nil {
			fmt.Fprintf(&b, `,"body_bytes":%d,"body_fnv":`, id.Body.Bytes)
			fbQuote(&b, id.Body.FNV)
		}
	default:
		fmt.Fprintf(&b, `,"bytes":%d,"fnv":`, id.Bytes)
		fbQuote(&b, id.FNV)
	}
	if e.Status != nil {
		fmt.Fprintf(&b, `,"status":%d`, *e.Status)
	}
	b.WriteByte('}')
	return b.String()
}

// fbShown is an argument shown to a person: quoted when needed so that it reads as it is.
func fbShown(arg string) string {
	plain := arg != ""
	for _, c := range arg {
		if !(c < 0x80 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-_./=:@%+,", c))) {
			plain = false
			break
		}
	}
	if plain {
		return arg
	}
	return fbDebug(arg)
}

// fbDebug is a string as Rust's `{:?}` writes it: \t \r \n \\ \" \' escaped, other control
// characters as \u{..}.
func fbDebug(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range s {
		switch c {
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case '\n':
			b.WriteString(`\n`)
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		default:
			if c < 0x20 || c == 0x7f {
				fmt.Fprintf(&b, `\u{%x}`, c)
			} else {
				b.WriteRune(c)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// journalRead is what a reading of the journal gives.
type journalRead struct {
	// entries, in line order, with their line number (from 1).
	entries []numberedEntry
	// skipped counts the `skipped` lines (too long to be written).
	skipped int
	faults  []string
}

type numberedEntry struct {
	line  int
	entry Entry
}

// readJournalText reads text, the content of the file named label, for an application of kind
// app. A line of another kind is a fault: it was not written by this application's front door.
func readJournalText(text, label string, app AppKind) journalRead {
	return fbReadAs(text, label, app, false)
}

// readStoredText reads the file stored by `--write`: like a journal, and it also accepts the
// `truncated` line (a journal that reached its bound), which the front door never writes.
func readStoredText(text, label string, app AppKind) journalRead {
	return fbReadAs(text, label, app, true)
}

// fbLines splits like Rust's `str::lines`: on \n, a trailing \r removed, no last empty line.
func fbLines(text string) []string {
	if text == "" {
		return nil
	}
	parts := strings.Split(text, "\n")
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	for i, p := range parts {
		parts[i] = strings.TrimSuffix(p, "\r")
	}
	return parts
}

func fbReadAs(text, label string, app AppKind, stored bool) journalRead {
	var out journalRead
	for i, line := range fbLines(text) {
		n := i + 1
		if strings.TrimSpace(line) == "" {
			continue
		}
		var faults []string
		if len(line) > journalMaxLine {
			faults = append(faults, fmt.Sprintf("the line is %d bytes, longer than a front door writes", len(line)))
		} else {
			v, err := jsonv.Parse([]byte(line))
			switch {
			case err != nil:
				faults = append(faults, fmt.Sprintf("not a JSON object: %s", strings.TrimPrefix(err.Error(), "jsonv: ")))
			case v.Kind() != jsonv.Object:
				faults = append(faults, fmt.Sprintf("not a JSON object: invalid type: %s, expected a JSON object", v.Kind()))
			default:
				entry, ok := fbLineOf(v.Members(), app, stored, &faults)
				if ok && len(faults) == 0 {
					if entry.Identity.Kind == IdentitySkipped {
						out.skipped++
					}
					out.entries = append(out.entries, numberedEntry{n, entry})
				}
			}
		}
		for _, f := range faults {
			out.faults = append(out.faults, fmt.Sprintf("%s:%d: %s", label, n, f))
		}
	}
	return out
}

var (
	fbCommonKeys = []string{"v", "kind"}
	fbCLIKeys    = []string{"args", "lossy", "stdin_bytes", "stdin_fnv", "status"}
	fbHTTPKeys   = []string{"method", "path", "body_bytes", "body_fnv", "status"}
	fbBytesKeys  = []string{"bytes", "fnv"}
)

func fbContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// fbU64 is a JSON number that is a whole number from 0 to 2^64-1, as serde_json's `as_u64`.
func fbU64(v jsonv.Value) (uint64, bool) {
	if v.Kind() != jsonv.Number {
		return 0, false
	}
	n, err := strconv.ParseUint(v.Literal(), 10, 64)
	return n, err == nil
}

func fbString(v jsonv.Value, ok bool) (string, bool) {
	if !ok || v.Kind() != jsonv.String {
		return "", false
	}
	return v.Str(), true
}

func fbLineOf(pairs []jsonv.Member, app AppKind, stored bool, faults *[]string) (Entry, bool) {
	seen := map[string]jsonv.Value{}
	for _, p := range pairs {
		if _, dup := seen[p.Key]; dup {
			*faults = append(*faults, fmt.Sprintf("the key `%s` is written twice", p.Key))
		}
		seen[p.Key] = p.Value
	}
	v, has := seen["v"]
	if n, ok := fbU64(v); has && ok {
		if n != 1 {
			*faults = append(*faults, fmt.Sprintf("`v` is %d: this reader knows version 1", n))
		}
	} else {
		*faults = append(*faults, "`v` must be the number 1")
	}
	kv, has := seen["kind"]
	kind, isString := fbString(kv, has)
	switch {
	case !isString:
		*faults = append(*faults, "`kind` must be a string: cli, http or skipped")
		return Entry{}, false
	case kind == "cli" || kind == "http" || kind == "skipped":
	case kind == "truncated" && stored:
	default:
		*faults = append(*faults, fmt.Sprintf("`kind` is \"%s\": expected cli, http or skipped", kind))
		return Entry{}, false
	}
	var allowed []string
	switch kind {
	case "cli":
		allowed = fbCLIKeys
	case "http":
		allowed = fbHTTPKeys
	default:
		allowed = fbBytesKeys
	}
	for _, p := range pairs {
		if !fbContains(fbCommonKeys, p.Key) && !fbContains(allowed, p.Key) {
			*faults = append(*faults, fmt.Sprintf("unknown key `%s` in a `%s` line", p.Key, kind))
		}
	}
	switch {
	case kind == "skipped" || kind == "truncated":
		// The size is not enough to identify: without the fingerprint of what was not written,
		// a waiver would silently cover any other fallback of the same size.
		d := fbMeasureOf(seen, "bytes", "fnv", faults)
		if d == nil {
			_, hasBytes := seen["bytes"]
			_, hasFNV := seen["fnv"]
			if !hasBytes && !hasFNV {
				*faults = append(*faults, fmt.Sprintf("a `%s` line needs `bytes` and `fnv` (16 lowercase hexadecimal digits)", kind))
			}
			return Entry{}, false
		}
		k := IdentitySkipped
		if kind == "truncated" {
			k = IdentityTruncated
		}
		return Entry{Identity: Identity{Kind: k, Bytes: d.Bytes, FNV: d.FNV}}, true
	case kind == "cli" && app == AppCLI, kind == "http" && app == AppHTTP:
	case app == AppLibrary:
		*faults = append(*faults, fmt.Sprintf("a `%s` line in a library: a library has no front door to journal", kind))
		return Entry{}, false
	default:
		other := "a CLI"
		if kind == "cli" {
			other = "an HTTP"
		}
		*faults = append(*faults, fmt.Sprintf("a `%s` line, but this is %s application", kind, other))
		return Entry{}, false
	}
	var identity Identity
	if kind == "cli" {
		identity = fbCLIIdentity(seen, faults)
	} else {
		identity = fbHTTPIdentity(seen, faults)
	}
	status := fbStatusOf(seen, kind == "cli", faults)
	return Entry{Identity: identity, Status: status}, true
}

func fbCLIIdentity(seen map[string]jsonv.Value, faults *[]string) Identity {
	args := []string{}
	if a, ok := seen["args"]; !ok || a.Kind() != jsonv.Array {
		*faults = append(*faults, "`args` must be an array of strings")
	} else {
		for _, item := range a.Items() {
			if item.Kind() != jsonv.String {
				*faults = append(*faults, "`args` holds something that is not a string")
				break
			}
			args = append(args, item.Str())
		}
	}
	lossy := false
	if l, ok := seen["lossy"]; ok {
		if l.Kind() == jsonv.Bool && l.Bool() {
			lossy = true
		} else {
			*faults = append(*faults, "`lossy` is written only as `true`")
		}
	}
	stdin := fbMeasureOf(seen, "stdin_bytes", "stdin_fnv", faults)
	return Identity{Kind: IdentityCLI, Args: args, Lossy: lossy, Stdin: stdin}
}

func fbHTTPIdentity(seen map[string]jsonv.Value, faults *[]string) Identity {
	mv, has := seen["method"]
	method, ok := fbString(mv, has)
	if ok && method != "" {
		for _, c := range method {
			if c <= ' ' || c > '~' {
				ok = false
				break
			}
		}
	} else {
		ok = false
	}
	if !ok {
		*faults = append(*faults, "`method` must be a word without spaces")
		method = ""
	}
	pv, has := seen["path"]
	path, ok := fbString(pv, has)
	if !ok || !strings.HasPrefix(path, "/") {
		*faults = append(*faults, "`path` must be a string that starts with /")
		path = ""
	}
	body := fbMeasureOf(seen, "body_bytes", "body_fnv", faults)
	if body != nil && body.Bytes == 0 {
		*faults = append(*faults, "`body_bytes` is 0: a request without a body writes neither key")
	}
	return Identity{Kind: IdentityHTTP, Method: method, Path: path, Body: body}
}

// fbMeasureOf is the length and fingerprint pair: both or neither, the fingerprint as 16
// lowercase hexadecimal digits.
func fbMeasureOf(seen map[string]jsonv.Value, bytesKey, fnvKey string, faults *[]string) *Measure {
	bv, hasB := seen[bytesKey]
	fv, hasF := seen[fnvKey]
	switch {
	case !hasB && !hasF:
		return nil
	case hasB && hasF:
		n, okB := fbU64(bv)
		f, okF := fbString(fv, true)
		if okF {
			okF = len(f) == 16
			for i := 0; okF && i < len(f); i++ {
				c := f[i]
				okF = c >= '0' && c <= '9' || c >= 'a' && c <= 'f'
			}
		}
		switch {
		case !okB:
			*faults = append(*faults, fmt.Sprintf("`%s` must be a whole number", bytesKey))
			return nil
		case !okF:
			*faults = append(*faults, fmt.Sprintf("`%s` must be 16 lowercase hexadecimal digits", fnvKey))
			return nil
		}
		return &Measure{Bytes: n, FNV: f}
	}
	*faults = append(*faults, fmt.Sprintf("`%s` and `%s` are written together or not at all", bytesKey, fnvKey))
	return nil
}

func fbStatusOf(seen map[string]jsonv.Value, cli bool, faults *[]string) *uint16 {
	value, ok := seen["status"]
	if !ok {
		if cli {
			*faults = append(*faults, "`status` is missing")
		}
		return nil
	}
	n, isNum := fbU64(value)
	if isNum {
		if cli && n <= 255 {
			c := uint16(n)
			return &c
		}
		if !cli && n >= uint64(httpStatusMin) && n <= uint64(httpStatusMax) {
			c := uint16(n)
			return &c
		}
	}
	if cli {
		*faults = append(*faults, "`status` must be an exit code, 0 to 255")
	} else {
		*faults = append(*faults, fmt.Sprintf("`status` must be an HTTP status, %d to %d", httpStatusMin, httpStatusMax))
	}
	return nil
}

// fbLessStatus orders statuses as Rust's Option<u16>: nil first.
func fbLessStatus(a, b *uint16) bool {
	switch {
	case a == nil:
		return b != nil
	case b == nil:
		return false
	}
	return *a < *b
}

// mergeEntries keeps one entry per identity, the best answer kept: an entry the original served
// once is served, even if another time it refused it. Sorted by identity.
func mergeEntries(entries []Entry) []Entry {
	var out []Entry
	for _, e := range entries {
		i := sort.Search(len(out), func(i int) bool { return compareIdentity(&out[i].Identity, &e.Identity) >= 0 })
		if i < len(out) && compareIdentity(&out[i].Identity, &e.Identity) == 0 {
			kept := &out[i]
			var better bool
			switch {
			case !kept.Served() && e.Served():
				better = true
			case kept.Served() && !e.Served():
				better = false
			default:
				better = fbLessStatus(e.Status, kept.Status)
			}
			if better {
				out[i] = e
			}
			continue
		}
		out = append(out, Entry{})
		copy(out[i+1:], out[i:])
		out[i] = e
	}
	return out
}

// fbIDCollisions are the ids that two distinct identities share: the id is a 64-bit fingerprint,
// and two entries that share it could be neither waived nor counted separately. The same
// identity twice is not a collision.
func fbIDCollisions(ids []string, identities []*Identity) []string {
	seen := map[string]*Identity{}
	var out []string
	for i, id := range ids {
		other, ok := seen[id]
		switch {
		case !ok:
			seen[id] = identities[i]
		case compareIdentity(other, identities[i]) != 0:
			out = append(out, fmt.Sprintf("two different entries have the id %s: %s and %s", id, other, identities[i]))
		}
	}
	return out
}

// fbCollisions are the id fbCollisions between these entries (see fbIDCollisions).
func fbCollisions(entries []Entry, idOf func(*Entry) string) []string {
	ids := make([]string, len(entries))
	identities := make([]*Identity, len(entries))
	for i := range entries {
		ids[i] = idOf(&entries[i])
		identities[i] = &entries[i].Identity
	}
	return fbIDCollisions(ids, identities)
}
