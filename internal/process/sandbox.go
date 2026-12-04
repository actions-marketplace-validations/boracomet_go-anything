package process

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// The limits a sandboxed original runs under.
const (
	// EnvSandboxCPU is the CPU time each process may use, in seconds: 600 by default.
	EnvSandboxCPU = "GO_ANYTHING_SANDBOX_CPU"
	// EnvSandboxMemoryMB is the data memory each process may use, in MiB: 4096 by default. Linux
	// only: macOS does not enforce it.
	EnvSandboxMemoryMB = "GO_ANYTHING_SANDBOX_MEMORY_MB"
)

// Sandbox is where `record --sandbox` and `fuzz --sandbox` run the original: no network, its
// repository read-only, and CPU and memory limits. bubblewrap on Linux (the whole file system
// read-only apart from Scratch and Writable), sandbox-exec on macOS (writes refused in the
// repository only, and no memory limit, which macOS does not enforce).
type Sandbox struct {
	// ReadOnly is the original's repository: read, never written.
	ReadOnly string
	// Scratch is a folder of the run's own it may write to, also its TMPDIR on Linux.
	Scratch string
	// Writable are more folders it may write to (the recording's work folder).
	Writable []string
	// Loopback keeps loopback open: a server go-anything sends requests to, and the effect
	// sinks (macOS only; refused on Linux).
	Loopback bool
}

// SandboxInstall is how to get the sandbox tool, for a missing tool and for `doctor`.
func SandboxInstall() string { return sandboxInstall(runtime.GOOS) }

func sandboxInstall(goos string) string {
	if goos == "darwin" {
		return "sandbox-exec ships with macOS at /usr/bin/sandbox-exec"
	}
	return "sudo apt install bubblewrap  (or `sudo dnf install bubblewrap`, `sudo pacman -S bubblewrap`)"
}

// macOSTool is where sandbox-exec is on every macOS.
const macOSTool = "/usr/bin/sandbox-exec"

// SandboxTool is the program the sandbox runs with on this system: sandbox-exec on macOS,
// bubblewrap (`bwrap`) on Linux. A missing tool is an error that says how to install it; there
// is no unsandboxed fallback.
func SandboxTool() (string, error) {
	return sandboxTool(runtime.GOOS, os.Getenv("PATH"))
}

func sandboxTool(goos, path string) (string, error) {
	switch goos {
	case "darwin":
		if info, err := os.Stat(macOSTool); err != nil || info.IsDir() {
			return "", fmt.Errorf("`--sandbox` needs sandbox-exec, which is missing: %s", sandboxInstall(goos))
		}
		return macOSTool, nil
	case "linux":
		if tool := lookIn(path, "bwrap"); tool != "" {
			return tool, nil
		}
		return "", fmt.Errorf("`--sandbox` needs bubblewrap (`bwrap`), which is not on PATH; install it with `%s`, or run `go-anything doctor`", sandboxInstall(goos))
	}
	return "", errors.New("`--sandbox` runs on Linux (bubblewrap) and macOS (sandbox-exec), not on this system; record without it")
}

// lookIn is the first executable file called name in the folders of a PATH value, or "".
func lookIn(path, name string) string {
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			if abs, err := filepath.Abs(p); err == nil {
				return abs
			}
			return p
		}
	}
	return ""
}

func envNumber(name string, def uint64) uint64 {
	n, err := strconv.ParseUint(strings.TrimSpace(os.Getenv(name)), 10, 64)
	if err != nil || n == 0 {
		return def
	}
	return n
}

// SandboxCPU is GO_ANYTHING_SANDBOX_CPU seconds of CPU time per process, 600 by default.
func SandboxCPU() uint64 { return envNumber(EnvSandboxCPU, 600) }

// SandboxMemoryMB is GO_ANYTHING_SANDBOX_MEMORY_MB of data memory per process, 4096 by default.
func SandboxMemoryMB() uint64 { return envNumber(EnvSandboxMemoryMB, 4096) }

// restored are the variables the shell that sets the limits changes; `env` puts them back as the
// program would have had them unsandboxed.
var restored = []string{"PWD", "OLDPWD", "SHLVL", "_"}

// Wrap is cmd (its program, arguments, environment and working directory) run inside the
// sandbox, with the environment it would get unsandboxed. Give the result its stdio and extra
// files afterwards.
func (s Sandbox) Wrap(cmd *exec.Cmd) (*exec.Cmd, error) {
	tool, err := SandboxTool()
	if err != nil {
		return nil, err
	}
	return s.wrap(runtime.GOOS, tool, cmd)
}

// wrap builds the sandboxed command for goos with its tool: kept apart from Wrap so the Linux
// command line can be checked on any system.
func (s Sandbox) wrap(goos, tool string, cmd *exec.Cmd) (*exec.Cmd, error) {
	if s.Loopback && goos == "linux" {
		return nil, errors.New("`--sandbox` gives the original a network of its own on Linux (bubblewrap's --unshare-net), so no loopback is shared with go-anything: it cannot reach a server's port (`--http`) or let the original reach local effect sinks (`--effects`). Record those without `--sandbox`; on macOS loopback stays open")
	}
	if cmd.Err != nil {
		return nil, StartError(cmd, cmd.Err)
	}
	program := cmd.Path
	if !filepath.IsAbs(program) {
		program = filepath.Join(cmd.Dir, program)
	}
	if info, err := os.Stat(program); err != nil || info.IsDir() {
		return nil, StartError(cmd, exec.ErrNotFound)
	}
	if strings.Contains(program, "=") {
		return nil, fmt.Errorf("cannot run %s in the sandbox: `env` would read a program path with `=` as a variable", program)
	}
	readOnly, err := real(s.ReadOnly)
	if err != nil {
		return nil, err
	}
	scratch, err := real(s.Scratch)
	if err != nil {
		return nil, err
	}
	var writable []string
	for _, w := range s.Writable {
		r, err := real(w)
		if err != nil {
			return nil, err
		}
		writable = append(writable, r)
	}
	dir := cmd.Dir
	if dir != "" {
		if r, err := real(dir); err == nil {
			dir = r
		}
	}

	var args []string
	if goos == "darwin" {
		profile := `(version 1)(allow default)(deny network*)(deny file-write* (subpath (param "REPO")))`
		if s.Loopback {
			profile += `(allow network-outbound (remote ip "localhost:*"))` +
				`(allow network-inbound (local ip "localhost:*"))` +
				`(allow network-bind (local ip "localhost:*"))`
		}
		args = append(args, "-D", "REPO="+readOnly)
		for i, d := range append([]string{scratch}, writable...) {
			profile += fmt.Sprintf(`(allow file-write* (subpath (param "W%d")))`, i)
			args = append(args, "-D", fmt.Sprintf("W%d=%s", i, d))
		}
		args = append(args, "-p", profile)
	} else {
		args = append(args, "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc")
		for _, d := range append([]string{scratch}, writable...) {
			args = append(args, "--bind", d, d)
		}
		args = append(args, "--unshare-net", "--unshare-pid", "--unshare-ipc", "--die-with-parent", "--new-session")
		args = append(args, "--setenv", "TMPDIR", scratch)
		if dir != "" {
			args = append(args, "--chdir", dir)
		}
		args = append(args, "--")
	}
	script := fmt.Sprintf("ulimit -t %d", SandboxCPU())
	if goos == "linux" {
		script += fmt.Sprintf(" && ulimit -d %d", SandboxMemoryMB()*1024)
	}
	script += ` || exit 126; exec /usr/bin/env "$@"`
	args = append(args, "/bin/sh", "-c", script, "sh")
	effective := map[string]string{}
	for _, kv := range cmd.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			effective[k] = v
		}
	}
	var sets []string
	for _, key := range restored {
		if v, ok := effective[key]; ok {
			sets = append(sets, key+"="+v)
		} else {
			args = append(args, "-u", key)
		}
	}
	args = append(args, sets...)
	args = append(args, program)
	args = append(args, cmd.Args[min(1, len(cmd.Args)):]...)

	out := exec.Command(tool, args...)
	out.Env = cmd.Env
	out.Dir = dir
	return out, nil
}

func real(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", p, err)
	}
	r, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolving %s: %w", p, err)
	}
	return r, nil
}

// SandboxReady says whether `--sandbox` can run here: the tool it runs with, or why not. It
// wraps `true` the way a recording is wrapped, so a bubblewrap that is installed but may not
// make namespaces shows up here rather than in the middle of a recording. `doctor` calls it.
func SandboxReady() (string, error) {
	tool, err := SandboxTool()
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "go-anything-sandbox-check-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	t := exec.Command("true")
	t.Dir = dir
	cmd, err := Sandbox{ReadOnly: dir, Scratch: dir}.Wrap(t)
	if err != nil {
		return "", err
	}
	out, err := Run(cmd, Quick)
	if err != nil {
		return "", err
	}
	if !out.Success() {
		return "", fmt.Errorf("%s is installed but could not start a sandbox: %s", tool, strings.TrimSpace(string(out.Stderr)))
	}
	return tool, nil
}
