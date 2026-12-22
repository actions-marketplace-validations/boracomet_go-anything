package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/boracomet/go-anything/internal/effects"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/personaldata"
)

// RecordOptions are `app record`'s flags. A nil pointer or slice keeps what was saved.
type RecordOptions struct {
	Repo string
	// Run is the command that runs the original; the saved one when empty.
	Run []string
	// Inputs is an `--inputs` file: one {"name", "args", "stdin", "env", "files", "remove"} per line.
	Inputs string
	// Normalize are built-in normalizer names, or `name=regex` for your own.
	Normalize []string
	Name      string
	Traps     bool
	// TimeoutSecs is how long a run may take; 0 is refused.
	TimeoutSecs *uint64
	// HTTP records a server (true), drops a saved server setting (false), or keeps the saved
	// mode (nil). The server options below are the Server implementation's to read.
	HTTP       *bool
	Port       *int
	ServerArgs []string // nil keeps the saved ones; NoServerArgs clears them
	NoArgs     bool
	PaceMS     *uint64
	ReadySecs  *uint64
	ReadyReq   string
	Fresh      []string // nil keeps the saved list; an empty non-nil list clears it
	Tolerance  *float64 // 0 removes it
	FloatFiles []string // `path=f32le` or `path=f64le`; empty keeps the saved ones
	AllowLarge bool
	ServerOnly bool // a server-only option was given, which implies --http
	// Stderr (a CLI) and ErrorBodies (a server) are `exact` or `status-only`: how the error text
	// of a case is compared. Nil keeps what was saved.
	Stderr, ErrorBodies *string
	// Effects are what --effects, --effect-env, --effect-response, --db-reset and --db-dump ask
	// for (effects.FromArgs); nil keeps the saved ones.
	Effects *effects.Config
	// Sandbox runs the original with no network, the repository read-only and a CPU limit and,
	// on Linux only, a memory limit (process.Sandbox); loopback stays open for a server and the
	// effect sinks where the sandbox allows it (macOS).
	Sandbox bool
	Context context.Context
}

// NoiseKind is how the original's two runs disagreed.
type NoiseKind string

const (
	// Values within lines changed (times, ids): those parts are wildcards now.
	NoiseValues NoiseKind = "values"
	// Order: the same lines in another order; replay compares them in any order.
	NoiseOrder NoiseKind = "order"
	// Lines: a different number of lines; that stretch is a `...` that matches anything.
	NoiseLines NoiseKind = "lines"
)

// Noise is one output of a case the original's runs disagreed on.
type Noise struct {
	Case  string    `json:"case"`
	Field string    `json:"field"`
	Kind  NoiseKind `json:"kind"`
}

// RecordOutcome is what `app record` did.
type RecordOutcome struct {
	Dir             string   `json:"dir"`
	Run             []string `json:"run"`
	Cases           int      `json:"cases"`
	Examples        int      `json:"examples"`
	Inputs          int      `json:"inputs"`
	DuplicateInputs []string `json:"duplicate_inputs,omitempty"`
	// PersonalData names the lines of the inputs file that look like personal data or a key.
	PersonalData *personaldata.Found `json:"personal_data,omitempty"`
	NoArgs       int                 `json:"no_args,omitempty"`
	Traps        int                 `json:"traps"`
	TrapsDropped int                 `json:"traps_dropped,omitempty"`
	// Noisy are the cases whose two runs differed; Noise says where and how.
	Noisy []string `json:"noisy"`
	Noise []Noise  `json:"noise"`
	// Unstable are cases whose exit code or written files differed between the two runs.
	Unstable []string `json:"unstable"`
	// SameFailure is the last line of the error every case (two or more) failed with the same
	// way: the original most likely never ran.
	SameFailure string `json:"same_failure,omitempty"`
	// TimedOut are cases not written: the original timed out on them.
	TimedOut []string `json:"timed_out"`
	Recorded []string `json:"recorded"`
	// SkippedExamples are `curl` lines in the docs the recorder could not read (servers).
	SkippedExamples []string `json:"skipped_examples,omitempty"`
	// Stale are cases the last recording wrote and this one did not: removed.
	Stale []string `json:"stale"`
	// Kept are cases in the folder no recording wrote (by hand): left in place.
	Kept []string `json:"kept"`
	// Config is the configuration this recording saved.
	Config *Config `json:"-"`
	// Dumped are the `--dumped` files, with the cases whose write the dump did not show.
	Dumped []DumpedFile `json:"dumped,omitempty"`
	// Saved says what `--stderr` and `--error-bodies` saved, or why one was left out.
	Saved []string `json:"saved,omitempty"`
}

// checkTimeout refuses a timeout of 0.
func checkTimeout(secs *uint64) error {
	if secs != nil && *secs == 0 {
		return errors.New("--timeout must be at least 1 second")
	}
	return nil
}

// recorded is a case settled from the original's two runs.
type recorded struct {
	stdout, stderr []byte
	effects        []byte // nil without --effects or --db-dump
	status         runStatus
	written        map[string][]byte
	removed        []string
	binary         bool
	noise          []fieldNoise
	across         []string
	unstable       bool
}

type fieldNoise struct {
	field string
	kind  NoiseKind
}

func sameLinesAnyOrder(a, b string) bool {
	la, lb := lines(a), lines(b)
	slices.Sort(la)
	slices.Sort(lb)
	return slices.Equal(la, lb)
}

// settleText is the recorded form of two runs' text: the same text, the same lines in another
// order, or the merge with wildcards. Bytes that are not UTF-8 are kept from the first run.
func settleText(n *Normalizers, a, b []byte) (out []byte, kind NoiseKind, binary bool) {
	if !utf8.Valid(a) || !utf8.Valid(b) {
		if bytes.Equal(a, b) {
			return a, "", true
		}
		return a, NoiseValues, true
	}
	x, y := n.apply(string(a)), n.apply(string(b))
	switch {
	case x == y || (n.keyOrder && n.canonical(x) == n.canonical(y)):
		return []byte(x), "", false
	case sameLinesAnyOrder(x, y):
		return []byte(x), NoiseOrder, false
	}
	merged := mergeNoise(x, y)
	for _, l := range strings.Split(merged, "\n") {
		if l == lineWildcard {
			return []byte(merged), NoiseLines, false
		}
	}
	return []byte(merged), NoiseValues, false
}

func settle(n *Normalizers, c *Case, one, two *runResult) *recorded {
	bin := !utf8.Valid(one.stdout) || !utf8.Valid(one.stderr) || !utf8.Valid(two.stdout) || !utf8.Valid(two.stderr)
	stream := func(a, b []byte) ([]byte, NoiseKind) {
		if bin {
			if bytes.Equal(a, b) {
				return a, ""
			}
			return a, NoiseValues
		}
		out, kind, _ := settleText(n, a, b)
		return out, kind
	}
	stdout, outNoise := stream(one.stdout, two.stdout)
	stderr, errNoise := stream(one.stderr, two.stderr)
	w1, w2 := one.written(c), two.written(c)
	pairs := n.pairFiles(sortedKeys(w1), sortedKeys(w2))
	rec := &recorded{stdout: stdout, stderr: stderr, status: one.status, removed: one.removed, binary: bin, written: map[string][]byte{}}
	rec.unstable = one.status != two.status || !slices.Equal(one.removed, two.removed) || len(w1) != len(w2) ||
		len(pairs) != len(w1) || (bin && (outNoise != "" || errNoise != ""))
	var fxNoise NoiseKind
	if one.effects != nil && two.effects != nil {
		rec.effects, fxNoise, _ = settleText(n, one.effects, two.effects)
	}
	for _, f := range []fieldNoise{{"stdout", outNoise}, {"stderr", errNoise}, {EffectsExt, fxNoise}} {
		if f.kind != "" {
			rec.noise = append(rec.noise, f)
		}
	}
	if !bin {
		if n.crossesLines(one.stdout, two.stdout) {
			rec.across = append(rec.across, "stdout")
		}
		if n.crossesLines(one.stderr, two.stderr) {
			rec.across = append(rec.across, "stderr")
		}
	}
	for _, path := range sortedKeys(w1) {
		a := w1[path]
		b := a
		if other, ok := pairs[path]; ok {
			if data, ok := w2[other]; ok {
				b = data
			}
		}
		if n.isDumped(path) {
			// Two runs of one SQLite can leave other bytes for the same rows.
			rec.written[path] = a
			continue
		}
		data, kind, fileBin := settleText(n, a, b)
		if !fileBin && n.crossesLines(a, b) {
			rec.across = append(rec.across, fileField(path))
		}
		rec.unstable = rec.unstable || (fileBin && kind != "")
		if kind != "" {
			rec.noise = append(rec.noise, fieldNoise{fileField(path), kind})
		}
		rec.written[path] = data
	}
	return rec
}

// literalWildcards are the fields where the original printed wildcard syntax itself and its
// two runs also differ there: the recording could not tell its text from its own wildcards.
func literalWildcards(c *Case, one, two *runResult, rec *recorded) []string {
	text := func(b []byte) bool { return hasWildcardText(string(b)) }
	w1, w2 := one.written(c), two.written(c)
	var out []string
	for _, nz := range rec.noise {
		if nz.kind == NoiseOrder {
			continue
		}
		hit := false
		switch nz.field {
		case "stdout":
			hit = text(one.stdout) || text(two.stdout)
		case "stderr":
			hit = text(one.stderr) || text(two.stderr)
		case EffectsExt:
			hit = text(one.effects) || text(two.effects)
		default:
			if path, ok := strings.CutPrefix(nz.field, "file "); ok {
				hit = text(w1[path]) || text(w2[path])
			}
		}
		if hit {
			out = append(out, nz.field)
		}
	}
	return out
}

// secretNameParts are parts of an environment variable's name that say its value is a secret.
var secretNameParts = []string{"SECRET", "TOKEN", "PASSWORD", "PASSWD", "PASSPHRASE", "CREDENTIAL", "API_KEY", "PRIVATE_KEY"}

// leakedValues are the secret-looking environment variables (this process's, and extra) whose
// value is in one of texts. Names only, never values.
func leakedValues(texts [][]byte, extra map[string]string) []string {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	for k, v := range extra {
		env[k] = v
	}
	var found []string
	for _, name := range sortedKeys(env) {
		value := env[name]
		upper := strings.ToUpper(name)
		secret := false
		for _, part := range secretNameParts {
			secret = secret || strings.Contains(upper, part)
		}
		if !secret || utf8.RuneCountInString(value) < 8 {
			continue
		}
		for _, t := range texts {
			if bytes.Contains(t, []byte(value)) {
				found = append(found, name)
				break
			}
		}
	}
	return found
}

func leakedSecrets(c *Case, rec *recorded) []string {
	texts := [][]byte{rec.stdout, rec.stderr, rec.effects, c.Stdin, []byte(strings.Join(c.Args, "\n"))}
	for _, data := range rec.written {
		texts = append(texts, data)
	}
	return leakedValues(texts, c.Env)
}

// sameFailure is the last line of the standard error every recorded case printed, when there
// are two or more and all failed the same way.
func sameFailure(recs []*recorded) string {
	if len(recs) < 2 {
		return ""
	}
	first := recs[0]
	for _, r := range recs[1:] {
		if r.status != first.status || !bytes.Equal(r.stderr, first.stderr) {
			return ""
		}
	}
	if first.status.kind == exited && first.status.code == 0 {
		return ""
	}
	ls := strings.Split(string(first.stderr), "\n")
	for i := len(ls) - 1; i >= 0; i-- {
		if t := strings.TrimSpace(ls[i]); t != "" {
			return t
		}
	}
	return ""
}

// originalRuntime is the interpreter's version line, when the command is one it knows.
func originalRuntime(repo string, run []string) map[string]string {
	found := map[string]string{}
	if len(run) == 0 || strings.ContainsAny(run[0], `/\`) {
		return found
	}
	program := run[0]
	known := []string{"node", "nodejs", "python", "python3", "ruby", "php", "deno", "bun", "java"}
	if !slices.Contains(known, stem(program)) {
		return found
	}
	flag := "--version"
	if stem(program) == "java" {
		flag = "-version"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, flag)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		return found
	}
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "Picked up") {
			found["runtime"] = program + " " + l
			break
		}
	}
	return found
}

// recordLock is held across one recording of a repository, so two take turns.
type recordLock struct{ f *os.File }

func takeRecordLock(repo string) (*recordLock, error) {
	dir := filepath.Join(repo, core.GoDir, ".app-record")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("creating %s: %w", dir, err)
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%s must be a directory", dir)
	}
	f, err := os.OpenFile(filepath.Join(dir, "app-record.lock"), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	l := &recordLock{f}
	if err := ignoreRecordFiles(filepath.Join(dir, ".gitignore")); err != nil {
		l.release()
		return nil, err
	}
	return l, nil
}

// recordIgnoreRules keep the lock, the ignore file and a repair staged beside it (by process ID
// and sequence) out of git.
const recordIgnoreRules = "/.gitignore\n/app-record.lock\n/.gitignore.go-anything.[0-9]*.[0-9]*.tmp\n"

var ignoreSeq atomic.Int64

// ignoreRecordFiles writes the ignore rules, or adds the ones a previous write left out; the
// recording lock serializes the repair. A file that is not a regular one is refused, untouched.
func ignoreRecordFiles(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err == nil {
		_, err = f.WriteString(recordIgnoreRules)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("writing %s: %w", path, err)
		}
		return nil
	}
	if !errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("creating %s: %w", path, err)
	}
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, line := range bytes.Split(content, []byte("\n")) {
		have[string(bytes.TrimSuffix(line, []byte("\r")))] = true
	}
	grown := append([]byte(nil), content...)
	for _, rule := range strings.Split(strings.TrimSuffix(recordIgnoreRules, "\n"), "\n") {
		if have[rule] {
			continue
		}
		if len(grown) > 0 && grown[len(grown)-1] != '\n' {
			grown = append(grown, '\n')
		}
		grown = append(grown, rule...)
		grown = append(grown, '\n')
	}
	if len(grown) == len(content) {
		return nil
	}
	tmp := fmt.Sprintf("%s.go-anything.%d.%d.tmp", path, os.Getpid(), ignoreSeq.Add(1))
	if err := os.WriteFile(tmp, grown, 0o644); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("writing %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	return nil
}

func (l *recordLock) release() {
	unlockFile(l.f)
	l.f.Close()
}

// pendingSnapshot is a `--fresh` snapshot taken beside dest, which it replaces only once
// committed: a failed recording keeps the last one.
type pendingSnapshot struct{ dir, dest string }

func takeSnapshot(repo string, fresh []string, dest string) (*pendingSnapshot, error) {
	s := &pendingSnapshot{dest: dest}
	if len(fresh) == 0 {
		return s, nil
	}
	pending := dest + ".pending"
	os.RemoveAll(pending)
	for _, p := range fresh {
		clean := strings.TrimSuffix(p, "/")
		if !safeRelative(clean) {
			return nil, fmt.Errorf("--fresh `%s`: give a path inside the repository, relative to it", p)
		}
		from := filepath.Join(repo, filepath.FromSlash(clean))
		st, err := os.Stat(from)
		if err != nil {
			os.RemoveAll(pending)
			return nil, fmt.Errorf("--fresh `%s`: no such file or folder", p)
		}
		to := filepath.Join(pending, filepath.FromSlash(clean))
		if strings.HasSuffix(p, "/") && st.IsDir() {
			to = pending
		}
		if err := copyTree(from, to); err != nil {
			os.RemoveAll(pending)
			return nil, err
		}
	}
	if err := os.MkdirAll(pending, 0o755); err != nil {
		return nil, err
	}
	s.dir = pending
	return s, nil
}

func (s *pendingSnapshot) path() string { return s.dir }

// commit puts the snapshot in place of the last one.
func (s *pendingSnapshot) commit() error {
	if s.dir == "" {
		return nil
	}
	old := s.dest + ".old"
	os.RemoveAll(old)
	moved := os.Rename(s.dest, old) == nil
	if err := os.Rename(s.dir, s.dest); err != nil {
		if moved {
			os.Rename(old, s.dest)
		}
		os.RemoveAll(s.dir)
		s.dir = ""
		return fmt.Errorf("replacing %s: %w", s.dest, err)
	}
	os.RemoveAll(old)
	s.dir = ""
	return nil
}

// discard removes a snapshot that was not committed, and the cases folder when the snapshot is all
// it held: a refused first recording leaves no empty folder that reads as a recording.
func (s *pendingSnapshot) discard() {
	if s.dir != "" {
		os.RemoveAll(s.dir)
		os.Remove(filepath.Dir(s.dest))
		s.dir = ""
	}
}

// Record runs the original on its cases twice each and writes them to go/app-cases.
func Record(opts RecordOptions) (*RecordOutcome, error) {
	if err := checkTimeout(opts.TimeoutSecs); err != nil {
		return nil, err
	}
	for _, spec := range opts.Normalize {
		if _, _, _, err := customNormalizer(spec); err != nil {
			return nil, err
		}
	}
	if opts.Tolerance != nil {
		if err := mismatch.CheckTolerance(*opts.Tolerance); err != nil {
			return nil, err
		}
		if *opts.Tolerance > mismatch.LargeTolerance && !opts.AllowLarge {
			return nil, fmt.Errorf("--float-tolerance %v is above %v, which forgives differences that are not rounding (every verdict then counts them as matches); use a smaller one such as 1e-9, or pass --allow-large-tolerance if you mean it", *opts.Tolerance, mismatch.LargeTolerance)
		}
	}
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(repo); err == nil {
		repo = real
	}
	if st, err := os.Stat(repo); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("no folder %s", opts.Repo)
	}
	// Refused before the lock folder is made, so a refusal leaves nothing behind (upstream #1744,
	// #2192): no command says why, a program that is not there is named.
	existing, err := LoadConfig(repo)
	if err != nil {
		return nil, err
	}
	var run []string
	switch {
	case len(opts.Run) > 0:
		run = opts.Run
	case existing != nil:
		run = existing.Run
	default:
		return nil, fmt.Errorf("no %s in %s: give the command that runs the original after `--`, e.g. `%s app record %s -- python3 cli.py`",
			ConfigFile, opts.Repo, core.Name, ShellQuote(opts.Repo))
	}
	if len(run) > 0 && len(opts.Run) > 0 {
		if err := checkProgram(repo, run[0]); err != nil {
			return nil, err
		}
	}
	lock, err := takeRecordLock(repo)
	if err != nil {
		return nil, err
	}
	defer lock.release()
	config := NewConfig("app")
	if existing != nil {
		config.Normalize = append(config.Normalize, existing.Normalize...)
		config.Normalizers = map[string]string{}
		for k, v := range existing.Normalizers {
			config.Normalizers[k] = v
		}
	}
	for _, spec := range opts.Normalize {
		name, pattern, custom, _ := customNormalizer(spec)
		switch {
		case custom:
			if config.Normalizers == nil {
				config.Normalizers = map[string]string{}
			}
			config.Normalizers[name] = pattern
		case !slices.Contains(config.Normalize, spec):
			config.Normalize = append(config.Normalize, spec)
		}
	}
	if len(config.Normalizers) == 0 {
		config.Normalizers = nil
	}
	inferred := func(run []string) string {
		if names := appNames(repo, run, ""); len(names) > 0 {
			return names[0]
		}
		return "app"
	}
	explicit := opts.Name
	if explicit == "" && existing != nil && (len(opts.Run) == 0 || slices.Equal(existing.Run, opts.Run) || existing.Name != inferred(existing.Run)) {
		explicit = existing.Name
	}
	names := appNames(repo, run, explicit)
	config.Name = explicit
	if config.Name == "" {
		config.Name = "app"
		if len(names) > 0 {
			config.Name = names[0]
		}
	}
	config.Run = run
	switch {
	case opts.TimeoutSecs != nil:
		config.TimeoutSecs = *opts.TimeoutSecs
	case existing != nil:
		config.TimeoutSecs = existing.TimeoutSecs
	}
	if config.TimeoutSecs < 1 {
		return nil, fmt.Errorf("--timeout must be at least 1 second (saved timeout_secs in %s is 0; pass --timeout 1 or higher)", ConfigFile)
	}
	switch {
	case opts.Tolerance != nil && *opts.Tolerance > 0:
		config.FloatTolerance = opts.Tolerance
	case opts.Tolerance == nil && existing != nil:
		config.FloatTolerance = existing.FloatTolerance
	}
	if len(opts.FloatFiles) > 0 {
		config.FloatFiles = map[string]string{}
		for _, spec := range opts.FloatFiles {
			i := strings.LastIndex(spec, "=")
			if i < 0 {
				return nil, fmt.Errorf("--float-file `%s`: use PATH=f32le or PATH=f64le", spec)
			}
			if _, err := floatWidth(spec[i+1:]); err != nil {
				return nil, err
			}
			config.FloatFiles[spec[:i]] = spec[i+1:]
		}
	} else if existing != nil {
		config.FloatFiles = existing.FloatFiles
	}
	switch {
	case opts.Fresh != nil:
		config.Fresh = opts.Fresh
		if len(config.Fresh) == 0 {
			config.Fresh = nil
		}
	case existing != nil:
		config.Fresh = existing.Fresh
	}
	var saved *effects.Config
	if existing != nil {
		saved = existing.Effects
	}
	config.Effects = effects.Merge(saved, opts.Effects)
	if opts.HTTP != nil && !*opts.HTTP && opts.ServerOnly {
		return nil, errors.New("--no-http cannot be combined with --http, --port, --arg, --pace, --ready-timeout or --ready")
	}
	server := (opts.HTTP != nil && *opts.HTTP) || opts.ServerOnly ||
		(opts.HTTP == nil && existing != nil && existing.IsServer())
	if server {
		if existing != nil && existing.IsServer() {
			config.HTTP = existing.HTTP
		} else {
			config.HTTP = json.RawMessage(`{}`)
		}
	}
	if err := checkDumped(config.Effects, server); err != nil {
		return nil, err
	}
	said, err := errorText(config, existing, opts, server)
	if err != nil {
		return nil, err
	}
	norm, err := NewNormalizers(config)
	if err != nil {
		return nil, err
	}
	out, err := recordApp(repo, config, existing, norm, names, opts, server)
	if out != nil {
		out.Saved = said
	}
	return out, err
}

// recordApp records a server or a CLI.
func recordApp(repo string, config, existing *Config, norm *Normalizers, names []string, opts RecordOptions, server bool) (*RecordOutcome, error) {
	if server {
		s, err := theServer()
		if err != nil {
			return nil, err
		}
		// A server's `--fresh` paths are its own setting (`http.fresh`).
		config.Fresh = nil
		ctx := opts.Context
		if ctx == nil {
			ctx = context.Background()
		}
		return s.Record(ctx, ServerRecord{Repo: repo, Config: config, Existing: existing, Normalizers: norm, Options: opts})
	}
	return recordCLI(repo, config, existing, norm, names, opts)
}

type planned struct {
	name string
	c    *Case
}

func recordCLI(repo string, config, existing *Config, norm *Normalizers, names []string, opts RecordOptions) (*RecordOutcome, error) {
	examples := findExamples(repo, names)
	var inputs []namedCase
	var personal *personaldata.Found
	if opts.Inputs != "" {
		var err error
		if inputs, personal, err = readCheckedInputs(opts.Inputs); err != nil {
			return nil, err
		}
	}
	var plan []planned
	seen := map[string]string{} // case key -> the name it was planned under
	taken := map[string]bool{}
	push := func(prefix string, n int, given string, c *Case) (string, bool) {
		if first, dup := seen[c.key()]; dup {
			return first, false
		}
		base := givenSlug(given)
		if given == "" || base == "" {
			base = fmt.Sprintf("%s-%03d", prefix, n)
			if len(c.Args) > 0 {
				if s := slug(c.Args[0]); s != "" {
					base += "-" + s
				}
			}
		}
		name := reserveName(taken, base, n)
		seen[c.key()] = name
		plan = append(plan, planned{name, c})
		return name, true
	}
	var bases []*Case
	counts := [3]int{}
	for _, c := range examples {
		if _, ok := push("example", counts[0]+1, "", c); ok {
			counts[0]++
			bases = append(bases, c)
		}
	}
	var duplicates []string
	for _, in := range inputs {
		label := in.name
		if label == "" {
			label = strings.Join(in.c.Args, " ")
			if label == "" {
				label = "(no arguments)"
			}
		}
		if first, ok := push("input", counts[1]+1, in.name, in.c); ok {
			counts[1]++
			bases = append(bases, in.c)
		} else {
			duplicates = append(duplicates, fmt.Sprintf("%s (%s)", label, first))
		}
	}
	noArgsName := ""
	if len(bases) == 0 {
		c := newCase([]string{})
		if name, ok := push("example", 1, "no-args", c); ok {
			noArgsName = name
		}
		bases = append(bases, c)
	}
	trapsDropped := 0
	if opts.Traps {
		traps, dropped := trapCases(bases)
		trapsDropped = dropped
		for _, c := range traps {
			if _, ok := push("trap", counts[2]+1, "", c); ok {
				counts[2]++
			}
		}
	}
	dir := Dir(repo)
	snapshot, err := takeSnapshot(repo, config.Fresh, filepath.Join(dir, FreshDir))
	if err != nil {
		return nil, err
	}
	defer snapshot.discard()
	timeout := time.Duration(config.TimeoutSecs) * time.Second
	type pair struct {
		one, two *runResult
		err      error
	}
	probe := config.Effects != nil && len(config.Effects.Dumped) > 0
	runTwice := func(p planned) pair {
		sandbox, err := tempDir("run")
		if err != nil {
			return pair{err: err}
		}
		defer os.RemoveAll(sandbox)
		one, err := runCaseIn(sandbox, config.Run, repo, p.c, timeout, snapshot.path(), config.Effects, opts.Sandbox, probe)
		if err != nil {
			return pair{err: err}
		}
		two, err := runCase(config.Run, repo, p.c, timeout, snapshot.path(), config.Effects, opts.Sandbox)
		return pair{one, two, err}
	}
	var runs []pair
	if config.Effects.Serial() {
		// The cases share a database: one at a time.
		for _, p := range plan {
			runs = append(runs, runTwice(p))
		}
	} else {
		runs = parMap(plan, runTwice)
	}
	out := &RecordOutcome{
		Dir: dir, Run: config.Run, Examples: counts[0], Inputs: counts[1], DuplicateInputs: duplicates, PersonalData: personal,
		Traps: counts[2], TrapsDropped: trapsDropped,
		Noisy: []string{}, Noise: []Noise{}, Unstable: []string{}, TimedOut: []string{}, Recorded: []string{},
		Stale: []string{}, Kept: []string{},
	}
	type settled struct {
		name string
		c    *Case
		rec  *recorded
	}
	var done []settled
	var literal []string
	var seenDumps []seenCase
	for k, p := range plan {
		r := runs[k]
		if r.err != nil {
			return nil, r.err
		}
		for _, fx := range [][]byte{r.one.effects, r.two.effects} {
			if failure := effects.DumpFailure(fx); failure != "" {
				return nil, fmt.Errorf("case %s: --db-dump failed while recording (%s): fix the command, since a failed dump would be recorded as the database state to match", p.name, effects.DumpFailureReason(failure))
			}
		}
		if r.one.status.kind == timedOut || r.two.status.kind == timedOut {
			out.TimedOut = append(out.TimedOut, p.name)
			continue
		}
		rec := settle(norm, p.c, r.one, r.two)
		for _, field := range literalWildcards(p.c, r.one, r.two, rec) {
			literal = append(literal, fmt.Sprintf("%s (%s)", p.name, field))
		}
		done = append(done, settled{p.name, p.c, rec})
		if probe {
			seen := seenCase{name: p.name, probes: r.one.probes, effects: rec.effects}
			for _, nz := range rec.noise {
				if nz.field == EffectsExt {
					seen.unordered, seen.wild = nz.kind == NoiseOrder, nz.kind != NoiseOrder
				}
			}
			seenDumps = append(seenDumps, seen)
		}
	}
	if out.Dumped, err = judgeDumped(config.Effects, norm, seenDumps); err != nil {
		return nil, err
	}
	if len(literal) > 0 {
		return nil, fmt.Errorf("the original prints `[..]` or a `...` line itself in %s, and its two runs also differ there: the recording would read that text as a wildcard. Make the runs agree (`--normalize name=regex` for the part that changes) and record again", strings.Join(literal, ", "))
	}
	var leaked []string
	for _, s := range done {
		for _, v := range leakedSecrets(s.c, s.rec) {
			leaked = append(leaked, fmt.Sprintf("%s ($%s)", s.name, v))
		}
	}
	if len(leaked) > 0 {
		return nil, fmt.Errorf("the recording holds the value of an environment variable whose name says it is a secret, in %s: it would be committed with the cases. Record with `env -u NAME` for each variable named, or change the inputs. Nothing was written", strings.Join(leaked, ", "))
	}
	recs := make([]*recorded, len(done))
	for i, s := range done {
		recs[i] = s.rec
	}
	out.SameFailure = sameFailure(recs)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("creating %s: %w", dir, err)
	}
	meta, _ := loadMeta(dir)
	if meta == nil {
		meta = &CaseMeta{Cases: map[string]CaseEntry{}}
	}
	meta.Original = originalRuntime(repo, config.Run)
	across := map[string][]string{}
	for _, s := range done {
		if err := writeCase(dir, config.Name, s.name, s.c, s.rec); err != nil {
			return nil, err
		}
		if len(s.rec.across) > 0 {
			across[s.name] = s.rec.across
		}
		wild := []string{}
		for _, nz := range s.rec.noise {
			if nz.kind != NoiseOrder {
				wild = append(wild, nz.field)
			}
			out.Noise = append(out.Noise, Noise{s.name, nz.field, nz.kind})
		}
		meta.Cases[s.name] = CaseEntry{Digest: caseDigest(dir, s.name), Wild: wild}
		if s.name == noArgsName {
			out.NoArgs++
		}
		out.Cases++
		out.Recorded = append(out.Recorded, s.name)
		if len(s.rec.noise) > 0 {
			out.Noisy = append(out.Noisy, s.name)
		}
		if s.rec.unstable {
			out.Unstable = append(out.Unstable, s.name)
		}
	}
	dropped, err := updateRecordedCases(config, existing, out)
	if err != nil {
		return nil, err
	}
	keepAcrossLines(config, existing, out, across)
	for _, name := range out.Stale {
		delete(meta.Cases, name)
	}
	for name := range meta.Cases {
		if _, err := os.Stat(filepath.Join(dir, name+".toml")); err != nil {
			delete(meta.Cases, name)
		}
	}
	if err := config.Save(repo); err != nil {
		return nil, err
	}
	if err := snapshot.commit(); err != nil {
		return nil, err
	}
	if err := meta.save(dir); err != nil {
		return nil, err
	}
	out.Config = config
	if dropped != "" {
		return out, errors.New(dropped)
	}
	if len(config.Fresh) == 0 {
		fresh := filepath.Join(dir, FreshDir)
		if !anyBaseReaches(basesRead(dir, nil), fresh) {
			os.RemoveAll(fresh)
		}
	}
	return out, nil
}

// recordingDropped says why a recording cannot stand: cases that did not answer, or none that
// did. GO_ANYTHING_ALLOW_DROPPED=1 accepts the smaller recording.
func recordingDropped(out *RecordOutcome) string {
	if v := os.Getenv(AllowDroppedEnv); v != "" && v != "0" {
		return ""
	}
	if out.Cases == 0 {
		return fmt.Sprintf("recorded 0 cases (%d did not answer: %s); the cases recorded before were kept. Fix the app or the inputs and record again",
			len(out.TimedOut), strings.Join(out.TimedOut, ", "))
	}
	if len(out.TimedOut) == 0 {
		return ""
	}
	return fmt.Sprintf("%d of %d cases did not answer (timed out or no response) and were not recorded: %s. The %d that did are written, and the cases recorded before were kept. Fix the app or the inputs and record again, or set %s=1 to accept the smaller recording",
		len(out.TimedOut), len(out.TimedOut)+out.Cases, strings.Join(out.TimedOut, ", "), out.Cases, AllowDroppedEnv)
}

// updateRecordedCases removes the cases the last recording wrote and this one did not (unless
// this one dropped cases), names the cases written by hand, and keeps in the saved list the
// cases a partial recording left from before.
func updateRecordedCases(config, previous *Config, out *RecordOutcome) (string, error) {
	if previous != nil && previous.IsServer() != config.IsServer() {
		previous = nil
	}
	dropped := recordingDropped(out)
	var stalePrev []string
	if previous != nil && dropped == "" {
		stalePrev = previous.Recorded
	}
	if err := dropStale(out, stalePrev); err != nil {
		return "", err
	}
	config.Recorded = append([]string(nil), out.Recorded...)
	config.Unordered = map[string][]string{}
	for _, nz := range out.Noise {
		if nz.Kind == NoiseOrder {
			config.Unordered[nz.Case] = append(config.Unordered[nz.Case], nz.Field)
		}
	}
	if dropped != "" && previous != nil {
		kept := map[string]bool{}
		for _, k := range out.Kept {
			kept[k] = true
		}
		for _, name := range previous.Recorded {
			if _, err := os.Stat(filepath.Join(out.Dir, name+".toml")); kept[name] && err == nil {
				delete(kept, name)
				config.Recorded = append(config.Recorded, name)
				if fields, ok := previous.Unordered[name]; ok {
					config.Unordered[name] = fields
				}
			}
		}
	}
	if len(config.Unordered) == 0 {
		config.Unordered = nil
	}
	return dropped, nil
}

// keepAcrossLines saves which cases a line-spanning normalizer folded across a line break.
func keepAcrossLines(config, previous *Config, out *RecordOutcome, found map[string][]string) {
	config.AcrossLines = nil
	spans := false
	for _, p := range config.Normalizers {
		spans = spans || spansLines(p)
	}
	if !spans {
		return
	}
	fresh := map[string]bool{}
	for _, n := range out.Recorded {
		fresh[n] = true
	}
	for _, name := range config.Recorded {
		if fresh[name] {
			continue
		}
		if previous == nil || previous.AcrossLines == nil {
			return
		}
		if fields, ok := previous.AcrossLines[name]; ok {
			found[name] = fields
		}
	}
	config.AcrossLines = found
}

// dropStale removes the cases the last recording wrote (previous) that this one did not write,
// apart from files a case that stays reads through `fs.base`, and names the cases in the folder
// no recording wrote, which stay.
func dropStale(out *RecordOutcome, previous []string) error {
	written := map[string]bool{}
	for _, n := range out.Recorded {
		written[n] = true
	}
	going := map[string]bool{}
	for _, n := range previous {
		if !written[n] {
			going[n] = true
		}
	}
	read := basesRead(out.Dir, going)
	var stale []string
	for _, name := range sortedKeys(going) {
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
			continue
		}
		if st, err := os.Stat(filepath.Join(out.Dir, name+".toml")); err == nil && st.Mode().IsRegular() {
			stale = append(stale, name)
		}
		for _, ext := range caseFiles {
			path := filepath.Join(out.Dir, name+"."+ext)
			if anyBaseReads(read, path) {
				continue
			}
			if err := os.RemoveAll(path); err != nil {
				return fmt.Errorf("removing %s: %w", path, err)
			}
		}
	}
	entries, err := os.ReadDir(out.Dir)
	if err != nil {
		return err
	}
	var kept []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".toml"); ok && !written[name] {
			kept = append(kept, name)
		}
	}
	out.Stale = append([]string{}, stale...)
	out.Kept = append([]string{}, kept...)
	return nil
}

// within reports path inside folder (or equal to it), by their clean forms.
func within(path, folder string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// anyBaseReads reports a base a case that stays reads that is path or inside it.
func anyBaseReads(read []string, path string) bool {
	resolved, _ := filepath.EvalSymlinks(path)
	for _, base := range read {
		if within(base, path) || (resolved != "" && within(base, resolved)) {
			return true
		}
	}
	return false
}

// anyBaseReaches is anyBaseReads, or path inside a base.
func anyBaseReaches(read []string, path string) bool {
	if anyBaseReads(read, path) {
		return true
	}
	resolved, _ := filepath.EvalSymlinks(path)
	for _, base := range read {
		if within(path, base) || (resolved != "" && within(resolved, base)) {
			return true
		}
	}
	return false
}

// basesRead are the `fs.base` folders of the cases in dir other than going, each as written
// (joined to dir) and, when it exists, resolved.
func basesRead(dir string, going map[string]bool) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".toml")
		if !ok || going[name] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var doc map[string]any
		if toml.Unmarshal(data, &doc) != nil {
			continue
		}
		fsTable, _ := doc["fs"].(map[string]any)
		base, _ := fsTable["base"].(string)
		if base == "" {
			continue
		}
		joined := filepath.Join(dir, filepath.FromSlash(base))
		out = append(out, joined)
		if real, err := filepath.EvalSymlinks(joined); err == nil {
			out = append(out, real)
		}
	}
	return out
}

// tomlString is a TOML basic string.
func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// tomlKey is a TOML key: bare when it can be.
func tomlKey(k string) string {
	if k != "" && strings.IndexFunc(k, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	}) < 0 {
		return k
	}
	return tomlString(k)
}

func tomlArray(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = tomlString(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// removedList is the `.removed` file: one path per line, `/` between components.
func removedList(paths []string) string {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(filepath.ToSlash(p) + "\n")
	}
	return b.String()
}

// writeCase writes one case as trycmd files: `<name>.toml` (argv, env, exit code, fs),
// `.stdin`, `.stdout`, `.stderr`, `.removed`, `.in/` (files in) and `.out/` (files written).
func writeCase(dir, bin, name string, c *Case, rec *recorded) error {
	for _, ext := range []string{"stdin", "stdout", "stderr", removedExt, EffectsExt} {
		os.Remove(filepath.Join(dir, name+"."+ext))
	}
	for _, ext := range []string{"in", "out"} {
		os.RemoveAll(filepath.Join(dir, name+"."+ext))
	}
	var t strings.Builder
	fmt.Fprintf(&t, "bin.name = %s\n", tomlString(bin))
	fmt.Fprintf(&t, "args = %s\n", tomlArray(c.Args))
	for _, k := range sortedKeys(c.Env) {
		fmt.Fprintf(&t, "env.add.%s = %s\n", tomlKey(k), tomlString(c.Env[k]))
	}
	if rec.status.kind == exited {
		fmt.Fprintf(&t, "status.code = %d\n", rec.status.code)
	} else {
		t.WriteString("status = \"interrupted\"\n")
	}
	t.WriteString("fs.sandbox = true\n")
	if len(c.Files) > 0 {
		fmt.Fprintf(&t, "fs.base = %s\n", tomlString(name+".in"))
	}
	if len(c.Remove) > 0 {
		fmt.Fprintf(&t, "fs.remove = %s\n", tomlArray(c.Remove))
	}
	if rec.binary {
		t.WriteString("binary = true\n")
	}
	if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte(t.String()), 0o644); err != nil {
		return err
	}
	if c.Stdin != nil {
		if err := os.WriteFile(filepath.Join(dir, name+".stdin"), c.Stdin, 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, name+".stdout"), rec.stdout, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, name+".stderr"), rec.stderr, 0o644); err != nil {
		return err
	}
	if len(rec.removed) > 0 {
		if err := os.WriteFile(filepath.Join(dir, name+"."+removedExt), []byte(removedList(rec.removed)), 0o644); err != nil {
			return err
		}
	}
	if rec.effects != nil {
		if err := os.WriteFile(filepath.Join(dir, name+"."+EffectsExt), rec.effects, 0o644); err != nil {
			return err
		}
	}
	for _, set := range []struct {
		sub   string
		files map[string][]byte
	}{{"in", c.Files}, {"out", rec.written}} {
		for _, p := range sortedKeys(set.files) {
			target := filepath.Join(dir, name+"."+set.sub, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(target, set.files[p], 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

// errorText applies `--stderr` and `--error-bodies` to the configuration being written: a mode
// replaces the saved one when given and is kept otherwise. A setting for the other kind of app
// is not saved, and the lines returned say so.
func errorText(config, existing *Config, opts RecordOptions, server bool) ([]string, error) {
	if existing != nil {
		config.Stderr, config.ErrorBodies = existing.Stderr, existing.ErrorBodies
	}
	var said []string
	if opts.Stderr != nil {
		mode, err := ParseErrorText("stderr", *opts.Stderr)
		if err != nil {
			return nil, err
		}
		switch {
		case server:
			said = append(said, "--stderr applies to a CLI, and this recording is a server's, so it was not saved: use --error-bodies for the bodies of error answers.")
		case mode == ErrorTextStatusOnly:
			config.Stderr = mode
			said = append(said, "Saved: when a case fails with the original's exit code, its standard error only has to be there (or be empty) as the original's is. `--stderr exact` compares it byte for byte again.")
		default:
			config.Stderr = ""
			said = append(said, "Saved: standard error is compared byte for byte.")
		}
	}
	if opts.ErrorBodies != nil {
		mode, err := ParseErrorText("error-bodies", *opts.ErrorBodies)
		if err != nil {
			return nil, err
		}
		switch {
		case !server:
			said = append(said, "--error-bodies applies to a server, and this recording is a CLI's, so it was not saved: use --stderr for a failing command's standard error.")
		case mode == ErrorTextStatusOnly:
			config.ErrorBodies = mode
			said = append(said, "Saved: when an answer has the original's status, 400 or above, its body only has to be there (or be empty) as the original's is. `--error-bodies exact` compares it byte for byte again.")
		default:
			config.ErrorBodies = ""
			said = append(said, "Saved: the bodies of error answers are compared byte for byte.")
		}
	}
	return said, nil
}

// checkProgram says "check the workload command" when the program is not on PATH, or is a path
// (relative to the repository) that does not exist: running it would fail with the system's
// message and leave the lock folder behind.
func checkProgram(repo, program string) error {
	if strings.ContainsAny(program, `/\`) {
		path := program
		if !filepath.IsAbs(path) {
			path = filepath.Join(repo, path)
		}
		if _, err := os.Stat(path); err == nil {
			return nil
		}
	} else if _, err := exec.LookPath(program); err == nil {
		return nil
	}
	return fmt.Errorf("check the workload command (`%s` not found)", program)
}
