package harness

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/recording"
)

//go:embed coverage_py.py
var coveragePy []byte

// coverageDir is where the coverage reports of one run go, inside WorkDir.
const coverageDir = "coverage"

// extras is what Coverage adds to the driver processes a run starts: environment, and for
// Python a wrapper that runs the driver under a line tracer.
type extras struct {
	env           []string
	pythonWrapper string
}

type extrasKey struct{}

func withExtras(ctx context.Context, e extras) context.Context {
	return context.WithValue(ctx, extrasKey{}, e)
}

func runExtras(ctx context.Context) extras {
	e, _ := ctx.Value(extrasKey{}).(extras)
	return e
}

// Coverage implements core.Harness: the recorded cases, replayed on the original under a line
// coverage tool (Python: `sys.monitoring` or `sys.settrace`; TS/JS: V8's own coverage).
func (Harness) Coverage(ctx context.Context, moduleDir string, files []string, opts core.DiffOptions) (*core.Coverage, error) {
	return Coverage(ctx, moduleDir, files, opts.NodeArgs)
}

// Coverage runs every recorded function case on the original and reports how many lines of files
// they ran. A nil Coverage with a nil error: nothing could be measured (no report was written, or
// the files hold no code).
func Coverage(ctx context.Context, moduleDir string, files []string, nodeArgs []string) (*core.Coverage, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return nil, err
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	var inputs []recording.Input
	for _, c := range cases {
		if c.Fn != "" {
			inputs = append(inputs, recording.Input{Fn: c.Fn, Args: c.Args, Kwargs: c.Kwargs})
		}
	}
	if len(inputs) == 0 || len(files) == 0 {
		return nil, nil
	}
	work := filepath.Join(moduleDir, WorkDir)
	dir := filepath.Join(work, coverageDir)
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	var x extras
	switch m.Language {
	case core.LangPython:
		list, err := json.Marshal(files)
		if err != nil {
			return nil, err
		}
		listFile := filepath.Join(work, "coverage-sources.json")
		wrapper := filepath.Join(work, "coverage_py.py")
		if err := writeAtomic(listFile, list); err != nil {
			return nil, err
		}
		if err := writeAtomic(wrapper, coveragePy); err != nil {
			return nil, err
		}
		x = extras{pythonWrapper: wrapper, env: []string{"GO_ANYTHING_COVERAGE=" + dir, "GO_ANYTHING_COVERAGE_FILES=" + listFile}}
	case core.LangTS:
		x = extras{env: []string{"NODE_V8_COVERAGE=" + dir}}
	default:
		return nil, nil
	}
	if _, err := runSide(withExtras(ctx, x), moduleDir, m, original, inputs, nodeArgs); err != nil {
		return nil, err
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		real = root
	}
	if m.Language == core.LangPython {
		return pythonCoverage(dir, real), nil
	}
	return nodeCoverage(dir, real, files), nil
}

// relativeTo writes path relative to root with `/`.
func relativeTo(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(path)
}

// pythonCoverage merges the reports the Python wrapper wrote, one per driver process
// (`python-<pid>.json`: for each file, the lines that hold code and the ones that ran). A line
// counts as reached when any run reached it.
func pythonCoverage(dir, root string) *core.Coverage {
	type fileLines struct{ lines, reached, block map[int]bool }
	merged := map[string]*fileLines{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "python-") || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var report map[string]struct {
			Lines   []int `json:"lines"`
			Reached []int `json:"reached"`
		}
		if json.Unmarshal(data, &report) != nil {
			continue
		}
		for path, f := range report {
			name := relativeTo(root, path)
			fl := merged[name]
			if fl == nil {
				fl = &fileLines{lines: map[int]bool{}, reached: map[int]bool{}, block: blockLinesOf(path)}
				merged[name] = fl
			}
			for _, n := range f.Lines {
				if !fl.block[n] {
					fl.lines[n] = true
				}
			}
			for _, n := range f.Reached {
				fl.reached[n] = true
			}
		}
	}
	var out core.Coverage
	for name, fl := range merged {
		fc := core.FileCoverage{File: name, Lines: len(fl.lines)}
		var missed []int
		for n := range fl.lines {
			if fl.reached[n] {
				fc.Reached++
			} else {
				missed = append(missed, n)
			}
		}
		fc.Missed = core.Spans(missed)
		out.Lines += fc.Lines
		out.Reached += fc.Reached
		out.Files = append(out.Files, fc)
	}
	return finish(&out)
}

func finish(c *core.Coverage) *core.Coverage {
	if len(c.Files) == 0 {
		return nil
	}
	sort.Slice(c.Files, func(i, j int) bool { return c.Files[i].File < c.Files[j].File })
	return c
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
		units := utf16.Encode([]rune(string(data)))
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
		for _, ch := range string(data) {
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
		inBlock := blockLines(string(data))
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

// blockLines are the line numbers (from 1) of every block `enable` put into a source file: they
// are go-anything's, not the original's, so coverage leaves them out. An enabled unit's
// recording runs the original's own functions (its switch is set to `original`), and the block's
// lines are never what the cases are meant to reach.
func blockLines(text string) map[int]bool {
	out := map[int]bool{}
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		at := strings.Index(lines[i], block.Start+" ")
		if at < 0 {
			continue
		}
		owner, _, ok := strings.Cut(lines[i][at+len(block.Start)+1:], " is on.")
		if !ok {
			continue
		}
		end := block.End + " " + owner
		for j := i + 1; j < len(lines); j++ {
			if strings.HasSuffix(strings.TrimRight(lines[j], " \t\r\v\f"), end) {
				for n := i; n <= j; n++ {
					out[n+1] = true
				}
				i = j
				break
			}
		}
	}
	return out
}

func blockLinesOf(path string) map[int]bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return blockLines(string(data))
}
