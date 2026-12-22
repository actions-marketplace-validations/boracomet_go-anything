package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/boracomet/go-anything/internal/effects"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// ReplayOptions are `app replay`'s flags.
type ReplayOptions struct {
	Repo string
	// Build is the command line of the build to test; the original's command when "".
	Build string
	// Command is the build as words (`app replay -- <command>`), used when Build is "".
	Command     []string
	TimeoutSecs *uint64
	// Port is the port a server build listens on; 0 for none.
	Port int
	// Case replays only this case.
	Case string
	// HTTP says the recording must be a server's (`app replay --http`).
	HTTP    bool
	Context context.Context
}

// Problem is one way a case differs.
type Problem struct {
	Field  string       `json:"field"`
	Detail string       `json:"detail"`
	At     *mismatch.At `json:"at,omitempty"`
}

func problem(field, detail string, at mismatch.At) Problem {
	if at.Channel == "" {
		at.Channel = field
	}
	return Problem{Field: field, Detail: detail, At: &at}
}

// Failure is a case that did not pass, with every way it differs.
type Failure struct {
	Case     string    `json:"case"`
	Args     []string  `json:"args"`
	Problems []Problem `json:"problems"`
}

// Fallback is the cases the build handed to the original, as a front door reports them.
type Fallback struct {
	Cases int      `json:"cases"`
	Total int      `json:"total"`
	Rate  float64  `json:"rate"`
	Names []string `json:"names"`
	// Routes is the fallback per route of a server: the route the obligations ledger
	// (go/OBLIGATIONS.json) gives a request, else the request's method and path.
	Routes []RouteFallback `json:"routes,omitempty"`
}

// RouteFallback is how many of a route's cases fell back to the original.
type RouteFallback struct {
	Route    string `json:"route"`
	Cases    int    `json:"cases"`
	FellBack int    `json:"fell_back"`
}

// Group is a difference several failing cases share: the same field, path (indices dropped)
// and kind, under a short stable id.
type Group struct {
	ID      string  `json:"id"`
	Channel string  `json:"channel"`
	Path    *string `json:"path,omitempty"`
	Kind    string  `json:"kind"`
	Cases   int     `json:"cases"`
	Example string  `json:"example"`
}

// Label is `stdout (text)`.
func (g Group) Label() string {
	out := g.Channel
	if g.Path != nil {
		out += " " + *g.Path
	}
	return out + " (" + g.Kind + ")"
}

// ReplaySelection records the scope of a filtered replay (`--case`), keeping it
// separate from the number of passing comparisons.
type ReplaySelection struct {
	Kind      string `json:"kind"`
	Selected  int    `json:"selected"`
	Available int    `json:"available"`
}

func (s ReplaySelection) String() string {
	noun := "case"
	if s.Kind == "units" {
		noun = "library unit"
	}
	if s.Available == 1 {
		return fmt.Sprintf("Selected %d of 1 %s", s.Selected, noun)
	}
	return fmt.Sprintf("Selected %d of %d %ss", s.Selected, s.Available, noun)
}

// ReplayOutcome is what `app replay` found.
type ReplayOutcome struct {
	Build     []string         `json:"build"`
	Passed    int              `json:"passed"`
	Total     int              `json:"total"`
	Skipped   int              `json:"skipped"`
	Failures  []Failure        `json:"failures"`
	Selection *ReplaySelection `json:"selection,omitempty"`
	Fallback  *Fallback        `json:"fallback"`
	Report    string           `json:"report"`
	Groups    []Group          `json:"groups,omitempty"`
	// Dumped are the `--dumped` files: compared by the `--db-dump`, not byte for byte.
	Dumped []string `json:"dumped,omitempty"`
	// Notes are said on standard error: a legacy recording, read the way it always was.
	Notes []string `json:"notes,omitempty"`
}

type expectKind int

const (
	expectCode expectKind = iota
	expectFailed
	expectKilled
	expectSkip
)

type expect struct {
	kind expectKind
	code int
}

// spec is one case as replay reads it.
type spec struct {
	name    string
	c       *Case
	texts   map[string][]byte // stdout, stderr, effects
	status  expect
	outDir  string
	removed []string
	hasRem  bool
	binary  bool
}

// textFields are the expected texts of a CLI case compared with the `...` line wildcard.
var textFields = []string{"stdout", "stderr", EffectsExt}

func asString(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func loadSpec(dir, path string) (*spec, error) {
	name := strings.TrimSuffix(filepath.Base(path), ".toml")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	var args []string
	switch a := doc["args"].(type) {
	case []any:
		for _, item := range a {
			if s, ok := item.(string); ok {
				args = append(args, s)
			} else {
				args = append(args, fmt.Sprint(item))
			}
		}
	case string:
		if args, err = ShellSplit(a); err != nil {
			return nil, err
		}
	}
	if args == nil {
		args = []string{}
	}
	c := newCase(args)
	if env, ok := doc["env"].(map[string]any); ok {
		if inherit, ok := env["inherit"].(bool); ok {
			c.InheritEnv = inherit
		}
		if add, ok := env["add"].(map[string]any); ok {
			for k, v := range add {
				s, _ := asString(v)
				c.Env[k] = s
			}
		}
		if remove, ok := env["remove"].([]any); ok {
			for _, v := range remove {
				if s, ok := asString(v); ok {
					c.EnvRemove = append(c.EnvRemove, s)
				}
			}
		}
	}
	status := expect{kind: expectCode}
	switch s := doc["status"].(type) {
	case nil:
	case string:
		switch s {
		case "success":
		case "failed":
			status.kind = expectFailed
		case "interrupted":
			status.kind = expectKilled
		case "skipped":
			status.kind = expectSkip
		default:
			return nil, fmt.Errorf("%s: unknown `status`", path)
		}
	case map[string]any:
		code, ok := s["code"].(int64)
		if !ok {
			return nil, fmt.Errorf("%s: unknown `status`", path)
		}
		status.code = int(code)
	default:
		return nil, fmt.Errorf("%s: unknown `status`", path)
	}
	side := func(key string) ([]byte, bool, error) {
		if s, ok := asString(doc[key]); ok {
			return []byte(s), true, nil
		}
		file := filepath.Join(dir, name+"."+key)
		data, err := os.ReadFile(file)
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, fmt.Errorf("reading %s: %w", file, err)
		}
		return data, true, nil
	}
	if stdin, ok, err := side("stdin"); err != nil {
		return nil, err
	} else if ok {
		c.Stdin = stdin
	}
	fsTable, _ := doc["fs"].(map[string]any)
	base := filepath.Join(dir, name+".in")
	if b, ok := asString(fsTable["base"]); ok {
		joined := filepath.Join(dir, filepath.FromSlash(b))
		dirReal, _ := filepath.EvalSymlinks(dir)
		if dirReal == "" {
			dirReal = dir
		}
		if real, err := filepath.EvalSymlinks(joined); err == nil {
			if !within(real, dirReal) {
				return nil, fmt.Errorf("%s: `fs.base` `%s` escapes the cases folder", path, b)
			}
			base = real
		} else {
			if !safeRelative(b) {
				return nil, fmt.Errorf("%s: `fs.base` `%s` must be a relative path inside the cases folder", path, b)
			}
			base = joined
		}
	}
	if st, err := os.Stat(base); err == nil && st.IsDir() {
		for _, file := range walkFiles(base) {
			data, err := os.ReadFile(file)
			if err == nil {
				c.Files[relSlash(base, file)] = data
			}
		}
	}
	if remove, ok := fsTable["remove"].([]any); ok {
		for _, v := range remove {
			if s, ok := asString(v); ok {
				if !safeRelative(s) {
					return nil, fmt.Errorf("%s: `fs.remove` `%s` must be a relative path inside the case directory", path, s)
				}
				c.Remove = append(c.Remove, filepath.ToSlash(s))
			}
		}
	}
	sp := &spec{name: name, c: c, status: status, texts: map[string][]byte{}}
	for _, field := range textFields {
		data, ok, err := side(field)
		if err != nil {
			return nil, err
		}
		if ok {
			sp.texts[field] = data
		}
	}
	if out := filepath.Join(dir, name+".out"); isDir(out) {
		sp.outDir = out
	}
	if data, ok, err := side(removedExt); err != nil {
		return nil, err
	} else if ok {
		sp.hasRem = true
		sp.removed = []string{}
		for _, l := range strings.Split(string(data), "\n") {
			if l = strings.TrimSuffix(l, "\r"); l != "" {
				sp.removed = append(sp.removed, l)
			}
		}
	}
	sp.binary, _ = doc["binary"].(bool)
	return sp, nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func loadSpecs(dir string) ([]*spec, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("no cases in %s: run `%s app record` first", dir, core.Name)
	}
	var paths []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".toml") {
			paths = append(paths, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(paths)
	var specs []*spec
	for _, p := range paths {
		s, err := loadSpec(dir, p)
		if err != nil {
			return nil, err
		}
		specs = append(specs, s)
	}
	if len(specs) == 0 {
		return nil, fmt.Errorf("no cases in %s: run `%s app record` first", dir, core.Name)
	}
	return specs, nil
}

func pathList(paths []string) string {
	var b strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&b, "  %s\n", p)
	}
	return b.String()
}

// check runs one case against the build and lists how it differs.
func check(n *Normalizers, command []string, repo string, sp *spec, timeout time.Duration, base string, entry *CaseEntry, recordedCase bool, fx *effects.Config) ([]Problem, *bool, error) {
	run, err := runCase(command, repo, sp.c, timeout, base, fx, false)
	if err != nil {
		return nil, nil, err
	}
	var problems []Problem
	ok := false
	switch sp.status.kind {
	case expectCode:
		ok = run.status.kind == exited && run.status.code == sp.status.code
	case expectFailed:
		ok = run.status.kind == exited && run.status.code != 0
	case expectKilled:
		ok = run.status.kind == killed
	case expectSkip:
		ok = true
	}
	if !ok {
		var expected, short string
		switch sp.status.kind {
		case expectCode:
			expected = fmt.Sprintf("exit code %d", sp.status.code)
			short = fmt.Sprint(sp.status.code)
		case expectFailed:
			expected, short = "a non-zero exit code", "non-zero"
		case expectKilled:
			expected, short = "killed by a signal", "killed"
		}
		got := fmt.Sprint(run.status.code)
		switch run.status.kind {
		case killed:
			got = "killed"
		case timedOut:
			got = "timeout"
		}
		problems = append(problems, problem("status", fmt.Sprintf("expected %s, got %s\n", expected, run.status), mismatch.At{Kind: short + "→" + got}))
	}
	for _, field := range textFields {
		expected, has := sp.texts[field]
		if !has {
			continue
		}
		var actual []byte
		switch field {
		case "stdout":
			actual = run.stdout
		case "stderr":
			actual = run.stderr
		case EffectsExt:
			actual = run.effects
		}
		// `--stderr status-only`: a case that failed with the original's (non-zero) exit code
		// only needs error text where the original printed some, and none where it printed none.
		if field == "stderr" && n.stderrStatusOnly && ok && failsOnPurpose(sp.status) && (len(expected) == 0) == (len(actual) == 0) {
			continue
		}
		unordered := n.isUnordered(sp.name, field)
		wild := wildIn(entry, field)
		if detail := compareWith(n, expected, actual, sp.binary, unordered, wild); detail != "" {
			problems = append(problems, problem(field, detail, locateWith(n, expected, actual, sp.binary, unordered, wild)))
		}
	}
	if failure := effects.DumpFailure(run.effects); failure != "" {
		problems = append(problems, problem(EffectsExt, failure+": the database state was not compared\n", mismatch.At{Kind: "db dump failed"}))
	}
	if !sp.hasRem && recordedCase && len(run.removed) > 0 {
		problems = append(problems, problem("removed files",
			"the original removed no file here, the build removed:\n"+pathList(run.removed),
			mismatch.At{Kind: "value", ExpectedLen: ptr(0), ActualLen: ptr(len(run.removed))}))
	}
	if sp.hasRem && !slices.Equal(sp.removed, run.removed) {
		problems = append(problems, problem("removed files",
			"expected removed:\n"+pathList(sp.removed)+"got removed:\n"+pathList(run.removed),
			mismatch.At{Kind: "value", ExpectedLen: ptr(len(sp.removed)), ActualLen: ptr(len(run.removed))}))
	}
	paired := map[string]bool{}
	if sp.outDir != "" {
		recordedFiles := map[string][]byte{}
		for _, file := range walkFiles(sp.outDir) {
			data, _ := os.ReadFile(file)
			recordedFiles[relSlash(sp.outDir, file)] = data
		}
		pairs := n.pairFiles(sortedKeys(recordedFiles), sortedKeys(run.files))
		for _, path := range sortedKeys(recordedFiles) {
			expected := recordedFiles[path]
			field := fileField(path)
			other, found := pairs[path]
			if found {
				paired[other] = true
			}
			actual, wrote := run.files[other]
			if !found || !wrote {
				problems = append(problems, problem(field, "not written\n", mismatch.At{Kind: "not written"}))
				continue
			}
			// A case recorded before `--dumped` holds no dump, so its bytes are all there is.
			if n.isDumped(path) && effects.HasDump(sp.texts[EffectsExt]) {
				continue
			}
			unordered := n.isUnordered(sp.name, field)
			if width, isFloat := n.floatFile(path); isFloat {
				if detail := compareFloats(expected, actual, width, n.tolerance); detail != "" {
					problems = append(problems, problem(field, detail, mismatch.At{Kind: "value"}))
				}
				continue
			}
			wild := wildIn(entry, field)
			if detail := compareWith(n, expected, actual, false, unordered, wild); detail != "" {
				problems = append(problems, problem(field, detail, locateWith(n, expected, actual, false, unordered, wild)))
			}
		}
	}
	// What the original did not write, the build must not write either.
	if recordedCase {
		written := run.written(sp.c)
		for _, path := range sortedKeys(written) {
			if !paired[path] {
				problems = append(problems, problem(fileField(path), "written by the build, and the original did not write it\n", mismatch.At{Kind: "unexpected file"}))
			}
		}
	}
	return problems, run.fallback, nil
}

// failsOnPurpose is whether the original's run ended with a non-zero exit code: the case where
// error text is what is compared.
func failsOnPurpose(e expect) bool {
	return e.kind == expectFailed || (e.kind == expectCode && e.code != 0)
}

// Replay runs a build against the recorded cases, writes the report, and says what differs.
func Replay(opts ReplayOptions) (*ReplayOutcome, error) {
	out, err := replayCases(opts)
	if err != nil {
		return nil, err
	}
	out.Groups = groupsOf(out.Failures)
	return out, writeReport(out)
}

// Redacted is the outcome as shapes only (`--redact`), its report written again from them.
func Redacted(out *ReplayOutcome) error {
	for i := range out.Failures {
		f := &out.Failures[i]
		if isRequest(f.Args) {
			f.Args = []string{f.Args[0], mismatch.Hash(jsonv.StringValue(f.Args[1]))}
		} else {
			args := make([]jsonv.Value, len(f.Args))
			for k, a := range f.Args {
				args[k] = jsonv.StringValue(a)
			}
			f.Args = []string{mismatch.Hash(jsonv.ArrayValue(args...))}
		}
		for k := range f.Problems {
			p := &f.Problems[k]
			if p.At != nil {
				p.At.Context = nil
				if p.At.Path != nil {
					p.At.Path = ptr(mismatch.RedactPath(*p.At.Path))
				}
				p.Detail = p.At.Shape() + "\n"
			} else {
				p.Detail = "differs\n"
			}
		}
	}
	for i := range out.Groups {
		if out.Groups[i].Path != nil {
			out.Groups[i].Path = ptr(mismatch.RedactPath(*out.Groups[i].Path))
		}
	}
	return writeReport(out)
}

// isRequest says whether a failure's arguments are a server case's `[method, path]`: its
// method stays readable when redacted, and only the path is hashed.
func isRequest(args []string) bool {
	if len(args) != 2 || args[0] == "" || !strings.HasPrefix(args[1], "/") {
		return false
	}
	for _, c := range args[0] {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}

func replayCases(opts ReplayOptions) (*ReplayOutcome, error) {
	if err := checkTimeout(opts.TimeoutSecs); err != nil {
		return nil, err
	}
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(repo); err == nil {
		repo = real
	} else {
		return nil, fmt.Errorf("no folder %s", opts.Repo)
	}
	dir := Dir(repo)
	config, err := LoadConfig(repo)
	if err != nil {
		return nil, err
	}
	if config == nil && opts.HTTP {
		return nil, fmt.Errorf("no %s in %s: run `%s app record --http` first", ConfigFile, dir, core.Name)
	}
	var command []string
	switch {
	case opts.Build != "":
		if command, err = ShellSplit(opts.Build); err != nil {
			return nil, err
		}
	case len(opts.Command) > 0:
		command = opts.Command
	case config != nil:
		command = config.Run
	default:
		return nil, fmt.Errorf("no %s in %s: run `%s app record` first, or pass --build", ConfigFile, dir, core.Name)
	}
	if len(command) == 0 {
		return nil, errors.New("the build command is empty")
	}
	if config == nil {
		config = NewConfig("app")
	}
	norm, err := NewNormalizers(config)
	if err != nil {
		return nil, err
	}
	secs := config.TimeoutSecs
	if opts.TimeoutSecs != nil {
		secs = *opts.TimeoutSecs
	}
	if secs < 1 {
		return nil, fmt.Errorf("--timeout must be at least 1 second (saved timeout_secs in %s is 0; pass --timeout 1 or higher)", ConfigFile)
	}
	timeout := time.Duration(secs) * time.Second
	if err := checkDumped(config.Effects, config.IsServer()); err != nil {
		return nil, err
	}
	if opts.HTTP && !config.IsServer() {
		return nil, fmt.Errorf("--http replays a server recording (`app record --http`), but the recording in %s is a CLI's", dir)
	}
	if opts.Port != 0 && !config.IsServer() {
		return nil, fmt.Errorf("--port is for server recordings (`app record --http`), but the recording in %s is a CLI's", dir)
	}
	if config.IsServer() {
		s, err := theServer()
		if err != nil {
			return nil, err
		}
		ctx := opts.Context
		if ctx == nil {
			ctx = context.Background()
		}
		return s.Replay(ctx, ServerReplay{Repo: repo, Config: config, Normalizers: norm, Command: command, Port: opts.Port, Case: opts.Case, Timeout: timeout})
	}
	specs, err := loadSpecs(dir)
	if err != nil {
		return nil, err
	}
	var selection *ReplaySelection
	if opts.Case != "" {
		avail := map[string]struct{}{}
		for _, s := range specs {
			avail[s.name] = struct{}{}
		}
		for _, name := range config.Recorded {
			avail[name] = struct{}{}
		}
		var names []string
		var kept []*spec
		for _, s := range specs {
			names = append(names, s.name)
			if s.name == opts.Case {
				kept = append(kept, s)
			}
		}
		if len(kept) == 0 {
			return nil, fmt.Errorf("no case named %s; the cases are: %s", opts.Case, strings.Join(names, ", "))
		}
		specs = kept
		selection = &ReplaySelection{Kind: "cases", Selected: len(specs), Available: len(avail)}
	}
	base := ""
	if len(config.Fresh) > 0 {
		base = filepath.Join(dir, FreshDir)
		if !isDir(base) {
			return nil, fmt.Errorf("no %s: record again to snapshot the fresh files", base)
		}
	}
	meta, err := loadMeta(dir)
	if err != nil {
		return nil, err
	}
	edited := map[string]string{}
	legacy := 0
	for _, s := range specs {
		if meta != nil {
			if entry, ok := meta.Cases[s.name]; ok {
				if caseDigest(dir, s.name) != entry.Digest {
					edited[s.name] = "the case's files differ from what `app record` wrote (edited by hand?): record again, or delete its entry from " + MetaFile + " to accept the edit"
				}
				continue
			}
		}
		wild := false
		for _, t := range s.texts {
			wild = wild || hasWildcardText(string(t))
		}
		if s.outDir != "" {
			for _, file := range walkFiles(s.outDir) {
				data, _ := os.ReadFile(file)
				wild = wild || hasWildcardText(string(data))
			}
		}
		if wild {
			legacy++
		}
	}
	var notes []string
	switch {
	case len(config.Recorded) == 0:
	case meta == nil:
		notes = append(notes, fmt.Sprintf("note: legacy recording: it has no %s, so edited, skipped or removed cases cannot be told from the recording and `[..]` / `...` lines are read as wildcards. Record again to fix both.", MetaFile))
	case legacy > 0:
		notes = append(notes, fmt.Sprintf("note: %d cases are not in %s (written by hand or by an older recording); their `[..]` and `...` lines are read as wildcards.", legacy, MetaFile))
	}
	type result struct {
		problems []Problem
		fallback *bool
		err      error
	}
	checkOne := func(s *spec) result {
		if s.status.kind == expectSkip {
			return result{}
		}
		var entry *CaseEntry
		if meta != nil {
			if e, ok := meta.Cases[s.name]; ok {
				entry = &e
			}
		}
		recordedCase := entry != nil || slices.Contains(config.Recorded, s.name)
		p, fb, err := check(norm, command, repo, s, timeout, base, entry, recordedCase, config.Effects)
		return result{p, fb, err}
	}
	var results []result
	if config.Effects.Serial() {
		// The cases share a database: one at a time.
		for _, s := range specs {
			results = append(results, checkOne(s))
		}
	} else {
		results = parMap(specs, checkOne)
	}
	out := &ReplayOutcome{Build: command, Failures: []Failure{}, Selection: selection, Report: filepath.Join(dir, ReportFile), Notes: notes}
	if config.Effects != nil {
		out.Dumped = config.Effects.Dumped
	}
	reported := false
	var fellBack []string
	for i, s := range specs {
		if s.status.kind == expectSkip {
			out.Skipped++
			out.Total++
			out.Failures = append(out.Failures, Failure{Case: s.name, Args: s.c.Args, Problems: []Problem{
				problem("recording", "the case says `status = \"skipped\"`, so it was not run: remove the case or its `skipped` status\n", mismatch.At{Kind: "skipped"}),
			}})
			continue
		}
		r := results[i]
		if r.err != nil {
			return nil, r.err
		}
		problems := r.problems
		if why, ok := edited[s.name]; ok {
			problems = append(problems, problem("recording", why+"\n", mismatch.At{Kind: "edited"}))
		}
		out.Total++
		if r.fallback != nil {
			reported = true
			if *r.fallback {
				fellBack = append(fellBack, s.name)
			}
		}
		if len(problems) == 0 {
			out.Passed++
		} else {
			out.Failures = append(out.Failures, Failure{Case: s.name, Args: s.c.Args, Problems: problems})
		}
	}
	if opts.Case == "" && meta != nil {
		for _, name := range sortedKeys(meta.Cases) {
			if slices.ContainsFunc(specs, func(s *spec) bool { return s.name == name }) {
				continue
			}
			out.Total++
			out.Failures = append(out.Failures, Failure{Case: name, Args: []string{}, Problems: []Problem{
				problem("recording", "the case was recorded and its files are gone: record again, or delete its entry from "+MetaFile+" to drop it\n", mismatch.At{Kind: "removed"}),
			}})
		}
	}
	if reported {
		if fellBack == nil {
			fellBack = []string{}
		}
		out.Fallback = &Fallback{Cases: len(fellBack), Total: out.Total, Rate: float64(len(fellBack)) / float64(max(out.Total, 1)), Names: fellBack}
	}
	return out, nil
}

// groupsOf are the distinct differences among the failing cases, most cases first.
func groupsOf(failures []Failure) []Group {
	var groups []Group
	cases := map[string]map[int]bool{}
	for i, f := range failures {
		for _, p := range f.Problems {
			at := mismatch.At{Channel: p.Field, Kind: "value"}
			if p.At != nil {
				at = *p.At
			}
			var path *string
			pathText := ""
			if at.Path != nil {
				pathText = mismatch.WithoutIndices(*at.Path)
				path = &pathText
			}
			id := mismatch.GroupID("", at, pathText)
			if seen, ok := cases[id]; ok {
				if !seen[i] {
					seen[i] = true
					for k := range groups {
						if groups[k].ID == id {
							groups[k].Cases++
						}
					}
				}
				continue
			}
			cases[id] = map[int]bool{i: true}
			groups = append(groups, Group{ID: id, Channel: at.Channel, Path: path, Kind: at.Kind, Cases: 1, Example: f.Case})
		}
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].Cases > groups[j].Cases })
	return groups
}

var sandboxName = regexp.MustCompile(`go-anything-app-(\w+)-\d+-\d+`)

// stablePaths replaces the per-run sandbox paths, so two replays of one build write the same
// report.
func stablePaths(text string) string {
	tmp := strings.TrimRight(os.TempDir(), `/\`)
	if len(tmp) > 1 {
		text = strings.ReplaceAll(text, tmp, "$TMPDIR")
	}
	return sandboxName.ReplaceAllString(text, "go-anything-app-$1")
}

func shellLine(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = ShellQuote(w)
	}
	return strings.Join(quoted, " ")
}

// ReportMarkdown is replay-report.md: no timings, no temporary paths.
func ReportMarkdown(out *ReplayOutcome) string {
	var b strings.Builder
	b.WriteString("# App replay\n\n")
	fmt.Fprintf(&b, "Build: `%s`\n\n", shellLine(out.Build))
	fmt.Fprintf(&b, "Passed: %d/%d\n\n", out.Passed, out.Total)
	if out.Selection != nil {
		fmt.Fprintf(&b, "%s (--case).\n\n", out.Selection)
	}
	if out.Skipped > 0 {
		fmt.Fprintf(&b, "Skipped: %d\n\n", out.Skipped)
	}
	if out.Fallback != nil {
		fmt.Fprintf(&b, "Fallback rate: %.1f%% (%d/%d cases answered by the original)\n\n", out.Fallback.Rate*100, out.Fallback.Cases, out.Fallback.Total)
		if len(out.Fallback.Routes) > 0 {
			b.WriteString("| Route | Cases | Answered by the original |\n| --- | ---: | ---: |\n")
			for _, r := range out.Fallback.Routes {
				fmt.Fprintf(&b, "| `%s` | %d | %d |\n", strings.ReplaceAll(r.Route, "|", `\|`), r.Cases, r.FellBack)
			}
			b.WriteString("\n")
		}
	} else {
		b.WriteString("Fallback rate: not reported by this build\n\n")
	}
	if line := DumpedReplayLine(out.Dumped); line != "" {
		b.WriteString(line + "\n\n")
	}
	if len(out.Failures) == 0 {
		if out.Selection != nil {
			b.WriteString("All selected comparisons match.\n")
		} else {
			b.WriteString("Every case matches.\n")
		}
		return stablePaths(b.String())
	}
	fence := func(s string) string { return strings.ReplaceAll(s, "```", "`\u200b``") }
	if len(out.Groups) > 0 {
		b.WriteString("## Distinct differences\n\n| Cases | Id | Where | Kind |\n| ---: | --- | --- | --- |\n")
		for _, g := range out.Groups {
			place := g.Channel
			if g.Path != nil {
				place += " " + *g.Path
			}
			place = strings.NewReplacer("`", "'", "|", `\|`).Replace(place)
			fmt.Fprintf(&b, "| %d | `%s` | `%s` | %s |\n", g.Cases, g.ID, place, g.Kind)
		}
		b.WriteString("\n")
	}
	b.WriteString("## Failing cases\n")
	for _, f := range out.Failures {
		fmt.Fprintf(&b, "\n### %s\n\nArguments: `%s`\n", f.Case, shellLine(f.Args))
		for _, p := range f.Problems {
			if p.At != nil {
				fmt.Fprintf(&b, "\n%s\n", fence(p.At.Describe()))
			}
			fmt.Fprintf(&b, "\n%s:\n\n```diff\n%s```\n", p.Field, fence(p.Detail))
		}
	}
	return stablePaths(b.String())
}

func writeReport(out *ReplayOutcome) error {
	if err := os.WriteFile(out.Report, []byte(ReportMarkdown(out)), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", out.Report, err)
	}
	return nil
}
