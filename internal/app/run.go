package app

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/boracomet/go-anything/internal/effects"
	"github.com/boracomet/go-anything/internal/process"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// statusKind is how a run ended.
type statusKind int

const (
	exited statusKind = iota
	killed
	timedOut
)

type runStatus struct {
	kind statusKind
	code int
}

func (s runStatus) String() string {
	switch s.kind {
	case killed:
		return "killed by a signal"
	case timedOut:
		return "timed out"
	}
	return fmt.Sprintf("exit code %d", s.code)
}

// runResult is what one run of a case did.
type runResult struct {
	stdout, stderr []byte
	status         runStatus
	files          map[string][]byte // every file changed or created, by slash path
	removed        []string          // files present before the run and gone after it
	fallback       *bool             // the build appended to GO_ANYTHING_FALLBACK_LOG
	effects        []byte            // what reached the --effects sinks and the --db-dump; nil without them
	probes         []dumpProbe       // the writes of --dumped files, when the run looked for them
}

// written are the files the run wrote, leaving out the case's own input files it left as they
// were.
func (r *runResult) written(c *Case) map[string][]byte {
	out := map[string][]byte{}
	for path, data := range r.files {
		if in, ok := c.Files[path]; ok && bytes.Equal(in, data) {
			continue
		}
		out[path] = data
	}
	return out
}

var tempSeq atomic.Int64

// tempDir is a new folder of this process, named so a report can strip it.
func tempDir(tag string) (string, error) {
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("go-anything-app-%s-%d-%d", tag, os.Getpid(), tempSeq.Add(1)))
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}
	return dir, nil
}

// resolveWord makes a word of the command that names a file of the repository absolute, since
// the case runs in a folder of its own.
func resolveWord(repo, word string) string {
	if strings.HasPrefix(word, "-") {
		return word
	}
	path := filepath.Join(repo, word)
	st, err := os.Stat(path)
	looksLikePath := strings.ContainsAny(word, `/\`) || (err == nil && st.Mode().IsRegular())
	if looksLikePath && err == nil {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			if abs, err := filepath.Abs(real); err == nil {
				return abs
			}
		}
		return path
	}
	return word
}

type stamp struct {
	size int64
	mod  time.Time
}

func walkFiles(root string) []string {
	var out []string
	filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			out = append(out, path)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func relSlash(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

// copyTree copies a file or folder; links are left out.
func copyTree(from, to string) error {
	st, err := os.Lstat(from)
	if err != nil {
		return err
	}
	switch {
	case st.Mode()&fs.ModeSymlink != 0:
		return nil
	case st.IsDir():
		if err := os.MkdirAll(to, 0o755); err != nil {
			return err
		}
		entries, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyTree(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
				return err
			}
		}
		return nil
	case st.Mode().IsRegular():
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		return os.WriteFile(to, data, st.Mode().Perm())
	}
	return nil
}

// cwdForms are the spellings of the case's folder that become `[CWD]`: resolved, as given, and
// each with its backslashes doubled.
func cwdForms(work string) []string {
	forms := []string{work}
	if real, err := filepath.EvalSymlinks(work); err == nil && real != work {
		forms = append([]string{real}, forms...)
	}
	for _, f := range append([]string(nil), forms...) {
		if strings.Contains(f, `\`) {
			forms = append(forms, strings.ReplaceAll(f, `\`, `\\`))
		}
	}
	return forms
}

func redactCWD(data []byte, forms []string) []byte {
	if !utf8.Valid(data) {
		return data
	}
	text := string(data)
	for _, f := range forms {
		text = strings.ReplaceAll(text, f, "[CWD]")
	}
	return []byte(text)
}

// runCase runs the case once in a new folder: base (the `--fresh` snapshot) copied in, the
// case's removals made and its files written, the command run there in a process group of its
// own with the case's arguments, stdin and environment, stopped with its group at timeout.
func runCase(command []string, repo string, c *Case, timeout time.Duration, base string, fx *effects.Config, sandboxed bool) (*runResult, error) {
	sandbox, err := tempDir("run")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(sandbox)
	return runCaseIn(sandbox, command, repo, c, timeout, base, fx, sandboxed, false)
}

// workDir is the folder a case runs in, inside its run's temporary folder.
const workDir = "cwd"

// runCaseIn is runCase in sandbox, a new folder the caller removes: what the case left is in its
// workDir. With probe it also dumps the --dumped files as they were before the case.
func runCaseIn(sandbox string, command []string, repo string, c *Case, timeout time.Duration, base string, fx *effects.Config, sandboxed, probe bool) (*runResult, error) {
	if len(command) == 0 {
		return nil, errors.New("empty command")
	}
	work := filepath.Join(sandbox, workDir)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	if base != "" {
		if err := copyTree(base, work); err != nil {
			return nil, err
		}
	}
	for _, p := range c.Remove {
		os.RemoveAll(filepath.Join(work, filepath.FromSlash(p)))
	}
	for _, p := range sortedKeys(c.Files) {
		target := filepath.Join(work, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(target, c.Files[p], 0o644); err != nil {
			return nil, err
		}
	}
	// The database lives where the case runs, so reset it there, before taking the snapshot that
	// tells the case's own writes apart.
	var sinks *effects.Sinks
	var dumped []string
	if fx != nil {
		var err error
		if sinks, err = effects.Start(fx); err != nil {
			return nil, err
		}
		dumped = fx.Dumped
		defer sinks.Close()
		if err := sinks.Reset(work, repo); err != nil {
			return nil, err
		}
	}
	before := map[string]stamp{}
	for _, path := range walkFiles(work) {
		if st, err := os.Stat(path); err == nil {
			before[relSlash(work, path)] = stamp{st.Size(), st.ModTime()}
		}
	}
	var held []heldFile
	if probe {
		held = holdDumped(work, dumped)
	}
	log := filepath.Join(sandbox, "fallback.log")
	args := make([]string, 0, len(command)+len(c.Args))
	for _, w := range command[1:] {
		args = append(args, resolveWord(repo, w))
	}
	args = append(args, c.Args...)
	cmd := exec.Command(resolveWord(repo, command[0]), args...)
	cmd.Dir = work
	var env []string
	if c.InheritEnv {
		env = os.Environ()
	}
	drop := map[string]bool{JournalEnv: true, FallbackEnv: true}
	for _, k := range c.EnvRemove {
		drop[k] = true
	}
	for k := range c.Env {
		drop[k] = true
	}
	var sinkEnv []string
	if sinks != nil {
		sinkEnv = sinks.Env()
		for k := range sinks.Vars() {
			drop[k] = true
		}
	}
	kept := env[:0]
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if !drop[k] {
			kept = append(kept, kv)
		}
	}
	env = append(kept, sinkEnv...)
	for _, k := range sortedKeys(c.Env) {
		env = append(env, k+"="+c.Env[k])
	}
	cmd.Env = append(env, FallbackEnv+"="+log)
	if sandboxed {
		wrapped, err := process.Sandbox{ReadOnly: repo, Scratch: sandbox, Loopback: sinks != nil}.Wrap(cmd)
		if err != nil {
			return nil, err
		}
		cmd = wrapped
	}
	cmd.Stdin = bytes.NewReader(c.Stdin)
	var stdout, stderr lockedBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	ownGroup(cmd)
	// A descendant that keeps the pipes open after the program ends gets a moment, then its
	// pipes are closed.
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("running `%s`: %w", strings.Join(command, " "), err)
	}
	// Its group is out of reach of a signal to ours: if go-anything is killed (a cancelled MCP
	// call), the reaper stops it.
	defer process.Track(cmd.Process.Pid)()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var status runStatus
	select {
	case err := <-done:
		status = statusOf(cmd, err)
	case <-time.After(timeout):
		killGroup(cmd.Process.Pid)
		cmd.Process.Kill()
		<-done
		status = runStatus{kind: timedOut}
	}
	killGroup(cmd.Process.Pid) // what the program left running
	forms := cwdForms(work)
	res := &runResult{
		stdout: redactCWD(stdout.Bytes(), forms),
		stderr: redactCWD(stderr.Bytes(), forms),
		status: status,
		files:  map[string][]byte{},
	}
	present := map[string]bool{}
	for _, path := range walkFiles(work) {
		rel := relSlash(work, path)
		present[rel] = true
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		old, had := before[rel]
		if had && old.size == st.Size() && old.mod.Equal(st.ModTime()) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if _, isInput := c.Files[rel]; had && !isInput && base != "" {
			if orig, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(rel))); err == nil && bytes.Equal(orig, data) {
				continue
			}
		}
		res.files[rel] = redactCWD(data, forms)
	}
	for _, rel := range sortedKeys(before) {
		if !present[rel] {
			res.removed = append(res.removed, rel)
		}
	}
	if st, err := os.Stat(log); err == nil {
		res.fallback = ptr(st.Size() > 0)
	}
	res.removed = foldDumped(work, dumped, res.files, res.removed)
	switch {
	case sinks == nil:
	case len(held) == 0:
		res.effects = redactCWD(sinks.Take(work, repo), forms)
	default:
		after := holdDumped(work, dumped)
		text := sinks.Events() + effects.DumpHeader
		asEffects := func(dump string) []byte { return redactCWD([]byte(text+dump), forms) }
		dump := sinks.Dump(work, repo)
		res.effects = asEffects(dump)
		var err error
		if res.probes, err = probeDumped(work, repo, sinks, res.files, held, after, dump, asEffects); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func statusOf(cmd *exec.Cmd, err error) runStatus {
	state := cmd.ProcessState
	if state == nil {
		return runStatus{kind: killed}
	}
	if code := state.ExitCode(); code >= 0 {
		return runStatus{kind: exited, code: code}
	}
	return runStatus{kind: killed}
}

// lockedBuffer is a bytes.Buffer two goroutines can write to.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

var _ io.Writer = (*lockedBuffer)(nil)

// parMap runs f on every item on up to eight goroutines, keeping the order.
func parMap[T, R any](items []T, f func(T) R) []R {
	out := make([]R, len(items))
	var next atomic.Int64
	var wg sync.WaitGroup
	workers := min(max(len(items), 1), 8)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= len(items) {
					return
				}
				out[i] = f(items[i])
			}
		}()
	}
	wg.Wait()
	return out
}
