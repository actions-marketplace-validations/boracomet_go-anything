package fromtests

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	tslang "github.com/boracomet/go-anything/internal/lang/ts"
)

// backupSuffix names the copy of a TS/JS file a capture takes before it appends its block.
const backupSuffix = ".go-anything-backup"

func backupOf(file string) string { return file + backupSuffix }

// restorer puts the instrumented files back when closed, then lets go of their capture locks.
type restorer struct {
	files []string
	locks []*os.File
}

// Close restores every file and unlocks; the first error is returned, every file is tried.
func (r *restorer) Close() error {
	var errs []error
	for _, f := range r.files {
		errs = append(errs, restore(f))
	}
	for _, l := range r.locks {
		unlock(l)
		l.Close()
	}
	r.files, r.locks = nil, nil
	return errors.Join(errs...)
}

// lockSource waits for, then holds, the capture lock of one source file: two captures (two
// terminals, two agents) of units that share the file take turns instead of backing up each
// other's capture block.
func lockSource(file string) (*os.File, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	sum := sha256.Sum256([]byte(abs))
	path := filepath.Join(os.TempDir(), "go-anything-from-tests-"+hex.EncodeToString(sum[:16])+".lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	if err := lock(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("locking %s: %w", path, err)
	}
	return f, nil
}

func isTS(file string) bool {
	switch filepath.Ext(file) {
	case ".ts", ".tsx", ".mts":
		return true
	}
	return false
}

// instrumented is text with the capture block appended and, for TypeScript, type checking off
// (after a `#!` line, which must stay first).
func instrumented(text string, ts bool, block string) string {
	split := 0
	if strings.HasPrefix(text, "#!") {
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			split = i + 1
		} else {
			split = len(text)
		}
	}
	nocheck := ""
	if ts {
		nocheck = "// @ts-nocheck\n"
	}
	return text[:split] + nocheck + text[split:] + "\n" + block
}

// restore puts back the copy a capture took (this run's, or a killed run's) when the file is
// still that copy with the capture block; a file edited since keeps the edits, and the stale copy
// goes.
func restore(file string) error {
	backup := backupOf(file)
	saved, err := os.ReadFile(backup)
	if err != nil {
		return nil
	}
	current, _ := os.ReadFile(file)
	at := strings.LastIndex(string(current), captureHead)
	if at >= 0 {
		block := string(current[at:])
		if strings.HasSuffix(block, captureTail) && instrumented(string(saved), isTS(file), block) == string(current) {
			if err := writeKeepingMode(file, saved); err != nil {
				return fmt.Errorf("restoring %s: %w", file, err)
			}
		} else {
			return fmt.Errorf("%s still has the capture block of a `record --from-tests` run that was stopped, and was edited since: remove the block (the file as it was before that run is %s), then run again", file, backup)
		}
	}
	if err := os.Remove(backup); err != nil {
		return fmt.Errorf("removing %s: %w", backup, err)
	}
	return nil
}

func writeKeepingMode(path string, data []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// instrumentJS appends the capture block to each file of the unit that declares an exported
// function, wrapping those functions; an export of an ES module that is not a function declaration
// cannot be wrapped and is named in skipped (a CommonJS module's exports are properties, which can).
// Close the restorer to put the files back.
func instrumentJS(root string, exports []core.Export, skipped *[]string) (*restorer, error) {
	type fileNames struct {
		rel   string
		names []string
	}
	byFile := map[string]*fileNames{}
	var keys []string
	for _, e := range exports {
		path, err := filepath.Abs(filepath.Join(root, e.File))
		if err != nil {
			return nil, err
		}
		key := path
		if real, err := filepath.EvalSymlinks(path); err == nil {
			key = real
		}
		if byFile[key] == nil {
			byFile[key] = &fileNames{rel: e.File}
			keys = append(keys, key)
		}
		byFile[key].names = append(byFile[key].names, e.Name)
	}
	sort.Strings(keys)
	r := &restorer{}
	fail := func(err error) (*restorer, error) {
		return nil, errors.Join(err, r.Close())
	}
	for _, key := range keys {
		f := byFile[key]
		path := filepath.Join(root, f.rel)
		l, err := lockSource(path)
		if err != nil {
			return fail(err)
		}
		r.locks = append(r.locks, l)
		if err := restore(path); err != nil {
			return fail(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return fail(fmt.Errorf("reading %s: %w", path, err))
		}
		text := string(data)
		if strings.Contains(text, captureHead) {
			return fail(fmt.Errorf("%s still has the capture block of a `record --from-tests` run that was stopped: remove it, then run again", path))
		}
		declares := func(name string) bool {
			return regexp.MustCompile(`\bfunction\s*\*?\s*` + regexp.QuoteMeta(name) + `\s*[<(]`).MatchString(text)
		}
		var wrappable []string
		if tslang.IsCommonJS(path, text) {
			for _, name := range f.names {
				wrappable = append(wrappable, wrapCommonJS(path, text, name, declares))
			}
			f.names = nil
		}
		for _, name := range f.names {
			if !declares(name) {
				*skipped = append(*skipped, fmt.Sprintf("%s (%s): not a function declaration, so its binding cannot be wrapped", name, f.rel))
				continue
			}
			wrappable = append(wrappable, fmt.Sprintf("  %s = __gaWrap('%s', %s)\n", name, name, name))
		}
		if len(wrappable) == 0 {
			continue
		}
		if err := os.WriteFile(backupOf(path), data, 0o644); err != nil {
			return fail(fmt.Errorf("backing up %s: %w", path, err))
		}
		r.files = append(r.files, path)
		block, err := jsBlock(wrappable)
		if err != nil {
			return fail(err)
		}
		if err := writeKeepingMode(path, []byte(instrumented(text, isTS(path), block))); err != nil {
			return fail(fmt.Errorf("instrumenting %s: %w", path, err))
		}
	}
	return r, nil
}

// wrapCommonJS is the statement that wraps an export of a CommonJS file where its callers read it,
// on `module.exports`: the function has its place there by the time the capture block runs, so
// changing the name it has in the file would reach only the calls inside the file, which it does too.
func wrapCommonJS(path, text, name string, declares func(string) bool) string {
	local, _, err := tslang.CommonJSBinding(path, text, name)
	inside := ""
	if err == nil && declares(local) {
		inside = "; " + local + " = to"
	}
	whole := false
	for _, e := range tslang.ExportedFunctions(path, text) {
		whole = whole || e.Name == name && e.WholeModule
	}
	if whole {
		return "  { const from = module.exports; const to = __gaWrap('" + name + "', from); if (to !== from) { for (const key of globalThis.Reflect.ownKeys(from)) try { globalThis.Object.defineProperty(to, key, globalThis.Object.getOwnPropertyDescriptor(from, key)) } catch {} module.exports = to }" + inside + " }\n"
	}
	return "  { const to = __gaWrap('" + name + "', module.exports['" + name + "']); try { module.exports['" + name + "'] = to } catch {}" + inside + " }\n"
}
