package harness

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
	"github.com/boracomet/go-anything/internal/jsonv"
	tslang "github.com/boracomet/go-anything/internal/lang/ts"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/pin"
)

func init() { Drivers.Register(core.LangTS, tsDriver{}) }

//go:embed driver.mjs
var driverMjs []byte

// tsDriver runs driver.mjs with node, importing the original's TS/JS sources as they are (node
// strips the types), or the port's index.cjs (koffi).
type tsDriver struct{}

func (tsDriver) Script() (string, []byte) {
	return "driver.mjs", bytes.Replace(driverMjs, []byte("// "+pin.DriverMarker+"\n"), []byte(pin.DriverCode(core.LangTS)), 1)
}

func (tsDriver) Command(r Run) (string, []string) {
	args := append([]string(nil), stripTypesArgs()...)
	if !r.StripOnly {
		args = append(args, transformTypesArgs()...)
	}
	args = append(append(args, r.RuntimeArgs...), r.Script, r.Inputs, r.Mode)
	switch r.Mode {
	case "port":
		args = append(args, filepath.Join(r.ModuleDir, "index.cjs"))
	case "bench", "baseline", "sweep":
		args = append(args, filepath.Join(r.ModuleDir, "index.cjs"), r.MinMs)
	}
	return "node", args
}

// tsResolveEnv is what driver.mjs's resolve hook reads to load the original as the app's build
// does: GO_ANYTHING_PATHS, the tsconfig `paths` of the unit's files as [[pattern, [absolute
// targets]]], and GO_ANYTHING_WORKSPACE, the repository's packages as {name: source folder}, so
// a package imported by name loads from source when it has no build output (rust-anything's
// alias_env and workspace_env).
func tsResolveEnv(m *core.Manifest, root string) []string {
	var aliases [][2]any
	seen := map[string]bool{}
	files := []string{}
	for _, e := range m.Exports {
		files = append(files, e.File)
	}
	for _, c := range m.Classes {
		files = append(files, c.File)
	}
	for _, f := range files {
		dir := ""
		if i := strings.LastIndex(f, "/"); i >= 0 {
			dir = f[:i]
		}
		for _, e := range tslang.NearestAliases(root, dir).Entries {
			if seen[e.Pattern] {
				continue
			}
			seen[e.Pattern] = true
			var targets []string
			for _, t := range e.Targets {
				targets = append(targets, filepath.Join(root, filepath.FromSlash(t)))
			}
			aliases = append(aliases, [2]any{e.Pattern, targets})
		}
	}
	packages := map[string]string{}
	if ws, err := tslang.Discover(root); err == nil && ws != nil {
		for _, p := range ws.Packages {
			if p.Dir == "" || p.Name == "" {
				continue
			}
			src := p.SrcRoot
			if src == "" {
				src = p.Dir
			}
			packages[p.Name] = filepath.Join(root, filepath.FromSlash(src))
		}
	}
	a, _ := json.Marshal(aliases)
	w, _ := json.Marshal(packages)
	if aliases == nil {
		a = []byte("[]")
	}
	return []string{"GO_ANYTHING_PATHS=" + string(a), "GO_ANYTHING_WORKSPACE=" + string(w)}
}

// stripTypesArgs are what node needs to import a .ts original: nothing from 22.18 and 23.6, which
// strip types by default, `--experimental-strip-types` on 22.6 to 22.17 and 23.0 to 23.5.
var stripTypesArgs = sync.OnceValue(func() []string {
	out, err := exec.Command("node", "--version").Output()
	if err != nil {
		return nil
	}
	var args []string
	if v, ok := doctor.ParseVersion(string(out)); ok && needsStripTypesFlag(v) {
		args = append(args, "--experimental-strip-types", "--no-warnings=ExperimentalWarning")
	}
	return args
})

// transformTypesArgs: where node can transform TS, not only strip it, an original with parameter
// properties or enums loads too (rust-anything's transform_flag). Node 26 no longer has the flag.
// A transformed file comes with a source map, and V8's coverage offsets then point into the
// transformed text: a coverage run strips types only (Run.StripOnly) and transforms only when the
// original needs it.
var transformTypesArgs = sync.OnceValue(func() []string {
	if exec.Command("node", "--experimental-transform-types", "--no-warnings", "-e", "0").Run() == nil {
		return []string{"--experimental-transform-types"}
	}
	return nil
})

// needsTransform is whether a run that only stripped types met TS that node loads only
// transformed (ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX: an enum, a parameter property, a namespace).
func needsTransform(outs []outcome) bool {
	for _, o := range outs {
		if e, ok := o.Result.Get("error"); ok && strings.Contains(e.Str(), "not supported in strip-only mode") {
			return true
		}
	}
	return false
}

// needsStripTypesFlag is whether node at version v strips types only with the flag.
func needsStripTypesFlag(v doctor.Version) bool {
	return (v.Major == 22 && v.Minor >= 6 && v.Minor < 18) || (v.Major == 23 && v.Minor < 6)
}

func (tsDriver) Env() []string { return []string{"NODE_NO_WARNINGS=1"} }

// builtInErrors are the error classes the wrapper can raise itself: any other class of the
// original's own comes back as a plain Error with that name.
var builtInErrors = map[string]bool{"Error": true, "TypeError": true, "RangeError": true, "SyntaxError": true, "ReferenceError": true, "URIError": true, "EvalError": true, "AggregateError": true}

// ErrorsAgree: a built-in class must be itself; a class of the original's own may come back as
// a plain Error; with --messages the message must be the same.
func (tsDriver) ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool {
	eText, _ := expected.Get("error")
	aText, _ := actual.Get("error")
	eClass, aClass := mismatch.ErrorClass(expected), mismatch.ErrorClass(actual)
	if _, typed := expected.Get("error_type"); typed {
		if builtInErrors[eClass] && aClass != eClass || !builtInErrors[eClass] && aClass != eClass && aClass != "Error" {
			return false
		}
	}
	return !o.Messages || eText.Str() == aText.Str()
}

// CoverageRun has node write V8's own coverage into dir.
func (tsDriver) CoverageRun(_, dir string, _ []string) (extras, error) {
	return extras{env: []string{"NODE_V8_COVERAGE=" + dir}, stripOnly: true}, nil
}

func (tsDriver) CoverageReport(dir, root string, files []string) *core.Coverage {
	return nodeCoverage(dir, root, files)
}

// v8Report is the part of a NODE_V8_COVERAGE file that line coverage needs.
type v8Report struct {
	Result []struct {
		URL       string `json:"url"`
		Functions []struct {
			Ranges []struct {
				Start int `json:"startOffset"`
				End   int `json:"endOffset"`
				Count int `json:"count"`
			} `json:"ranges"`
		} `json:"functions"`
	} `json:"result"`
	SourceMapCache map[string]json.RawMessage `json:"source-map-cache"`
}

// fileOfURL is the path a V8 `file://` URL names, or "".
func fileOfURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	p := u.Path
	if runtime.GOOS == "windows" {
		p = strings.TrimPrefix(p, "/")
	}
	return filepath.Clean(filepath.FromSlash(p))
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

// nodeCoverage is the line coverage of files from the V8 coverage Node wrote to dir. A line counts
// when it has code; it was reached when any of its code ran in any of the runs. A file Node
// transformed (not only stripped of types) is left out: V8's offsets then point into the
// transformed text.
func nodeCoverage(dir, root string, files []string) *core.Coverage {
	var reports []v8Report
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var r v8Report
		if json.Unmarshal(data, &r) == nil {
			reports = append(reports, r)
		}
	}
	if len(reports) == 0 {
		return nil
	}
	seenFile := map[string]bool{}
	var unit []string
	for _, f := range files {
		real, err := filepath.EvalSymlinks(f)
		if err != nil {
			continue
		}
		if !seenFile[real] {
			seenFile[real] = true
			unit = append(unit, real)
		}
	}
	sort.Strings(unit)
	var out core.Coverage
	for _, path := range unit {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		// Node strips a leading UTF-8 BOM before compiling; V8's UTF-16 offsets start after it.
		source := strings.TrimPrefix(string(data), "\ufeff")
		units := utf16.Encode([]rune(source))
		ran := make([]bool, len(units))
		seen := false
		for _, r := range reports {
			transformed := false
			for u := range r.SourceMapCache {
				if samePath(fileOfURL(u), path) {
					transformed = true
				}
			}
			if transformed {
				continue
			}
			for _, script := range r.Result {
				if !samePath(fileOfURL(script.URL), path) {
					continue
				}
				seen = true
				counts := make([]int, len(units))
				for _, fn := range script.Functions {
					for _, rg := range fn.Ranges {
						end := min(rg.End, len(units))
						for i := max(rg.Start, 0); i < end; i++ {
							counts[i] = rg.Count
						}
					}
				}
				for i, c := range counts {
					ran[i] = ran[i] || c > 0
				}
			}
		}
		if !seen {
			continue
		}
		type line struct {
			n         int
			code, hit bool
		}
		var lines []line
		cur := line{n: 1}
		at := 0
		for _, ch := range source {
			if ch == '\n' {
				lines = append(lines, cur)
				cur = line{n: cur.n + 1}
			} else if !unicode.IsSpace(ch) {
				cur.code = true
				cur.hit = cur.hit || (at < len(ran) && ran[at])
			}
			if n := utf16.RuneLen(ch); n > 0 {
				at += n
			} else {
				at++
			}
		}
		lines = append(lines, cur)
		fc := core.FileCoverage{File: relativeTo(root, path)}
		var missed []int
		inBlock := blockLines(source)
		for _, l := range lines {
			if !l.code || inBlock[l.n] {
				continue
			}
			fc.Lines++
			if l.hit {
				fc.Reached++
			} else {
				missed = append(missed, l.n)
			}
		}
		fc.Missed = core.Spans(missed)
		out.Lines += fc.Lines
		out.Reached += fc.Reached
		out.Files = append(out.Files, fc)
	}
	return finish(&out)
}
