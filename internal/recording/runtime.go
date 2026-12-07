package recording

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

// Runtime is the program a recording ran the original under, and the version line it printed
// (`recorded-from.json`'s `runtime`: {"program": "node", "version": "v22.11.0"}).
type Runtime struct {
	Program string `json:"program"`
	Version string `json:"version"`
}

// runtimeProgram is the program each harness runs the original with and the arguments that
// print its version (rust-anything's `runtime_program`).
func runtimeProgram(lang core.Lang) (string, []string) {
	switch lang {
	case core.LangTS:
		return "node", []string{"--version"}
	case core.LangPython:
		if _, err := exec.LookPath("python3"); err == nil {
			return "python3", []string{"--version"}
		}
		return "python", []string{"--version"}
	case core.LangC:
		cc := os.Getenv("CC")
		if cc == "" {
			cc = "cc"
		}
		return cc, []string{"--version"}
	case core.LangRuby:
		return "ruby", []string{"--version"}
	case core.LangJava, core.LangKotlin:
		return "java", []string{"-version"}
	case core.LangPHP:
		return "php", []string{"--version"}
	case core.LangCSharp:
		return "dotnet", []string{"--version"}
	case core.LangPowerShell:
		return "pwsh", []string{"--version"}
	case core.LangSwift:
		return "swiftc", []string{"--version"}
	case core.LangRust:
		return "cargo", []string{"--version"}
	}
	return "", nil
}

// probe runs a program for its version banner: the first line it prints, on either stream, that
// is not a JVM's "Picked up JAVA_TOOL_OPTIONS" notice. "" when it does not run or exits non-zero. A variable so
// tests need no installed runtime.
var probe = func(program string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	// A process the program started may keep its output open: do not wait for it.
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "" // it does not run (macOS's `java` stub exits 1 with an error text)
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "Picked up ") {
			return line
		}
	}
	return ""
}

// RuntimeOf is the runtime the original of a unit in lang runs under on this machine; nil when
// the program does not run or prints nothing, or lang has none.
func RuntimeOf(lang core.Lang) *Runtime {
	program, args := runtimeProgram(lang)
	if program == "" {
		return nil
	}
	version := probe(program, args...)
	if version == "" {
		return nil
	}
	return &Runtime{Program: program, Version: version}
}

// RuntimeNote is the note for a recording made under another runtime than this run uses: "" when
// they agree, or when either is unknown (a recording from before, or no runtime that runs now).
// It is a note, not a failure: most results do not depend on the version, and when one does
// (Unicode tables, `Intl`, sort stability, float printing), a mismatch would otherwise be blamed
// on the port.
func RuntimeNote(moduleDir string, m *core.Manifest) string {
	saved, err := ReadRecordedFrom(moduleDir)
	if err != nil || saved.Runtime == nil || saved.Runtime.Program == "" || saved.Runtime.Version == "" {
		return ""
	}
	return runtimeNote(saved.Runtime, RuntimeOf(m.Language), moduleDir)
}

func runtimeNote(was, now *Runtime, moduleDir string) string {
	if now == nil || *was == *now {
		return ""
	}
	return fmt.Sprintf("the recording was made under `%s` (%s) and this run uses `%s` (%s): a mismatch may come from the runtime rather than the port. Record again under the runtime the app runs on (`%s record %s`) to compare like with like",
		was.Program, was.Version, now.Program, now.Version, core.Name, moduleDir)
}
