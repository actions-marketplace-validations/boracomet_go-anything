package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
	"github.com/boracomet/go-anything/internal/lang/kotlin"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Drivers.Register(core.LangKotlin, kotlinDriver{}) }

// kotlinDriver runs a generated Kotlin driver (codegen.KotlinDriverSource) on the JVM. As
// rust-anything's `harness_kotlin.rs`, `kotlinc -include-runtime` compiles the original's
// sources into a jar to record; to diff it compiles the same sources with the wrapper files in
// place of the original files they stand for (rust-anything compiles Java JNI wrappers with
// javac instead; go-anything's wrapper is Kotlin calling the C library through FFM). The jars
// are kept in the work folder and reused while their inputs are unchanged: kotlinc takes
// seconds, and a driver is started again after a case it ends on.
type kotlinDriver struct{}

// kotlinScript is what Script writes: the driver is compiled, not run from a script, and this
// file only says so.
const kotlinScript = "go-anything compiles the Kotlin driver into .go-anything/kotlin-<side>/driver.jar\n"

func (kotlinDriver) Script() (string, []byte) { return "driver-kotlin.txt", []byte(kotlinScript) }

func (kotlinDriver) Command(r Run) (string, []string) {
	fail := func(err error) (string, []string) {
		return "sh", []string{"-c", `printf '%s\n' "$1" >&2; exit 1`, "sh", err.Error()}
	}
	if r.Mode == "bench" {
		original, err := kotlinCompile(r, false)
		if err != nil {
			return fail(err)
		}
		port, err := kotlinCompile(r, true)
		if err != nil {
			return fail(err)
		}
		child := kotlinJava(r, port, true)
		args := append(kotlinJava(r, original, false)[1:], r.Inputs, "bench", r.MinMs)
		return "java", append(args, child...)
	}
	port := r.Mode == "port"
	jar, err := kotlinCompile(r, port)
	if err != nil {
		return fail(err)
	}
	cmd := kotlinJava(r, jar, port)
	args := append(append(append([]string(nil), r.RuntimeArgs...), cmd[1:]...), r.Inputs, r.Mode)
	return "java", args
}

// kotlinJava is the java command line up to the main class: the port's side loads the library
// with FFM, which Java allows the unnamed module once `--enable-native-access` says so.
func kotlinJava(r Run, jar string, port bool) []string {
	args := []string{"java", "-XX:-UsePerfData", "-Xss64m", "-Dfile.encoding=UTF-8", "-Dstdout.encoding=UTF-8"}
	if port {
		lib, _ := filepath.Abs(build.Library(r.ModuleDir, r.Manifest))
		args = append(args, "--enable-native-access=ALL-UNNAMED", "-Dgo-anything.lib."+codegen.LibName(r.Manifest)+"="+lib)
	}
	cp := append([]string{jar}, UserClasspath()...)
	return append(args, "-cp", strings.Join(cp, string(os.PathListSeparator)), "GoAnythingDriver")
}

// Env: the JVM writes `Picked up JAVA_TOOL_OPTIONS` to standard error when that is set; nothing
// else is needed.
func (kotlinDriver) Env() []string { return nil }

// ErrorsAgree: the same exception class (its simple name, as rust-anything's Java driver records
// it), and with --messages the same message.
func (kotlinDriver) ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool {
	if mismatch.ErrorClass(expected) != mismatch.ErrorClass(actual) {
		return false
	}
	eText, _ := expected.Get("error")
	aText, _ := actual.Get("error")
	return !o.Messages || eText.Str() == aText.Str()
}

// kotlinNeedsAndroidSDK is a file under src/androidTest/, or one that imports android.*,
// androidx.* or com.google.android.*: it needs an SDK classpath this machine lacks.
func kotlinNeedsAndroidSDK(path string) bool {
	if strings.Contains(filepath.ToSlash(path), "/androidTest/") {
		return true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		l := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(l, "import android.") || strings.HasPrefix(l, "import androidx.") || strings.HasPrefix(l, "import com.google.android.") {
			return true
		}
	}
	return false
}

// kotlinSources are the original's Kotlin sources the driver compiles with: the unit's files and
// every other non-test source that needs no Android SDK (a unit's file may import a helper
// outside the unit).
func kotlinSources(m *core.Manifest, root string) ([]string, error) {
	ws, err := kotlin.Discover(root)
	if err != nil {
		return nil, err
	}
	unit := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(m.Unit, "./")))
	var all, kept []string
	for _, f := range ws.Files {
		if f.Kind != lang.Source {
			continue
		}
		abs := filepath.Join(root, filepath.FromSlash(f.Path))
		all = append(all, abs)
		if strings.HasPrefix(abs, unit) || !kotlinNeedsAndroidSDK(abs) {
			kept = append(kept, abs)
		}
	}
	if len(kept) == 0 {
		kept = all
	}
	sort.Strings(kept)
	return kept, nil
}

func kotlinc() (string, error) {
	if k := os.Getenv("KOTLINC"); k != "" {
		return k, nil
	}
	path, err := exec.LookPath("kotlinc")
	if err != nil {
		return "", fmt.Errorf("kotlinc is not on PATH: install Kotlin (`brew install kotlin`, https://kotlinlang.org/docs/command-line.html) to record and diff a Kotlin unit")
	}
	return path, nil
}

// kotlinCompile compiles the driver for one side and returns its jar: with the original's
// sources, or (port) with the wrapper files in place of the original files they stand for.
func kotlinCompile(r Run, port bool) (string, error) {
	m := r.Manifest
	root, err := m.OriginalRoot(r.ModuleDir)
	if err != nil {
		return "", err
	}
	driver, err := codegen.KotlinDriverSource(m, root)
	if err != nil {
		return "", err
	}
	side := "original"
	if port {
		side = "port"
	}
	dir := filepath.Join(r.ModuleDir, WorkDir, "kotlin-"+side)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	sources, err := kotlinSources(m, root)
	if err != nil {
		return "", err
	}
	runtimeFile := filepath.Join(r.ModuleDir, filepath.FromSlash(codegen.KotlinRuntimePath(m)))
	if !port {
		// The original's side needs the runtime's codec only; it is written fresh from the manifest.
		decls, err := codegen.KotlinDecls(m, root)
		if err != nil {
			return "", err
		}
		runtimeFile = filepath.Join(dir, "GoAnything.kt")
		if err := os.WriteFile(runtimeFile, []byte(codegen.KotlinRuntime(m, decls)), 0o644); err != nil {
			return "", err
		}
	}
	inputs := []string{runtimeFile}
	if port {
		replaced := map[string]bool{}
		for _, e := range m.Exports {
			if replaced[e.File] {
				continue
			}
			replaced[e.File] = true
			w := filepath.Join(r.ModuleDir, filepath.FromSlash(codegen.KotlinWrapperPath(e.File)))
			if _, err := os.Stat(w); err != nil {
				return "", fmt.Errorf("the Kotlin wrapper is missing (run `%s refresh`): %w", core.Name, err)
			}
			inputs = append(inputs, w)
		}
		for _, s := range sources {
			rel, err := filepath.Rel(root, s)
			if err == nil && replaced[filepath.ToSlash(rel)] {
				continue
			}
			inputs = append(inputs, s)
		}
	} else {
		inputs = append(inputs, sources...)
	}
	// The key is the inputs' contents and their paths relative to the original or the port module:
	// what the jar holds depends on nothing else, so a copy of the module (selftest's planted ports)
	// reuses a jar another copy compiled, through the shared cache below.
	h := sha256.New()
	h.Write([]byte(driver))
	for _, f := range inputs {
		data, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		name := filepath.Base(f)
		for _, base := range []string{root, r.ModuleDir, dir} {
			if rel, err := filepath.Rel(base, f); err == nil && !strings.HasPrefix(rel, "..") {
				name = filepath.ToSlash(rel)
				break
			}
		}
		fmt.Fprintf(h, "\x00%s\x00%d\x00", name, len(data))
		h.Write(data)
	}
	userCP := UserClasspath()
	for _, p := range userCP {
		fmt.Fprintf(h, "\x00cp\x00%s", p)
	}
	key := hex.EncodeToString(h.Sum(nil))
	jar := filepath.Join(dir, "driver.jar")
	keyFile := filepath.Join(dir, "driver.key")
	if old, err := os.ReadFile(keyFile); err == nil && string(old) == key {
		if _, err := os.Stat(jar); err == nil {
			return jar, nil
		}
	}
	_ = os.Remove(keyFile)
	shared := kotlinSharedJar(key)
	if shared != "" {
		if data, err := os.ReadFile(shared); err == nil {
			if err := os.WriteFile(jar, data, 0o644); err == nil {
				return jar, os.WriteFile(keyFile, []byte(key), 0o644)
			}
		}
	}
	mainFile := filepath.Join(dir, "GoAnythingDriver.kt")
	if err := os.WriteFile(mainFile, []byte(driver), 0o644); err != nil {
		return "", err
	}
	tool, err := kotlinc()
	if err != nil {
		return "", err
	}
	args := []string{"-include-runtime", "-nowarn", "-d", jar}
	if len(userCP) > 0 {
		args = append(args, "-cp", strings.Join(userCP, string(os.PathListSeparator)))
	}
	args = append(args, inputs...)
	cmd := exec.Command(tool, append(args, mainFile)...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		what := "kotlinc (driver with the original sources)"
		if port {
			what = "kotlinc (driver with the Go wrapper)"
		}
		text := lastLines(string(output), 30)
		if strings.Contains(text, "unresolved reference") {
			text += "\n\nThe sources use classes from outside their tree (a library or another module). Set CLASSPATH " +
				"to its jars or class folders before running record/diff/bench."
		}
		return "", fmt.Errorf("%s failed (%v):\n%s", what, err, text)
	}
	if shared != "" {
		if data, err := os.ReadFile(jar); err == nil && os.MkdirAll(filepath.Dir(shared), 0o755) == nil {
			tmp := fmt.Sprintf("%s.%d.tmp", shared, os.Getpid())
			if os.WriteFile(tmp, data, 0o644) == nil {
				_ = os.Rename(tmp, shared)
			}
		}
	}
	return jar, os.WriteFile(keyFile, []byte(key), 0o644)
}

// kotlinSharedJar is where a compiled driver jar is kept for any port module whose inputs have the
// same key: <user cache>/go-anything/kotlin/<key>.jar, or $GO_ANYTHING_KOTLIN_CACHE/<key>.jar
// ("off" turns it off). "" when there is no cache folder.
func kotlinSharedJar(key string) string {
	dir := os.Getenv("GO_ANYTHING_KOTLIN_CACHE")
	if dir == "off" {
		return ""
	}
	if dir == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(base, "go-anything", "kotlin")
	}
	return filepath.Join(dir, key+".jar")
}
