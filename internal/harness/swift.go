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
	"github.com/boracomet/go-anything/internal/lang/swift"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Drivers.Register(core.LangSwift, swiftDriver{}) }

// swiftDriver runs a generated `main.swift`, compiled by `swiftc` with the unit's target sources
// to record and with the generated wrapper over the Go library to diff (rust-anything's
// `harness_swift.rs`). Swift stops the whole program on a trap (an overflow, `!` on nil), so the
// compiled driver runs under a small shell script that notes which case was running and writes
// it as a trap (`"error_type": "trap"`); the harness then starts the driver again from the next
// case, as it does after any case the process ends on.
type swiftDriver struct{}

// swiftScript runs the compiled driver ($1) on the inputs ($2) and turns a stop into a trap.
const swiftScript = `#!/bin/sh
# go-anything: runs the compiled Swift driver, and writes a case that stopped it as a trap.
exe="$1"
inputs="$2"
progress="$inputs.progress"
errors="$inputs.stderr"
: > "$progress"
GO_ANYTHING_PROGRESS="$progress" "$exe" "$inputs" 2>"$errors"
code=$?
i=$(cat "$progress" 2>/dev/null)
if [ "$code" -ne 0 ]; then
  if [ -n "$i" ]; then
    msg=$(grep 'Fatal error' "$errors" | tail -n 1 | sed 's/.*Fatal error/Fatal error/' | tr -d '"\\' | tr -d '\000-\037')
    [ -z "$msg" ] && msg="the program stopped"
    printf '{"i":%s,"error":"%s","error_type":"trap"}\n' "$i" "$msg" >&3
    rm -f "$progress" "$errors"
    exit 0
  fi
  cat "$errors" >&2
  rm -f "$progress" "$errors"
  exit "$code"
fi
rm -f "$progress" "$errors"
exit 0
`

func (swiftDriver) Script() (string, []byte) { return "driver-swift.sh", []byte(swiftScript) }

func (swiftDriver) Command(r Run) (string, []string) {
	exe, err := swiftCompile(r)
	if err != nil {
		return "sh", []string{"-c", `printf '%s\n' "$1" >&2; exit 1`, "sh", err.Error()}
	}
	return "sh", []string{r.Script, exe, r.Inputs}
}

// Env makes a Swift Dictionary or Set iterate the same way in every run.
func (swiftDriver) Env() []string { return []string{"SWIFT_DETERMINISTIC_HASHING=1"} }

// ErrorsAgree: Swift compares an error's type and its text, always; a trap agrees with a trap
// whatever the message says (the original's is Swift's, the port's is the wrapper's).
func (swiftDriver) ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool {
	eClass, aClass := mismatch.ErrorClass(expected), mismatch.ErrorClass(actual)
	if eClass != aClass {
		return false
	}
	if eClass == "trap" {
		return true
	}
	eText, _ := expected.Get("error")
	aText, _ := actual.Get("error")
	return eText.Str() == aText.Str()
}

func swiftc() (string, error) {
	if s := os.Getenv("SWIFTC"); s != "" {
		return s, nil
	}
	path, err := exec.LookPath("swiftc")
	if err != nil {
		return "", fmt.Errorf("swiftc is not on PATH: install Xcode or a Swift 5.9+ toolchain (https://www.swift.org/install/) to record and diff a Swift unit")
	}
	return path, nil
}

// swiftTargetDir is the folder of the target a file belongs to: `Sources/<Target>` in a SwiftPM
// package, else the file's own folder.
func swiftTargetDir(file string) string {
	parts := strings.Split(file, "/")
	for i, p := range parts {
		if p == "Sources" && i+2 < len(parts) {
			return strings.Join(parts[:i+2], "/")
		}
	}
	if i := strings.LastIndex(file, "/"); i >= 0 {
		return file[:i]
	}
	return ""
}

func swiftIsEntry(path string) bool {
	if filepath.Base(path) == "main.swift" {
		return true
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "@main") {
			return true
		}
	}
	return false
}

// swiftSources are the non-test, non-UI sources of the targets holding the unit's exports,
// without entry points (the driver has its own).
func swiftSources(m *core.Manifest, root string) ([]string, error) {
	ws, err := (swift.Plugin{}).Discover(root)
	if err != nil {
		return nil, err
	}
	targets := map[string]bool{}
	for _, e := range m.Exports {
		targets[swiftTargetDir(e.File)] = true
	}
	for _, k := range m.Kept {
		targets[swiftTargetDir(k.File)] = true
	}
	var files []string
	for _, f := range ws.Files {
		if f.Kind != lang.Source {
			continue
		}
		in := false
		for t := range targets {
			if t == "" {
				in = in || !strings.Contains(f.Path, "/")
			} else {
				in = in || strings.HasPrefix(f.Path, t+"/")
			}
		}
		abs := filepath.Join(root, filepath.FromSlash(f.Path))
		if in && !swiftIsEntry(abs) {
			files = append(files, abs)
		}
	}
	sort.Strings(files)
	return files, nil
}

// swiftCompile compiles the driver for r's side and returns its path. The result is kept in the
// work folder and reused while its inputs (the driver's source, the original's files or the
// wrapper and the library) are as they were: a driver is started again after every trap.
func swiftCompile(r Run) (string, error) {
	m := r.Manifest
	port := r.Mode == "port"
	if r.Mode == "bench" {
		return "", fmt.Errorf("`bench` is not built for Swift yet (rust-anything's harness_swift bench)")
	}
	root, err := m.OriginalRoot(r.ModuleDir)
	if err != nil {
		return "", err
	}
	main, err := codegen.SwiftDriverSource(m, root, port)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(r.ModuleDir, WorkDir, "swift-"+r.Mode)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	exe := filepath.Join(dir, "driver")
	var inputs []string
	args := []string{"-module-name", codegen.SwiftDriverModule}
	h := sha256.New()
	h.Write([]byte(main))
	if port {
		wrapper := filepath.Join(r.ModuleDir, filepath.FromSlash(codegen.SwiftWrapperPath(m)))
		if _, err := os.Stat(wrapper); err != nil {
			return "", fmt.Errorf("the Swift wrapper is missing (run `%s refresh`): %w", core.Name, err)
		}
		swiftDir, buildDir := filepath.Join(r.ModuleDir, "swift"), filepath.Join(r.ModuleDir, build.Dir)
		inputs = append(inputs, wrapper, build.Library(r.ModuleDir, m))
		args = append(args, wrapper, "-I", swiftDir, "-L", buildDir, "-Xlinker", "-rpath", "-Xlinker", buildDir)
	} else {
		files, err := swiftSources(m, root)
		if err != nil {
			return "", err
		}
		if len(files) == 0 {
			return "", fmt.Errorf("no Swift sources to compile for `%s`", m.Unit)
		}
		inputs = files
		args = append(args, files...)
	}
	for _, f := range inputs {
		data, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "\x00%s\x00", f)
		if filepath.Ext(f) == ".swift" {
			h.Write(data)
		} else if st, err := os.Stat(f); err == nil {
			fmt.Fprintf(h, "%d %d", st.Size(), st.ModTime().UnixNano())
		}
	}
	key := hex.EncodeToString(h.Sum(nil))
	keyFile := filepath.Join(dir, "driver.key")
	if old, err := os.ReadFile(keyFile); err == nil && string(old) == key {
		if _, err := os.Stat(exe); err == nil {
			return exe, nil
		}
	}
	_ = os.Remove(keyFile)
	mainFile := filepath.Join(dir, "main.swift")
	if err := os.WriteFile(mainFile, []byte(main), 0o644); err != nil {
		return "", err
	}
	tool, err := swiftc()
	if err != nil {
		return "", err
	}
	args = append(args, mainFile, "-o", exe)
	cmd := exec.Command(tool, args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		what := "swiftc (driver with the original)"
		if port {
			what = "swiftc (driver with the Go wrapper)"
		}
		return "", fmt.Errorf("%s failed (%v):\n%s", what, err, lastLines(string(output), 30))
	}
	return exe, os.WriteFile(keyFile, []byte(key), 0o644)
}
