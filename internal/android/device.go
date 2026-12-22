package android

// On-device recording and diffing over adb (rust-anything's `android_device.rs`).
//
// The cases are generated on the host (the same generator as `record`), but the original Java or
// Kotlin runs under ART and the results come back as the same `cases.jsonl`. Both sides use
// go-anything's driver: it is compiled to Java classes, dexed with d8 together with the original's
// classes (record) or the generated wrapper classes (diff), and started with `app_process`. This
// covers logic units; Android UI, lifecycle and SDK-only classes stay outside the profile.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/boracomet/go-anything/internal/builtfrom"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

// Device is a connected device, its scratch folder and the libraries folder diff takes the
// port's library from. Close removes the folder, including when a step failed, so a recording
// does not leave jars and libraries behind on the device.
type Device struct {
	Serial string
	Dir    string
	// JNILibs is where `build --profile android` installed the libraries: <module>/jniLibs when
	// empty.
	JNILibs string

	abiOnce sync.Once
	abi     string
	abiErr  error
}

var nextScratch atomic.Uint64

// ScratchDir is a device folder no other run uses: the process id alone is shared by two hosts
// on one device and by a later run after a crash left its folder behind.
func ScratchDir() string {
	return fmt.Sprintf("/data/local/tmp/go-anything-%d-%d-%d", os.Getpid(), time.Now().UnixNano(), nextScratch.Add(1)-1)
}

// Connect picks the device (explicit, else ANDROID_SERIAL, else the only one connected) and
// makes its scratch folder.
func Connect(explicit, jniLibs string) (*Device, error) {
	serial, err := Select(explicit)
	if err != nil {
		return nil, err
	}
	d := &Device{Serial: serial, Dir: ScratchDir(), JNILibs: jniLibs}
	if _, err := ADB(serial, 10*time.Second, "device scratch folder", "shell", "mkdir", "-p", d.Dir); err != nil {
		return nil, err
	}
	return d, nil
}

// Close removes the scratch folder.
func (d *Device) Close() {
	_, _ = ADB(d.Serial, 10*time.Second, "device cleanup", "shell", "rm", "-rf", d.Dir)
}

// ABI is the device's primary ABI (`ro.product.cpu.abi`).
func (d *Device) ABI() (Abi, error) {
	d.abiOnce.Do(func() {
		out, err := ADB(d.Serial, 10*time.Second, "device ABI", "shell", "getprop", "ro.product.cpu.abi")
		if err != nil {
			d.abiErr = err
			return
		}
		d.abi = strings.TrimSpace(out)
		if d.abi == "" {
			d.abiErr = errors.New("the device did not report ro.product.cpu.abi")
		}
	})
	if d.abiErr != nil {
		return "", d.abiErr
	}
	return ParseAbi(d.abi)
}

// Library is the port's library built for the device's ABI, refused when it is missing or not
// recorded as built from the port's sources as they are now (builtfrom.AndroidStale).
func (d *Device) Library(moduleDir string, m *core.Manifest) (string, error) {
	a, err := d.ABI()
	if err != nil {
		return "", err
	}
	base := d.JNILibs
	if base == "" {
		base = filepath.Join(moduleDir, "jniLibs")
	}
	lib := filepath.Join(base, string(a), "lib"+codegen.LibName(m)+".so")
	again := fmt.Sprintf("run `%s build %s --profile android --abi %s` first", core.Name, moduleDir, a)
	if !isFile(lib) {
		return "", fmt.Errorf("no %s for the device ABI %s; %s", lib, a, again)
	}
	why, err := builtfrom.AndroidStale(moduleDir, string(a), lib)
	if err != nil {
		return "", err
	}
	if why != "" {
		return "", fmt.Errorf("%s %s, so diff would not test the current port; %s", lib, why, again)
	}
	return lib, nil
}

// ADBPath is adb: on PATH, else in the SDK's platform-tools.
func ADBPath() (string, error) {
	if p, err := exec.LookPath("adb"); err == nil {
		return p, nil
	}
	for _, sdk := range sdkCandidates() {
		p := filepath.Join(sdk, "platform-tools", "adb")
		if isFile(p) {
			return p, nil
		}
	}
	return "", errors.New("adb not found: install the SDK's platform-tools (`sdkmanager \"platform-tools\"`) and put them on PATH")
}

// ADB runs adb on the device serial (none: the server) and returns its standard output.
func ADB(serial string, timeout time.Duration, what string, args ...string) (string, error) {
	adb, err := ADBPath()
	if err != nil {
		return "", err
	}
	if serial != "" {
		args = append([]string{"-s", serial}, args...)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, adb, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		text := strings.TrimSpace(stderr.String())
		if text == "" {
			text = strings.TrimSpace(stdout.String())
		}
		if text == "" {
			text = err.Error()
		}
		return "", fmt.Errorf("adb %s failed: %s", what, text)
	}
	return stdout.String(), nil
}

// Select is the device to use: explicit, else ANDROID_SERIAL, else the only connected one.
func Select(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if s := strings.TrimSpace(os.Getenv("ANDROID_SERIAL")); s != "" {
		return s, nil
	}
	list, err := ADB("", 10*time.Second, "device list", "devices")
	if err != nil {
		return "", err
	}
	return selectFrom(list)
}

func selectFrom(list string) (string, error) {
	var devices []string
	for _, l := range strings.Split(list, "\n") {
		if s, ok := strings.CutSuffix(strings.TrimRight(l, "\r"), "\tdevice"); ok && strings.TrimSpace(s) != "" {
			devices = append(devices, strings.TrimSpace(s))
		}
	}
	switch len(devices) {
	case 1:
		return devices[0], nil
	case 0:
		return "", errors.New("no connected Android device; connect one or pass --device <serial>")
	}
	return "", fmt.Errorf("%d Android devices connected (%s); pass --device <serial>", len(devices), strings.Join(devices, ", "))
}

// sdkCandidates are ANDROID_HOME, ANDROID_SDK_ROOT and the usual SDK folders.
func sdkCandidates() []string {
	var out []string
	for _, v := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if p := os.Getenv(v); p != "" {
			out = append(out, p)
		}
	}
	return append(out, SDKFolders()...)
}

// SDKTools are d8 from the newest installed build-tools and the newest platform's android.jar.
func SDKTools() (d8, androidJar string, err error) {
	// ANDROID_HOME often points at an old or deleted SDK: take the first real one.
	sdk := ""
	for _, p := range sdkCandidates() {
		if isDir(filepath.Join(p, "build-tools")) && isDir(filepath.Join(p, "platforms")) {
			sdk = p
			break
		}
	}
	if sdk == "" {
		return "", "", errors.New("Android SDK not found; set ANDROID_HOME")
	}
	newestWith := func(dir, file string) string {
		entries, _ := os.ReadDir(dir)
		var found []string
		for _, e := range entries {
			if isFile(filepath.Join(dir, e.Name(), file)) {
				found = append(found, filepath.Join(dir, e.Name()))
			}
		}
		if p := newest(found); p != "" {
			return filepath.Join(p, file)
		}
		return ""
	}
	if d8 = newestWith(filepath.Join(sdk, "build-tools"), "d8"); d8 == "" {
		return "", "", errors.New("no d8 in the SDK's build-tools; install build-tools with sdkmanager")
	}
	if androidJar = newestWith(filepath.Join(sdk, "platforms"), "android.jar"); androidJar == "" {
		return "", "", errors.New("no android.jar in the SDK's platforms; install a platform with sdkmanager")
	}
	return d8, androidJar, nil
}

// Dex packs the classes of inputs (class folders and jars, earlier ones winning on a name both
// have) into one jar that ART can put on its class path: a jar of classes.dex made by d8, kept in
// work and reused while the classes are the same. The wrappers' FFM loader goes in too (d8 wants
// a nested class's nest mates, and only warns about the java.lang.foreign classes android.jar
// lacks): ART never loads it, since the wrappers take the JNI path there.
func Dex(work string, inputs []string) (string, error) {
	if err := os.MkdirAll(work, 0o755); err != nil {
		return "", err
	}
	classes := filepath.Join(work, "classes.jar")
	if err := packClasses(classes, inputs); err != nil {
		return "", err
	}
	data, err := os.ReadFile(classes)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	key := hex.EncodeToString(sum[:])
	out := filepath.Join(work, "driver.jar")
	keyFile := filepath.Join(work, "driver.key")
	if old, err := os.ReadFile(keyFile); err == nil && string(old) == key && isFile(out) {
		return out, nil
	}
	_ = os.Remove(keyFile)
	d8, androidJar, err := SDKTools()
	if err != nil {
		return "", err
	}
	_ = os.Remove(out)
	cmd := exec.Command(d8, "--min-api", strconv.Itoa(DefaultAPI), "--lib", androidJar, "--output", out, classes)
	if _, err := run(cmd, "d8 (dex the driver)"); err != nil {
		return "", err
	}
	return out, os.WriteFile(keyFile, []byte(key), 0o644)
}

// packClasses writes the .class files of inputs into one jar, in a stable order.
func packClasses(out string, inputs []string) error {
	type entry struct {
		name string
		data []byte
	}
	seen := map[string]bool{}
	var entries []entry
	add := func(name string, read func() ([]byte, error)) error {
		if !strings.HasSuffix(name, ".class") || seen[name] {
			return nil
		}
		data, err := read()
		if err != nil {
			return err
		}
		seen[name] = true
		entries = append(entries, entry{name, data})
		return nil
	}
	for _, in := range inputs {
		if isDir(in) {
			err := filepath.WalkDir(in, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(in, p)
				return add(filepath.ToSlash(rel), func() ([]byte, error) { return os.ReadFile(p) })
			})
			if err != nil {
				return err
			}
			continue
		}
		r, err := zip.OpenReader(in)
		if err != nil {
			return fmt.Errorf("reading %s: %w", in, err)
		}
		for _, f := range r.File {
			if err := add(f.Name, func() ([]byte, error) {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(rc)
			}); err != nil {
				r.Close()
				return err
			}
		}
		r.Close()
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		f, err := w.CreateHeader(&zip.FileHeader{Name: e.name, Method: zip.Deflate})
		if err != nil {
			return err
		}
		if _, err := f.Write(e.data); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return os.WriteFile(out, buf.Bytes(), 0o644)
}

// ShellQuote quotes s for the device's shell.
func ShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// DriverCommand is the local command that runs a driver on the device: it pushes the files
// (local path to the name in the scratch folder), then runs app_process with the dexed jar on its
// class path, the environment env, the JVM properties props and the main class with args. The
// driver's result lines come back on the local descriptor 3, as from a local driver; everything
// else the device prints goes to standard error.
func (d *Device) DriverCommand(push [][2]string, env, props []string, main string, args []string) (string, []string, error) {
	adb, err := ADBPath()
	if err != nil {
		return "", nil, err
	}
	// The driver writes its results to descriptor 3, made a pipe to cat, which streams them back
	// on adb's standard output: the shell's own descriptors are a socket, which the driver could
	// not open by path (/dev/fd/3), and the device's SELinux policy allows no FIFO in its
	// scratch folder. The driver's standard output goes to standard error.
	var remote []string
	remote = append(remote, "cd "+ShellQuote(d.Dir)+" && {")
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		remote = append(remote, k+"="+ShellQuote(v))
	}
	remote = append(remote, "CLASSPATH="+ShellQuote(d.Dir+"/driver.jar"), "app_process", "-Dfile.encoding=UTF-8")
	for _, p := range props {
		remote = append(remote, ShellQuote("-D"+p))
	}
	remote = append(remote, "/system/bin", ShellQuote(main))
	for _, a := range args {
		remote = append(remote, ShellQuote(a))
	}
	remote = append(remote, "3>&1 1>&2; } | cat")
	script := `adb="$1"; serial="$2"; shift 2
while [ "$#" -gt 1 ]; do
  "$adb" -s "$serial" push "$1" "$2" >/dev/null || exit 1
  shift 2
done
exec "$adb" -s "$serial" shell "$1" >&3`
	shArgs := []string{"-c", script, "sh", adb, d.Serial}
	for _, p := range push {
		shArgs = append(shArgs, p[0], d.Dir+"/"+p[1])
	}
	shArgs = append(shArgs, strings.Join(remote, " "))
	return "sh", shArgs, nil
}

// Remote is the path of name in the scratch folder.
func (d *Device) Remote(name string) string { return d.Dir + "/" + name }

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
