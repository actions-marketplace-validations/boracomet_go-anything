package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/java"
	"github.com/boracomet/go-anything/internal/walk"
)

func init() { Profilers.Register(core.LangJava, javaProfiler{}) }

// javaProfiler runs the workload with Flight Recorder in every JVM it starts (through
// JAVA_TOOL_OPTIONS) and reads the execution samples back with `jfr print --json`
// (rust-anything's Java profiler).
type javaProfiler struct{}

// javaSampleMs: the `profile` settings sample Java threads every 10 ms.
const javaSampleMs = 10.0

type jfrFrame struct {
	Method struct {
		Name string `json:"name"`
		Type struct {
			Name string `json:"name"`
		} `json:"type"`
	} `json:"method"`
	LineNumber int `json:"lineNumber"`
}

type jfrPrint struct {
	Recording struct {
		Events []struct {
			Values struct {
				StackTrace struct {
					Frames []jfrFrame `json:"frames"`
				} `json:"stackTrace"`
			} `json:"values"`
		} `json:"events"`
	} `json:"recording"`
}

// jfrTool is the `jfr` command: the one on PATH, else (on macOS, whose JDKs leave it off PATH when
// only /usr/bin/java is there) the one in the JDK that /usr/libexec/java_home names.
func jfrTool() string {
	if p, err := exec.LookPath("jfr"); err == nil {
		return p
	}
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("/usr/libexec/java_home").Output(); err == nil {
			p := filepath.Join(strings.TrimSpace(string(out)), "bin", "jfr")
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return "jfr"
}

var javaPackageLine = regexp.MustCompile(`(?m)^\s*package\s+([\w.]+)\s*;`)

func (javaProfiler) Run(ctx context.Context, root string, command []string, work string) (map[key]*acc, float64, float64, error) {
	recordings := filepath.Join(work, "jfr")
	_ = os.RemoveAll(recordings)
	if err := os.MkdirAll(recordings, 0o755); err != nil {
		return nil, 0, 0, err
	}
	// Every JVM the workload starts inherits these options. JFR announces its recording on
	// standard output, and a build tool that runs `java` to read a JDK's version (Gradle's
	// toolchain probe) fails on that banner: its startup log set to `error` turns it off.
	options := strings.TrimSpace(os.Getenv("JAVA_TOOL_OPTIONS") + " -XX:StartFlightRecording=filename=" +
		filepath.Join(recordings, "profile-%p.jfr") + ",settings=profile -XX:FlightRecorderOptions=stackdepth=256 -Xlog:jfr+startup=error")
	env := append(os.Environ(), "JAVA_TOOL_OPTIONS="+options)
	took, err := runWorkload(ctx, root, command, env)
	if err != nil {
		return nil, 0, 0, err
	}
	files, _ := filepath.Glob(filepath.Join(recordings, "*.jfr"))
	sort.Strings(files)
	var frames [][]jfrFrame
	jfr := jfrTool()
	for _, f := range files {
		out, err := exec.CommandContext(ctx, jfr, "print", "--json", "--stack-depth", "256", "--events", "jdk.ExecutionSample", f).Output()
		if err != nil {
			msg := ""
			if ee, ok := err.(*exec.ExitError); ok {
				msg = string(ee.Stderr)
			}
			return nil, 0, 0, fmt.Errorf("jfr print failed (jfr comes with the JDK): %v %s", err, msg)
		}
		var p jfrPrint
		if err := json.Unmarshal(out, &p); err != nil {
			return nil, 0, 0, fmt.Errorf("reading jfr's output: %w", err)
		}
		for _, e := range p.Recording.Events {
			frames = append(frames, e.Values.StackTrace.Frames)
		}
	}
	if len(frames) == 0 {
		return nil, 0, 0, fmt.Errorf("no samples were recorded: run the workload longer (Java is sampled every 10 ms)")
	}
	// Sources by class: `com/example/text/Strings` -> its file in the repository.
	sources := map[string]string{}
	rels, _ := walk.Files(root, nil)
	for _, rel := range rels {
		if !strings.HasSuffix(rel, ".java") {
			continue
		}
		data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		class := strings.TrimSuffix(rel[strings.LastIndex(rel, "/")+1:], ".java")
		if m := javaPackageLine.FindSubmatch(data); m != nil {
			class = strings.ReplaceAll(string(m[1]), ".", "/") + "/" + class
		}
		sources[class] = rel
	}
	type frame struct {
		file, name string
		line       int
	}
	var raw [][]*frame
	lowest := map[[2]string]int{}
	for _, fs := range frames {
		stack := make([]*frame, len(fs))
		for i, f := range fs {
			class := strings.ReplaceAll(f.Method.Type.Name, ".", "/")
			outer, _, _ := strings.Cut(class, "$")
			file, ok := sources[outer]
			if !ok {
				continue
			}
			fr := &frame{file, f.Method.Name, f.LineNumber}
			// JFR lists the innermost frame first: the stack goes outermost first.
			stack[len(fs)-1-i] = fr
			k := [2]string{file, fr.name}
			if l, seen := lowest[k]; !seen || fr.line < l {
				lowest[k] = fr.line
			}
		}
		raw = append(raw, stack)
	}
	texts := map[string]string{}
	keyOf := func(f *frame) key {
		if strings.HasPrefix(f.name, "lambda$") {
			return key{file: f.file, name: "(anonymous) " + f.name}
		}
		text, ok := texts[f.file]
		if !ok {
			data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.file)))
			text = string(data)
			texts[f.file] = text
		}
		near := lowest[[2]string{f.file, f.name}]
		line := javaDeclaration(text, f.name, near)
		if line == 0 {
			line = near
		}
		return key{file: f.file, name: f.name, line: line}
	}
	functions := map[key]*acc{}
	unowned := 0.0
	for _, stack := range raw {
		var seen []key
		var named *key
		var leaf *key
		for _, f := range stack {
			if f == nil {
				continue
			}
			k := keyOf(f)
			dup := false
			for _, s := range seen {
				dup = dup || s == k
			}
			if !dup {
				seen = append(seen, k)
				a := functions[k]
				if a == nil {
					a = &acc{callers: map[key]*callerAcc{}}
					functions[k] = a
				}
				a.totalMs += javaSampleMs
				if named != nil && *named != k {
					c := a.callers[*named]
					if c == nil {
						c = &callerAcc{}
						a.callers[*named] = c
					}
					c.ms += javaSampleMs
				}
			}
			if !strings.HasPrefix(k.name, "(anonymous)") {
				kk := k
				named = &kk
			}
			kk := k
			leaf = &kk
		}
		// The sample's own time goes to its innermost frame when that is the repository's.
		if n := len(stack); n > 0 && stack[n-1] != nil && leaf != nil {
			functions[*leaf].selfMs += javaSampleMs
		} else if leaf == nil {
			unowned += javaSampleMs
		}
	}
	return functions, unowned, float64(took.Microseconds()) / 1000, nil
}

// javaDeclaration is the line declaring method name in Java source: the nearest declaration at or
// above near, 0 when there is none.
func javaDeclaration(text, name string, near int) int {
	needle := name + "("
	best := 0
	for i, line := range strings.Split(text, "\n") {
		n := i + 1
		if n > max(near, 1) {
			break
		}
		at := strings.Index(line, needle)
		if at < 0 {
			continue
		}
		before := strings.TrimRightFunc(line[:at], unicode.IsSpace)
		last := rune(0)
		if before != "" {
			last = rune(before[len(before)-1])
		}
		declares := (unicode.IsLetter(last) || unicode.IsDigit(last) || last == '>' || last == ']' || last == '_') &&
			!strings.Contains(before, "=") && !strings.Contains(before, "return") && !strings.Contains(before, "new ") &&
			!strings.HasSuffix(before, ".") && !strings.HasSuffix(strings.TrimRightFunc(line, unicode.IsSpace), ";")
		if declares && at > 0 && unicode.IsSpace(rune(line[at-1])) {
			best = n
		}
	}
	return best
}

func (javaProfiler) Note() string {
	return "Java is profiled with Flight Recorder's execution samples, one every 10 ms per thread: a method " +
		"that runs for less than that may not show, and times are multiples of 10 ms."
}

// SpawnCalls: the Java profiler does not tell waits apart, as rust-anything's does not.
func (javaProfiler) SpawnCalls(string, string) []spawnCall { return nil }

func (javaProfiler) Functions(file string, data []byte) []lang.Fn {
	return java.FileExports(file, data)
}

func (javaProfiler) Compiled(string) []Compiled { return nil }
