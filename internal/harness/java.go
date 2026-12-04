package harness

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/java"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Drivers.Register(core.LangJava, javaDriver{}) }

//go:embed driver.java
var driverJava string

// javaDriver runs GoAnythingDriver (driver.java), a reflection driver compiled with the JSON
// codec, on the original's classes (compiled from the whole source tree) or on the wrapper
// classes (`java/` in the port module) over the Go library (rust-anything's `harness_java.rs`).
// The classes of each side are compiled once and reused while their sources are unchanged.
type javaDriver struct{}

func (javaDriver) Script() (string, []byte) { return "GoAnythingDriver.java", []byte(driverJava) }

func (javaDriver) Command(r Run) (string, []string) {
	args, err := javaCommand(r)
	if err != nil {
		return "sh", []string{"-c", `printf '%s\n' "$1" >&2; exit 1`, "sh", err.Error()}
	}
	return javaTool("java"), args
}

func (javaDriver) Env() []string { return nil }

// ErrorsAgree: the same exception class (its simple name), and with --messages the same text.
func (javaDriver) ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool {
	if mismatch.ErrorClass(actual) == "GoPanic" || mismatch.ErrorClass(expected) != mismatch.ErrorClass(actual) {
		return false
	}
	eText, _ := expected.Get("error")
	aText, _ := actual.Get("error")
	return !o.Messages || eText.Str() == aText.Str()
}

// javaTool is `java` or `javac`: from JAVA_HOME when it is set, else from PATH.
func javaTool(name string) string {
	if home := os.Getenv("JAVA_HOME"); home != "" {
		p := filepath.Join(home, "bin", name)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return name
}

// UserClasspath is the CLASSPATH variable's entries, made absolute (javac and java run in other
// folders); a `lib/*` entry keeps its `*`.
func UserClasspath() []string {
	var out []string
	for _, p := range filepath.SplitList(os.Getenv("CLASSPATH")) {
		if p == "" {
			continue
		}
		if abs, err := filepath.Abs(p); err == nil {
			if strings.HasSuffix(p, "*") && !strings.HasSuffix(abs, "*") {
				abs = filepath.Join(abs, "*")
			}
			p = abs
		}
		out = append(out, p)
	}
	return out
}

// missingClasses reports whether javac failed on types it could not find, as a Gradle or Maven
// module compiled without its dependencies does.
func missingClasses(javac string) bool {
	for _, l := range strings.Split(javac, "\n") {
		if strings.Contains(l, ": error: cannot find symbol") || (strings.Contains(l, ": error: package ") && strings.HasSuffix(strings.TrimSpace(l), " does not exist")) {
			return true
		}
	}
	return false
}

// javaSources are the original's non-test sources: the whole tree, since the unit's classes may
// use others of the same module.
func javaSources(root string) ([]string, error) {
	ws, err := java.Discover(root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range ws.Files {
		if f.Kind == lang.Source {
			out = append(out, filepath.Join(root, filepath.FromSlash(f.Path)))
		}
	}
	return out, nil
}

func javaFilesUnder(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".java") {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// javaCompile compiles sources into dir with classpath cp, unless dir already holds them: the
// key is the hash of the sources and the classpath.
func javaCompile(dir string, sources, cp []string, what string) error {
	return javaCompileRelease(dir, sources, cp, what, "")
}

// javaCompileRelease is javaCompile for the class file version of a Java release (`--release`),
// or javac's own when release is empty.
func javaCompileRelease(dir string, sources, cp []string, what, release string) error {
	h := sha256.New()
	for _, f := range sources {
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "\x00%s\x00", f)
		h.Write(data)
	}
	fmt.Fprintf(h, "\x00cp\x00%s\x00release\x00%s", strings.Join(cp, string(os.PathListSeparator)), release)
	key := hex.EncodeToString(h.Sum(nil))
	keyFile := dir + ".key"
	if old, err := os.ReadFile(keyFile); err == nil && string(old) == key {
		if _, err := os.Stat(dir); err == nil {
			return nil
		}
	}
	_ = os.Remove(keyFile)
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// The sources go in an argument file: a large tree passes the command line's limit.
	list := dir + ".sources"
	quoted := make([]string, len(sources))
	for i, s := range sources {
		quoted[i] = `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
	}
	if err := os.WriteFile(list, []byte(strings.Join(quoted, "\n")+"\n"), 0o644); err != nil {
		return err
	}
	args := []string{"-encoding", "UTF-8", "-nowarn", "-proc:none", "-d", dir}
	if release != "" {
		args = append(args, "--release", release)
	}
	if len(cp) > 0 {
		args = append(args, "-cp", strings.Join(cp, string(os.PathListSeparator)))
	}
	args = append(args, "@"+list)
	output, err := exec.Command(javaTool("javac"), args...).CombinedOutput()
	if err != nil {
		var lines []string
		for _, l := range strings.Split(string(output), "\n") {
			if !strings.HasPrefix(l, "Picked up JAVA_TOOL_OPTIONS") {
				lines = append(lines, l)
			}
		}
		text := fmt.Sprintf("%s failed (%v):\n%s", what, err, lastLines(strings.Join(lines, "\n"), 30))
		if missingClasses(text) {
			text += "\n\nThe sources use classes from outside their tree (a library or another module). Set CLASSPATH " +
				"to the jars and class folders the project builds against and run again: javac and the driver both read it."
		}
		if _, lookErr := exec.LookPath(javaTool("javac")); lookErr != nil {
			text = "javac is not on PATH: install a JDK (22 or newer, for the FFM API the wrapper uses) to record and diff a Java unit"
		}
		return fmt.Errorf("%s", text)
	}
	return os.WriteFile(keyFile, []byte(key), 0o644)
}

// JavaClasses compiles what a run needs and returns the support classes (the driver and the
// codec), the original's class path and, for port and bench, the port's (the wrapper classes
// before the original's, whose other classes they use).
func JavaClasses(moduleDir string, m *core.Manifest, script string, port bool) (support string, original, ported []string, err error) {
	return javaClasses(moduleDir, m, script, port, "")
}

// javaClasses is JavaClasses for a Java release (`--release`; "" for javac's own), each release
// in folders of its own.
func javaClasses(moduleDir string, m *core.Manifest, script string, port bool, release string) (support string, original, ported []string, err error) {
	work := filepath.Join(moduleDir, WorkDir)
	suffix := ""
	if release != "" {
		suffix = "-" + release
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return "", nil, nil, err
	}
	srcDir := filepath.Join(work, "java-support-src", "goanything")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		return "", nil, nil, err
	}
	supportSources := []string{script}
	for name, text := range codegen.JavaSupport() {
		p := filepath.Join(srcDir, name)
		if old, err := os.ReadFile(p); err != nil || string(old) != text {
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				return "", nil, nil, err
			}
		}
		supportSources = append(supportSources, p)
	}
	sort.Strings(supportSources)
	support = filepath.Join(work, "java-support"+suffix)
	if err := javaCompileRelease(support, supportSources, nil, "javac (the go-anything driver)", release); err != nil {
		return "", nil, nil, err
	}
	sources, err := javaSources(root)
	if err != nil {
		return "", nil, nil, err
	}
	user := UserClasspath()
	orig := filepath.Join(work, "java-original"+suffix)
	if err := javaCompileRelease(orig, sources, user, "javac (the original sources)", release); err != nil {
		return "", nil, nil, err
	}
	original = append([]string{orig}, user...)
	if !port {
		return support, original, nil, nil
	}
	wrapper := javaFilesUnder(filepath.Join(moduleDir, codegen.JavaDir))
	if len(wrapper) == 0 {
		return "", nil, nil, fmt.Errorf("the Java wrapper is missing from %s (run `%s refresh`)", filepath.Join(moduleDir, codegen.JavaDir), core.Name)
	}
	portDir := filepath.Join(work, "java-port"+suffix)
	if err := javaCompileRelease(portDir, wrapper, append([]string{support}, original...), "javac (the Java wrapper over the Go library)", release); err != nil {
		return "", nil, nil, err
	}
	return support, original, append([]string{portDir}, original...), nil
}

// JavaRunFlags are the `java` options every run of the original or the port takes: UTF-8, no
// perf data file (a busy machine can print a warning to standard output for it), native access
// for the FFM calls, and the library's path.
func JavaRunFlags(moduleDir string, m *core.Manifest) []string {
	flags := []string{"-Dfile.encoding=UTF-8", "-Dstdout.encoding=UTF-8", "-XX:-UsePerfData", "-Xss16m", "--enable-native-access=ALL-UNNAMED"}
	if lib, err := filepath.Abs(build.Library(moduleDir, m)); err == nil {
		flags = append(flags, "-Dgo-anything.lib."+codegen.LibName(m)+"="+lib)
	}
	return flags
}

func javaCommand(r Run) ([]string, error) {
	m := r.Manifest
	port := r.Mode == "port" || r.Mode == "bench"
	support, original, ported, err := JavaClasses(r.ModuleDir, m, r.Script, port)
	if err != nil {
		return nil, err
	}
	root, err := m.OriginalRoot(r.ModuleDir)
	if err != nil {
		return nil, err
	}
	targetsFile, err := javaTargetsFile(r.ModuleDir, m, root)
	if err != nil {
		return nil, err
	}
	sep := string(os.PathListSeparator)
	portCP := "-"
	if port {
		portCP = strings.Join(ported, sep)
	}
	args := append(JavaRunFlags(r.ModuleDir, m), r.RuntimeArgs...)
	args = append(args, "-cp", support, "goanything.GoAnythingDriver", r.Mode, r.Inputs, targetsFile, strings.Join(original, sep), portCP)
	if r.Mode == "bench" {
		args = append(args, r.MinMs)
	}
	return args, nil
}

// javaTargetsFile writes the driver's targets (codegen.JavaTargets) into the work folder.
func javaTargetsFile(moduleDir string, m *core.Manifest, root string) (string, error) {
	targets, err := codegen.JavaTargets(m, root)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(targets)
	if err != nil {
		return "", err
	}
	targetsFile := filepath.Join(moduleDir, WorkDir, "java-targets.json")
	return targetsFile, writeAtomic(targetsFile, data)
}
