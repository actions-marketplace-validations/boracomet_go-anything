package process

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The Linux sandbox cannot run on the machine these tests were written on (macOS): its command
// line is checked as built, from the reference's `Sandbox::wrap`. It has not been run.
func TestTheLinuxSandboxCommandLine(t *testing.T) {
	repo, scratch, work := t.TempDir(), t.TempDir(), t.TempDir()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	t.Setenv(EnvSandboxCPU, "7")
	t.Setenv(EnvSandboxMemoryMB, "100")
	inner := exec.Command("sh", "-c", "echo hi")
	inner.Dir = repo
	inner.Env = []string{"FOO=1", "PWD=/somewhere"}
	cmd, err := Sandbox{ReadOnly: repo, Scratch: scratch, Writable: []string{work}}.wrap("linux", "/usr/bin/bwrap", inner)
	if err != nil {
		t.Fatal(err)
	}
	r := func(p string) string { p, _ = filepath.EvalSymlinks(p); return p }
	shPath, _ := filepath.Abs(sh)
	want := []string{"/usr/bin/bwrap",
		"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--bind", r(scratch), r(scratch), "--bind", r(work), r(work),
		"--unshare-net", "--unshare-pid", "--unshare-ipc", "--die-with-parent", "--new-session",
		"--setenv", "TMPDIR", r(scratch), "--chdir", r(repo), "--",
		"/bin/sh", "-c", `ulimit -t 7 && ulimit -d 102400 || exit 126; exec /usr/bin/env "$@"`, "sh",
		"-u", "OLDPWD", "-u", "SHLVL", "-u", "_", "PWD=/somewhere",
		shPath, "-c", "echo hi"}
	if !reflect.DeepEqual(cmd.Args, want) {
		t.Errorf("bwrap command line:\n got %q\nwant %q", cmd.Args, want)
	}
	if !reflect.DeepEqual(cmd.Env, inner.Env) || cmd.Dir != r(repo) {
		t.Errorf("env %q, dir %q", cmd.Env, cmd.Dir)
	}
	// Loopback cannot be shared with bubblewrap's own network.
	_, err = Sandbox{ReadOnly: repo, Scratch: scratch, Loopback: true}.wrap("linux", "/usr/bin/bwrap", inner)
	if err == nil || !strings.Contains(err.Error(), "--unshare-net") {
		t.Errorf("loopback on Linux: %v", err)
	}
}

func TestTheMacOSSandboxCommandLine(t *testing.T) {
	repo, scratch := t.TempDir(), t.TempDir()
	t.Setenv(EnvSandboxCPU, "")
	inner := exec.Command("sh", "-c", "true")
	inner.Dir = repo
	cmd, err := Sandbox{ReadOnly: repo, Scratch: scratch}.wrap("darwin", macOSTool, inner)
	if err != nil {
		t.Fatal(err)
	}
	r := func(p string) string { p, _ = filepath.EvalSymlinks(p); return p }
	got := strings.Join(cmd.Args, "\n")
	for _, want := range []string{
		"-D\nREPO=" + r(repo), "-D\nW0=" + r(scratch),
		`(deny network*)(deny file-write* (subpath (param "REPO")))(allow file-write* (subpath (param "W0")))`,
		`ulimit -t 600 || exit 126; exec /usr/bin/env "$@"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("sandbox-exec command line lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "ulimit -d") {
		t.Error("macOS does not enforce a data limit; the reference sets none there")
	}
}

// A missing tool is a refusal that says how to install it, never an unsandboxed run.
func TestAMissingSandboxToolIsRefused(t *testing.T) {
	_, err := sandboxTool("linux", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "bubblewrap") || !strings.Contains(err.Error(), "apt install bubblewrap") {
		t.Errorf("no bwrap: %v", err)
	}
	_, err = sandboxTool("windows", "")
	if err == nil || !strings.Contains(err.Error(), "record without it") {
		t.Errorf("windows: %v", err)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "bwrap")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := sandboxTool("linux", dir); err != nil || got != fake {
		t.Errorf("bwrap on PATH: %q, %v", got, err)
	}
	if !strings.Contains(sandboxInstall("darwin"), "/usr/bin/sandbox-exec") {
		t.Error(sandboxInstall("darwin"))
	}
}

func TestAProgramThatIsNotThereIsNamedBeforeTheSandboxStarts(t *testing.T) {
	_, err := Sandbox{ReadOnly: t.TempDir(), Scratch: t.TempDir()}.wrap("linux", "/usr/bin/bwrap", exec.Command("go-anything-nonexistent-program-498"))
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("%v", err)
	}
}

func sandboxRuns(t *testing.T) {
	t.Helper()
	if _, err := SandboxReady(); err != nil {
		t.Skipf("no sandbox here: %v", err)
	}
}

// process.rs `a_sandboxed_program_gets_the_environment_it_gets_unsandboxed`, on the sandbox of
// this system.
func TestASandboxedProgramGetsTheEnvironmentItGetsUnsandboxed(t *testing.T) {
	sandboxRuns(t)
	dir := t.TempDir()
	vars := func(text string) map[string]string {
		out := map[string]string{}
		for _, line := range strings.Split(text, "\n") {
			if k, v, ok := strings.Cut(line, "="); ok && k != "TMPDIR" {
				out[k] = v
			}
		}
		return out
	}
	run := func(cmd *exec.Cmd) map[string]string {
		out, err := Run(cmd, Quick)
		if err != nil || !out.Success() {
			t.Fatalf("%v %s", err, out.Stderr)
		}
		return vars(string(out.Stdout))
	}
	plain := func(env []string) *exec.Cmd {
		c := exec.Command("env")
		c.Dir = dir
		c.Env = env
		return c
	}
	for _, env := range [][]string{nil, {"FOO=1"}} {
		wrapped, err := Sandbox{ReadOnly: dir, Scratch: dir}.Wrap(plain(env))
		if err != nil {
			t.Fatal(err)
		}
		in, out := run(wrapped), run(plain(env))
		var differ []string
		for k := range in {
			if in[k] != out[k] {
				differ = append(differ, k)
			}
		}
		for k := range out {
			if _, ok := in[k]; !ok {
				differ = append(differ, k)
			}
		}
		// The names only: a failure must not print the environment, which can hold tokens.
		if len(differ) > 0 {
			t.Errorf("env %v: the sandbox changed %v", env, differ)
		}
		if env != nil && (len(in) != 1 || in["FOO"] != "1") {
			t.Errorf("only what the command sets reaches it, got %d variables", len(in))
		}
	}
}

// The sandbox of this system refuses a write into the repository and a connection, and keeps
// the scratch folder writable.
func TestTheSandboxRefusesWritesToTheRepositoryAndTheNetwork(t *testing.T) {
	sandboxRuns(t)
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	repo, scratch := t.TempDir(), t.TempDir()
	sh := func(script string) *Output {
		c := exec.Command("sh", "-c", script)
		c.Dir = repo
		w, err := Sandbox{ReadOnly: repo, Scratch: scratch}.Wrap(c)
		if err != nil {
			t.Fatal(err)
		}
		out, err := Run(w, 30*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := sh("echo x > marker.txt"); out.Success() {
		t.Error("the sandboxed program wrote into the repository")
	}
	if _, err := os.Stat(filepath.Join(repo, "marker.txt")); err == nil {
		t.Error("marker.txt exists")
	}
	if out := sh("echo x > " + filepath.Join(scratch, "ok.txt")); !out.Success() {
		t.Errorf("the scratch folder is not writable: %s", out.Stderr)
	}
	if _, err := exec.LookPath("python3"); err == nil {
		// A server that really listens, on this machine's loopback: the connection works without
		// the sandbox and must not work within it. How it fails differs: sandbox-exec denies the
		// call (PermissionError), bubblewrap gives the program a network of its own where nobody
		// listens (ConnectionRefusedError). A port nobody listens on would be refused either way
		// and prove nothing.
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				c.Close()
			}
		}()
		port := ln.Addr().(*net.TCPAddr).Port
		connect := fmt.Sprintf(`python3 -c "import socket; socket.create_connection(('127.0.0.1', %d), timeout=2)" 2>&1; echo status=$?`, port)
		control := exec.Command("sh", "-c", connect)
		if got, err := control.Output(); err != nil || !strings.Contains(string(got), "status=0") {
			t.Fatalf("the connection does not work without the sandbox either, so it proves nothing: %s %v", got, err)
		}
		if out := sh(connect); strings.Contains(string(out.Stdout), "status=0") {
			t.Errorf("the sandboxed program reached a server on this machine: %s", out.Stdout)
		}
	}
}
