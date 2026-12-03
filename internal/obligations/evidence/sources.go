// Package evidence is `obligations --evidence`: it links each obligation of the registry to the
// recorded cases that exercise it, lists the ones no case exercises with a candidate input, reads
// go/obligations-bindings.toml and writes go/OBLIGATIONS.evidence.json. It is rust-anything's
// `obligations::evidence` module.
package evidence

// The recorded cases, read once: the CLI cases, the HTTP cases and the cases of each port module.
//
// Each format has a single reader here: the head of a CLI case `.toml`, the head of an HTTP case
// `.toml`, and `cases.jsonl`. Only what a rule uses is opened: not the `fs.base` folder of a
// case, nor its `.stdin`, `.body`, `.out`, `.effects`. Everything that is opened goes through
// Open: the file must stay under the root once its links are resolved and be a regular file
// (never a named pipe, which would block). What is refused is not read and is found in
// Refused, with the reason.
//
// A missing cases folder gives zero cases, not an error; a case `.toml` that cannot be read as a
// case is an error, so that it is not read as "no case".

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// CasesDir is where the recorded cases of an application live (rust-anything's
// `rust/app-cases`).
const CasesDir = app.CasesDir

// HTTPDir is the subfolder of CasesDir that holds the HTTP cases.
const HTTPDir = "http"

// ConfigFile is the recording configuration inside CasesDir.
const ConfigFile = app.ConfigFile

// NewAppCases is where an application started with `go-anything new` keeps its cases.
const NewAppCases = "spec/cases"

// casesFile is the name of the cases file of a port module.
const casesFile = core.CasesFile

// Opened is what opening a file of the repository gives: exactly one of Absent, a text, or a
// refusal with its reason.
type Opened struct {
	// Absent: it does not exist (neither it nor a link): this is not a refusal.
	Absent bool
	// Text is the content, when the file was read (IsText).
	Text string
	// Refused is the reason it exists but was not opened ("" when it was not refused).
	Refused string
	isText  bool
}

// IsText: the file was opened and read as text.
func (o Opened) IsText() bool { return o.isText }

// IsRefused: the file exists but was not opened.
func (o Opened) IsRefused() bool { return !o.Absent && !o.isText }

// OpenedBytes is Opened for bytes: a file that is not text is still read.
type OpenedBytes struct {
	Absent  bool
	Bytes   []byte
	Refused string
	isBytes bool
}

// IsBytes: the file was opened and read.
func (o OpenedBytes) IsBytes() bool { return o.isBytes }

// IsRefused: the file exists but was not opened.
func (o OpenedBytes) IsRefused() bool { return !o.Absent && !o.isBytes }

func absentBytes() OpenedBytes            { return OpenedBytes{Absent: true} }
func refusedBytes(why string) OpenedBytes { return OpenedBytes{Refused: why} }

// StaysInside: `path` under `root` stays under the root once its links are resolved. A path that
// cannot be resolved (it does not exist) stays inside: nothing leads elsewhere.
func StaysInside(root, path string) bool {
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return true
	}
	if abs, err := filepath.Abs(real); err == nil {
		real = abs
	}
	full, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		return true
	}
	if abs, err := filepath.Abs(full); err == nil {
		full = abs
	}
	return within(full, real)
}

func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// OpenBytes opens `rel` under `root` (resolved), only if it stays there once its links are
// resolved and if it is a regular file. The only place where this guard is written: Open is its
// text form.
func OpenBytes(root, rel string) OpenedBytes {
	path := filepath.Join(root, filepath.FromSlash(rel))
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return absentBytes()
		}
		return refusedBytes(fmt.Sprintf("could not be examined: %v", err))
	}
	if !StaysInside(root, rel) {
		return refusedBytes("a link that leaves the repository")
	}
	st, err := os.Stat(path)
	if err != nil {
		return refusedBytes("a link to nothing")
	}
	if !st.Mode().IsRegular() {
		return refusedBytes("not a regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return refusedBytes("could not be read")
	}
	return OpenedBytes{Bytes: data, isBytes: true}
}

// Open is the text of `rel`, under the same guard as OpenBytes.
func Open(root, rel string) Opened {
	b := OpenBytes(root, rel)
	switch {
	case b.Absent:
		return Opened{Absent: true}
	case !b.isBytes:
		return Opened{Refused: b.Refused}
	case !utf8.Valid(b.Bytes):
		return Opened{Refused: "could not be read as text"}
	}
	return Opened{Text: string(b.Bytes), isText: true}
}

// List is the names of the entries of `rel` under `root`, sorted. The folder must resolve under
// the root before it is listed; a missing folder has no entries. The error is the reason.
func List(root, rel string) ([]string, error) {
	path := filepath.Join(root, filepath.FromSlash(rel))
	if _, err := os.Lstat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []string{}, nil
		}
		return nil, fmt.Errorf("could not be examined: %v", err)
	}
	if !StaysInside(root, rel) {
		return nil, errors.New("a link that leaves the repository")
	}
	if st, err := os.Stat(path); err != nil || !st.IsDir() {
		return nil, errors.New("not a folder")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, fmt.Errorf("could not be listed: %v", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		// A name that is not UTF-8 cannot be written in a relative path: the entry would not be
		// reopened, while `replay` reads it. The whole folder is refused, never listed without it.
		if !utf8.ValidString(name) {
			return nil, fmt.Errorf("holds an entry whose name is not UTF-8 (`%s`)", strings.ToValidUTF8(name, "�"))
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// RecordedStatus is what a recorded CLI case expects of the exit.
type RecordedStatus struct {
	Kind StatusKind
	Code int // for StatusCode
}

// StatusKind tells the RecordedStatus variants apart.
type StatusKind int

// The status kinds.
const (
	StatusCode StatusKind = iota
	StatusFailed
	StatusInterrupted
	StatusSkipped
)

// RecordedStdin is where a CLI case's stdin is: the text in the `.toml` (Inline) or the file
// `<name>.stdin` (File, its name). The file is read by whoever needs it, under the guard.
type RecordedStdin struct {
	Inline *string
	File   string
}

// RecordedCase is a recorded CLI case, as much as the registry reads of it: the top of its
// `.toml`, nothing else.
type RecordedCase struct {
	Name string
	Args []string
	// EnvAdd holds the variables the case adds (`env.add`); a value that is not a string is "".
	EnvAdd map[string]string
	Status RecordedStatus
	Stdin  RecordedStdin
}

// RecordedCaseFrom reads the case `name` from the text of its `.toml`; an error when the text is
// not a case.
func RecordedCaseFrom(name, text string) (RecordedCase, error) {
	var doc map[string]any
	if err := toml.Unmarshal([]byte(text), &doc); err != nil {
		return RecordedCase{}, fmt.Errorf("parsing %s: %w", name, err)
	}
	c := RecordedCase{Name: name, Args: []string{}, EnvAdd: map[string]string{}}
	switch a := doc["args"].(type) {
	case nil:
	case []any:
		for _, item := range a {
			if s, ok := item.(string); ok {
				c.Args = append(c.Args, s)
			} else {
				c.Args = append(c.Args, tomlValueText(item))
			}
		}
	default:
		s, _ := a.(string)
		args, err := app.ShellSplit(s)
		if err != nil {
			return RecordedCase{}, err
		}
		if args != nil {
			c.Args = args
		}
	}
	if env, ok := doc["env"].(map[string]any); ok {
		if add, ok := env["add"].(map[string]any); ok {
			for k, v := range add {
				s, _ := v.(string)
				c.EnvAdd[k] = s
			}
		}
	}
	if item, ok := doc["status"]; ok {
		st, err := statusOf(item)
		if err != nil {
			return RecordedCase{}, fmt.Errorf("%s: %w", name, err)
		}
		c.Status = st
	}
	if s, ok := doc["stdin"].(string); ok {
		c.Stdin = RecordedStdin{Inline: &s}
	} else {
		c.Stdin = RecordedStdin{File: name + ".stdin"}
	}
	return c, nil
}

func statusOf(item any) (RecordedStatus, error) {
	switch s := item.(type) {
	case string:
		switch s {
		case "success":
			return RecordedStatus{Kind: StatusCode}, nil
		case "failed":
			return RecordedStatus{Kind: StatusFailed}, nil
		case "interrupted":
			return RecordedStatus{Kind: StatusInterrupted}, nil
		case "skipped":
			return RecordedStatus{Kind: StatusSkipped}, nil
		}
	case map[string]any:
		if code, ok := s["code"].(int64); ok {
			if code > math.MaxInt32 || code < math.MinInt32 {
				code = math.MaxInt32
			}
			return RecordedStatus{Kind: StatusCode, Code: int(code)}, nil
		}
	}
	return RecordedStatus{}, errors.New("unknown `status`")
}

// tomlValueText is a TOML value that is not a string written back as TOML.
func tomlValueText(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int64:
		return fmt.Sprint(x)
	case float64:
		return fmt.Sprint(x)
	}
	out, err := toml.Marshal(map[string]any{"v": v})
	if err != nil {
		return fmt.Sprint(v)
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "v ="))
}

// RecordedBody is the body a recorded request sends, as far as the top of its `.toml` says.
type RecordedBody struct {
	Kind  BodyKind
	Bytes []byte
}

// BodyKind tells the RecordedBody variants apart.
type BodyKind int

// The body kinds.
const (
	// BodyNone: the case sends no body.
	BodyNone BodyKind = iota
	// BodyBytes: the bytes sent, `request.body` as written or `request.body_base64` decoded.
	BodyBytes
	// BodyUnread: a body this reader does not hold (`body_file`, a `body_base64` that does not
	// decode, a body that is not a string, or two forms at once). It never explains a request.
	BodyUnread
)

// RecordedRequest is a recorded HTTP case, as much as the registry reads of it.
type RecordedRequest struct {
	Name   string
	Method string
	// Path is the request path without its query.
	Path string
	// FullPath is the request target as recorded, query included.
	FullPath string
	Body     RecordedBody
	Status   int
}

// RecordedRequestFrom reads the request of an HTTP case from the text of its `.toml`: the top of
// the case and nothing else. An error when the text is not a case.
func RecordedRequestFrom(name, text string) (RecordedRequest, error) {
	var doc map[string]any
	if err := toml.Unmarshal([]byte(text), &doc); err != nil {
		return RecordedRequest{}, fmt.Errorf("parsing %s: %w", name, err)
	}
	request, ok := doc["request"].(map[string]any)
	if !ok {
		return RecordedRequest{}, errors.New("no [request]")
	}
	response, ok := doc["response"].(map[string]any)
	if !ok {
		return RecordedRequest{}, errors.New("no [response]")
	}
	method, ok := request["method"].(string)
	if !ok {
		method = "GET"
	}
	full, ok := request["path"].(string)
	if !ok {
		return RecordedRequest{}, fmt.Errorf("%s: no request.path", name)
	}
	code, ok := response["status"].(int64)
	if !ok || code < 0 || code > 65535 {
		return RecordedRequest{}, fmt.Errorf("%s: no response.status", name)
	}
	path := full
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	return RecordedRequest{
		Name:     name,
		Method:   method,
		Path:     path,
		FullPath: full,
		Body:     recordedBody(request),
		Status:   int(code),
	}, nil
}

func recordedBody(request map[string]any) RecordedBody {
	body, hasBody := request["body"]
	b64, hasB64 := request["body_base64"]
	_, hasFile := request["body_file"]
	switch {
	case !hasBody && !hasB64 && !hasFile:
		return RecordedBody{Kind: BodyNone}
	case hasBody && !hasB64 && !hasFile:
		if s, ok := body.(string); ok {
			return RecordedBody{Kind: BodyBytes, Bytes: []byte(s)}
		}
	case !hasBody && hasB64 && !hasFile:
		if s, ok := b64.(string); ok {
			if data, err := base64.StdEncoding.Strict().DecodeString(s); err == nil {
				return RecordedBody{Kind: BodyBytes, Bytes: data}
			}
		}
	}
	return RecordedBody{Kind: BodyUnread}
}

// UnitCase is a case of a port module: its line (from 1) in `cases.jsonl` and its content.
type UnitCase struct {
	Line  int
	Value jsonv.Value
}

// UnitModule is a port module of the repository (`go/<name>` holding a bridge manifest), with its
// cases.
type UnitModule struct {
	// Folder is `go/<name>`, relative to the repository.
	Folder   string
	Manifest *core.Manifest
	Cases    []UnitCase
}

// Reference is the case reference of line `line` of the module's cases.
func (u *UnitModule) Reference(line int) string { return fmt.Sprintf("unit:%s:%d", u.Folder, line) }

// Sources are the recorded cases of a repository.
type Sources struct {
	CLI  []RecordedCase
	HTTP []RecordedRequest
	// Config is the recording configuration of the application, when it can be read.
	Config *app.Config
	Units  []UnitModule
	// Refused is what was not opened: `path: reason`.
	Refused []string
}

// IsNewApp: the repository is an application started with `go-anything new`, whose cases are in
// spec/cases and not in go/app-cases.
func IsNewApp(root string) bool {
	st, err := os.Stat(filepath.Join(root, filepath.FromSlash(NewAppCases), ConfigFile))
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	d, err := os.Stat(filepath.Join(root, filepath.FromSlash(CasesDir)))
	return err != nil || !d.IsDir()
}

// ReadSources reads the cases of the repository `root` (already resolved).
func ReadSources(root string) (*Sources, error) {
	// An application started with `go-anything new` keeps its cases in `spec/cases`, which
	// `replay` reads instead of `go/app-cases`. The registry reads only `go/app-cases`: rather
	// than say "no case" of a repository where `replay` replays some, the read stops.
	if IsNewApp(root) {
		return nil, fmt.Errorf("the recorded cases of this repository are in %s (an app started with `%s new`), which the obligation registry does not read: it reads %s only", NewAppCases, core.Name, CasesDir)
	}
	var refused []string
	cli, err := tomlCases(root, CasesDir, &refused, RecordedCaseFrom)
	if err != nil {
		return nil, err
	}
	http, err := tomlCases(root, CasesDir+"/"+HTTPDir, &refused, RecordedRequestFrom)
	if err != nil {
		return nil, err
	}
	configPath := CasesDir + "/" + ConfigFile
	var config *app.Config
	switch o := Open(root, configPath); {
	case o.IsText():
		var c app.Config
		if jsonUnmarshal([]byte(o.Text), &c) == nil {
			config = &c
		}
	case o.IsRefused():
		refused = append(refused, configPath+": "+o.Refused)
	}
	units := unitModules(root, &refused)
	return &Sources{CLI: cli, HTTP: http, Config: config, Units: units, Refused: sortedUnique(refused)}, nil
}

// References is every case reference that exists, to validate the bindings.
func (s *Sources) References() map[string]bool {
	out := map[string]bool{}
	for _, c := range s.CLI {
		out["cli:"+c.Name] = true
	}
	for _, c := range s.HTTP {
		out["http:"+c.Name] = true
	}
	for i := range s.Units {
		for _, c := range s.Units[i].Cases {
			out[s.Units[i].Reference(c.Line)] = true
		}
	}
	return out
}

// Skipped is the cases that exist but exercise nothing: a case marked `skipped`.
func (s *Sources) Skipped() map[string]bool {
	out := map[string]bool{}
	for _, c := range s.CLI {
		if c.Status.Kind == StatusSkipped {
			out["cli:"+c.Name] = true
		}
	}
	return out
}

// sortedUnique puts the refusals in a fixed order, one line per refusal.
func sortedUnique(refused []string) []string {
	out := slices.Clone(refused)
	sort.Strings(out)
	out = slices.Compact(out)
	if out == nil {
		out = []string{}
	}
	return out
}

// tomlCases reads the `.toml` files of the folder `dir` (without descending) with `parse`.
func tomlCases[T any](root, dir string, refused *[]string, parse func(name, text string) (T, error)) ([]T, error) {
	names, err := List(root, dir)
	if err != nil {
		*refused = append(*refused, dir+": "+err.Error())
		return nil, nil
	}
	var out []T
	for _, file := range names {
		if !strings.HasSuffix(file, ".toml") {
			continue
		}
		rel := dir + "/" + file
		o := Open(root, rel)
		switch {
		case o.Absent:
		case o.IsRefused():
			// A subfolder or a named pipe called `x.toml` is not a case, but it is reported.
			*refused = append(*refused, rel+": "+o.Refused)
		default:
			v, err := parse(strings.TrimSuffix(file, ".toml"), o.Text)
			if err != nil {
				return nil, fmt.Errorf("reading %s: %w", rel, err)
			}
			out = append(out, v)
		}
	}
	return out, nil
}

// unitModules is the port modules: `go/*/go-anything.json` of schema `bridge@1` whose root names
// this repository. A manifest of another schema, an unreadable one or one that names another
// repository is ignored: fewer cases read means more obligations without a case, the safe side.
func unitModules(root string, refused *[]string) []UnitModule {
	names, err := List(root, core.GoDir)
	if err != nil {
		*refused = append(*refused, core.GoDir+": "+err.Error())
		return nil
	}
	var out []UnitModule
	for _, name := range names {
		if u, ok := unitModule(root, name, refused); ok {
			out = append(out, u)
		}
	}
	return out
}

func unitModule(root, name string, refused *[]string) (UnitModule, bool) {
	folder := core.GoDir + "/" + name
	if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(folder))); err != nil || !st.IsDir() {
		return UnitModule{}, false
	}
	if !StaysInside(root, folder) {
		*refused = append(*refused, folder+": a link that leaves the repository")
		return UnitModule{}, false
	}
	manifestPath := folder + "/" + core.ManifestFile
	o := Open(root, manifestPath)
	switch {
	case o.Absent:
		return UnitModule{}, false
	case o.IsRefused():
		*refused = append(*refused, manifestPath+": "+o.Refused)
		return UnitModule{}, false
	}
	var m core.Manifest
	if jsonUnmarshal([]byte(o.Text), &m) != nil || m.Schema != core.ManifestSchema {
		return UnitModule{}, false
	}
	moduleDir := filepath.Join(root, filepath.FromSlash(folder))
	orig, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return UnitModule{}, false
	}
	realOrig, err := filepath.EvalSymlinks(orig)
	if err != nil {
		return UnitModule{}, false
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil || filepath.Clean(realOrig) != filepath.Clean(realRoot) {
		return UnitModule{}, false
	}
	casesPath := folder + "/" + casesFile
	var cases []UnitCase
	switch c := Open(root, casesPath); {
	case c.IsText():
		cases = ParseCases(c.Text)
	case c.IsRefused():
		*refused = append(*refused, casesPath+": "+c.Refused)
	}
	return UnitModule{Folder: folder, Manifest: &m, Cases: cases}, true
}

// ParseCases is the lines of `cases.jsonl` that are JSON objects; the line number counts blank
// lines.
func ParseCases(text string) []UnitCase {
	var out []UnitCase
	for i, l := range lines(text) {
		if strings.TrimSpace(l) == "" {
			continue
		}
		v, err := jsonv.Parse([]byte(l))
		if err != nil || v.Kind() != jsonv.Object {
			continue
		}
		out = append(out, UnitCase{Line: i + 1, Value: v})
	}
	return out
}

// lines splits like Rust's str::lines: `\n` or `\r\n`, no final empty line.
func lines(text string) []string {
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

// FNV16 is the FNV-1a 64 of the bytes of `s`, written as 16 hex digits (rust-anything's
// `standing::fnv16`).
func FNV16(s string) string {
	var hash uint64 = 0xcbf29ce484222325
	for i := 0; i < len(s); i++ {
		hash ^= uint64(s[i])
		hash *= 0x100000001b3
	}
	return fmt.Sprintf("%016x", hash)
}

// CheckTarget: the target is a plain file of the repository, or does not exist yet under a
// folder of the repository. A link that leaves (the file, or its `go` folder) is not written, nor
// a broken link: nothing says where the write would go.
func CheckTarget(root, rel string) error {
	dir := filepath.Join(root, core.GoDir)
	if _, err := os.Lstat(dir); err == nil {
		st, err := os.Stat(dir)
		if err != nil || !st.IsDir() || !StaysInside(root, core.GoDir) {
			return fmt.Errorf("%s is a link that leaves the repository or not a folder: nothing is written", core.GoDir)
		}
	}
	file := filepath.Join(root, filepath.FromSlash(rel))
	if _, err := os.Lstat(file); err == nil {
		st, err := os.Stat(file)
		if err != nil || !st.Mode().IsRegular() || !StaysInside(root, rel) {
			return fmt.Errorf("%s is a link that leaves the repository or not a regular file: nothing is written", rel)
		}
	}
	return nil
}

var tempCounter atomic.Uint64

// tempTries is how many temporary file names are tried before giving up.
const tempTries = 16

// WriteInRepo writes `data` to `rel` under `root`: CheckTarget first, then a temporary file
// created next to the target (never through a link planted in advance) renamed over it. The
// permissions of a plain file already there pass to the new one.
func WriteInRepo(root, rel string, data string) error {
	if err := CheckTarget(root, rel); err != nil {
		return err
	}
	target := filepath.Join(root, filepath.FromSlash(rel))
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %v", dir, err)
	}
	name := filepath.Base(target)
	var temp string
	var file *os.File
	var lastErr error
	for range tempTries {
		n := tempCounter.Add(1) - 1
		candidate := filepath.Join(dir, fmt.Sprintf(".%s.%d.%x.%d.tmp", name, os.Getpid(), time.Now().UnixNano(), n))
		f, err := os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			temp, file = candidate, f
			break
		}
		lastErr = err
		if !errors.Is(err, fs.ErrExist) {
			break
		}
	}
	if file == nil {
		return fmt.Errorf("could not write %s: %v", rel, lastErr)
	}
	_, err := file.WriteString(data)
	if err == nil {
		err = file.Sync()
	}
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("could not write %s: %v", rel, err)
	}
	if st, err := os.Lstat(target); err == nil && st.Mode().IsRegular() {
		_ = os.Chmod(temp, st.Mode().Perm())
	}
	if err := os.Rename(temp, target); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("could not write %s: %v", rel, err)
	}
	return nil
}
