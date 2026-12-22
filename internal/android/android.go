// Package android builds a Java or Kotlin unit's Go port for Android: the C shared library for
// each ABI, linked by the NDK's clang and installed into `jniLibs/` (rust-anything's
// `android.rs`).
//
// The JVM records and diffs on the host; an Android app needs the same library built for its ABIs
// instead. This builds with Go's own cross-compiler (GOOS=android, cgo, `-buildmode=c-shared`)
// and the NDK's clang as the C compiler and linker, so nothing but Go and the NDK is needed. The
// library adds one JNI entry point (codegen.JNIGlue) to the two C symbols of the ABI, because
// Android's runtime has no FFM API: the generated wrappers call it there.
//
// `record` and `diff` run on a desktop JVM, or under ART on a connected device with `--profile
// android` (device.go). What this adds is a library Gradle can package:
// `<module>/jniLibs/<abi>/lib<lib>.so`.
package android

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/builtfrom"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

// MinAPI is the lowest API level: the generated Java runtime uses `java.util.Optional` and
// `java.util.function` (API 24) and `java.nio.file.Files` (API 26), so a library built for a
// lower API would load but fail in the wrapper before the first call reaches Go. API 26 is the
// honest floor, as in rust-anything.
const MinAPI = 26

// DefaultAPI is the API level the libraries target when `--api` is not given.
const DefaultAPI = MinAPI

// Abi is an Android ABI, by the name Gradle gives its folder.
type Abi string

const (
	Arm64  Abi = "arm64-v8a"
	Armv7  Abi = "armeabi-v7a"
	X86_64 Abi = "x86_64"
	X86    Abi = "x86"
)

// DefaultABIs are built when `--abi` is not given: phones (64 and 32 bit) and emulators.
var DefaultABIs = []Abi{Arm64, Armv7, X86_64}

// ParseAbi reads an ABI by its Gradle name.
func ParseAbi(name string) (Abi, error) {
	switch a := Abi(name); a {
	case Arm64, Armv7, X86_64, X86:
		return a, nil
	}
	return "", fmt.Errorf("unknown Android ABI `%s`; use one of arm64-v8a, armeabi-v7a, x86_64, x86", name)
}

// GoArch is the GOARCH (and GOARM) Go builds the ABI with.
func (a Abi) GoArch() (goarch, goarm string) {
	switch a {
	case Arm64:
		return "arm64", ""
	case Armv7:
		return "arm", "7"
	case X86_64:
		return "amd64", ""
	}
	return "386", ""
}

// ClangPrefix is the NDK clang driver's prefix; the API level is appended
// (`aarch64-linux-android26-clang`).
func (a Abi) ClangPrefix() string {
	switch a {
	case Arm64:
		return "aarch64-linux-android"
	case Armv7:
		return "armv7a-linux-androideabi"
	case X86_64:
		return "x86_64-linux-android"
	}
	return "i686-linux-android"
}

// is64Bit: Android's 16 KB page-size requirement applies to 64-bit libraries.
func (a Abi) is64Bit() bool { return a == Arm64 || a == X86_64 }

// Library is one installed library.
type Library struct {
	ABI  string `json:"abi"`
	Path string `json:"path"`
	// EntryPoints are the exported symbols checked against the library's dynamic symbols.
	EntryPoints int `json:"entry_points"`
}

// Report is what an Android build did.
type Report struct {
	NDK       string    `json:"ndk"`
	API       int       `json:"api"`
	Libraries []Library `json:"libraries"`
}

// Options are `build --profile android`'s flags.
type Options struct {
	ABIs []string // DefaultABIs when empty
	API  int      // DefaultAPI when 0
	NDK  string   // found from the environment and the SDK when empty
	Out  string   // <module>/jniLibs when empty
}

// GlueFile is the JNI file Build writes into the port module for the build and removes after.
const GlueFile = "goanything_jni_android.c"

// Build builds the JNI library for each ABI, installs it under `<out>/<abi>/` and records what it
// was built from, which `diff --profile android` asks for.
func Build(ctx context.Context, moduleDir string, opts Options) (*Report, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	var report *Report
	err = builtfrom.Android(ctx, moduleDir, func() (map[string]string, error) {
		var err error
		if report, err = buildABIs(ctx, moduleDir, opts); err != nil {
			return nil, err
		}
		libs := map[string]string{}
		for _, l := range report.Libraries {
			libs[l.ABI] = l.Path
		}
		return libs, nil
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}

func buildABIs(ctx context.Context, moduleDir string, opts Options) (*Report, error) {
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	if m.Language != core.LangJava && m.Language != core.LangKotlin {
		return nil, fmt.Errorf("an Android build needs a JNI port module (Java or Kotlin), not %s", m.Language.DisplayName())
	}
	if m.Kind != core.BridgeCShared {
		return nil, fmt.Errorf("an Android build needs a C shared library port module, not %q", m.Kind)
	}
	if opts.API == 0 {
		opts.API = DefaultAPI
	}
	if err := CheckAPI(opts.API); err != nil {
		return nil, err
	}
	ndk, err := NDKRoot(opts.NDK)
	if err != nil {
		return nil, err
	}
	bin := toolchainBin(ndk)
	var abis []Abi
	if len(opts.ABIs) == 0 {
		abis = append(abis, DefaultABIs...)
	}
	for _, name := range opts.ABIs {
		a, err := ParseAbi(name)
		if err != nil {
			return nil, err
		}
		if !contains(abis, a) {
			abis = append(abis, a)
		}
	}
	if err := checkWrapper(moduleDir, m); err != nil {
		return nil, err
	}
	out := opts.Out
	if out == "" {
		out = filepath.Join(moduleDir, "jniLibs")
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return nil, err
	}
	glue := filepath.Join(moduleDir, GlueFile)
	if err := os.WriteFile(glue, []byte(codegen.JNIGlue(m)), 0o644); err != nil {
		return nil, err
	}
	defer os.Remove(glue)
	lib := codegen.LibName(m)
	report := &Report{NDK: ndk, API: opts.API}
	for _, a := range abis {
		clang := filepath.Join(bin, fmt.Sprintf("%s%d-clang", a.ClangPrefix(), opts.API))
		if !isFile(clang) {
			return nil, fmt.Errorf("no NDK clang for API %d at %s; this NDK does not ship that API level, lower `--api` (minimum %d)", opts.API, clang, MinAPI)
		}
		work := filepath.Join(moduleDir, ".go-anything", "android", string(a))
		if err := os.MkdirAll(work, 0o755); err != nil {
			return nil, err
		}
		built := filepath.Join(work, "lib"+lib+".so")
		goarch, goarm := a.GoArch()
		cmd := exec.CommandContext(ctx, "go", "build", "-buildmode=c-shared", "-trimpath", "-o", built, ".")
		cmd.Dir = moduleDir
		cmd.Env = append(os.Environ(), "GOOS=android", "GOARCH="+goarch, "CGO_ENABLED=1", "CC="+clang,
			"GOWORK=off", "GOFLAGS=-mod=mod",
			// Android requires 16 KB ELF alignment on 64-bit devices (Play enforces it for new apps
			// since 2025). NDK r28+ does this by default; the flags are harmless on newer NDKs.
			"CGO_LDFLAGS=-Wl,-z,max-page-size=16384 -Wl,-z,common-page-size=16384")
		if goarm != "" {
			cmd.Env = append(cmd.Env, "GOARM="+goarm)
		}
		started := time.Now()
		if _, err := run(cmd, "go build (GOOS=android GOARCH="+goarch+", ABI "+string(a)+")"); err != nil {
			return nil, err
		}
		n, err := CheckSymbols(m, a, filepath.Join(bin, "llvm-nm"), built)
		if err != nil {
			return nil, err
		}
		if err := checkPageSize(a, filepath.Join(bin, "llvm-readelf"), built); err != nil {
			return nil, err
		}
		dest := filepath.Join(out, string(a), "lib"+lib+".so")
		if err := install(built, dest, started); err != nil {
			return nil, err
		}
		report.Libraries = append(report.Libraries, Library{ABI: string(a), Path: dest, EntryPoints: n})
	}
	return report, nil
}

func contains(abis []Abi, a Abi) bool {
	for _, x := range abis {
		if x == a {
			return true
		}
	}
	return false
}

// checkWrapper refuses a wrapper generated before the Android path existed: it would load the
// library with FFM, which ART does not have, and fail on the device.
func checkWrapper(moduleDir string, m *core.Manifest) error {
	var file, marker string
	if m.Language == core.LangJava {
		file = filepath.Join(moduleDir, codegen.JavaDir, "goanything", codegen.JavaNative(m)+".java")
		marker = "static native byte[] call(byte[] request);"
	} else {
		file = filepath.Join(moduleDir, filepath.FromSlash(codegen.KotlinRuntimePath(m)))
		marker = "object GAJni"
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("the wrapper is missing (%s): run `%s refresh %s` first", file, core.Name, moduleDir)
	}
	if !bytes.Contains(data, []byte(marker)) {
		return fmt.Errorf("%s was generated before the Android JNI path: run `%s refresh %s` first", file, core.Name, moduleDir)
	}
	return nil
}

// CheckAPI refuses an API below MinAPI: the generated Java runtime needs API 26+ even though the
// NDK itself can link for API 21.
func CheckAPI(api int) error {
	if api < MinAPI {
		return fmt.Errorf("--api %d is too low: the generated Java runtime needs API %d+ (java.util.Optional, java.util.function, java.nio.file.Files)", api, MinAPI)
	}
	return nil
}

// NDKRoot is the NDK root: `--ndk`, then ANDROID_NDK_HOME / ANDROID_NDK_ROOT, then the newest
// complete NDK under ANDROID_HOME / ANDROID_SDK_ROOT, then the usual SDK folders.
func NDKRoot(explicit string) (string, error) {
	if explicit != "" {
		return validNDK(explicit)
	}
	for _, v := range []string{"ANDROID_NDK_HOME", "ANDROID_NDK_ROOT"} {
		if p, ok := os.LookupEnv(v); ok {
			ndk, err := validNDK(p)
			if err != nil {
				return "", fmt.Errorf("%s: %w; point %s at an installed NDK or unset it", v, err, v)
			}
			return ndk, nil
		}
	}
	for _, v := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if sdk := os.Getenv(v); sdk != "" {
			if ndk := newestNDK(filepath.Join(sdk, "ndk")); ndk != "" {
				return ndk, nil
			}
		}
	}
	for _, sdk := range SDKFolders() {
		if ndk := newestNDK(filepath.Join(sdk, "ndk")); ndk != "" {
			return ndk, nil
		}
	}
	return "", errors.New("Android NDK not found: set ANDROID_NDK_HOME, pass `--ndk <path>`, or install one with `sdkmanager \"ndk;28.0.13004108\"`")
}

func toolchainBin(ndk string) string {
	return filepath.Join(ndk, "toolchains", "llvm", "prebuilt", HostTag(), "bin")
}

// validNDK: a usable NDK needs its clang toolchain for this host, not just a `source.properties`
// file: an interrupted `sdkmanager` download often leaves an empty newer folder behind.
func validNDK(path string) (string, error) {
	if st, err := os.Stat(toolchainBin(path)); err == nil && st.IsDir() {
		return path, nil
	}
	return "", fmt.Errorf("%s is not a usable Android NDK (no toolchains/llvm/prebuilt/%s/bin)", path, HostTag())
}

// newestNDK is the complete NDK of dir with the highest version, or "".
func newestNDK(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var found []string
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if !isFile(filepath.Join(p, "source.properties")) {
			continue
		}
		if _, err := validNDK(p); err == nil {
			found = append(found, p)
		}
	}
	return newest(found)
}

// newest is the path whose base name has the highest version (its runs of digits compared as
// numbers), or "".
func newest(paths []string) string {
	key := func(p string) []int {
		var k []int
		for _, part := range strings.FieldsFunc(filepath.Base(p), func(r rune) bool { return r < '0' || r > '9' }) {
			if n, err := strconv.Atoi(part); err == nil {
				k = append(k, n)
			}
		}
		return k
	}
	sort.SliceStable(paths, func(i, j int) bool {
		a, b := key(paths[i]), key(paths[j])
		for k := 0; k < len(a) && k < len(b); k++ {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return len(a) < len(b)
	})
	if len(paths) == 0 {
		return ""
	}
	return paths[len(paths)-1]
}

// SDKFolders are where the Android SDK usually lives.
func SDKFolders() []string {
	var out []string
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(home, "Android", "Sdk"), filepath.Join(home, "Library", "Android", "sdk"),
			filepath.Join(home, "Documents", "Android", "Sdk"))
	}
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			out = append(out, filepath.Join(local, "Android", "Sdk"))
		}
	}
	return append(out, "/usr/lib/android-sdk", "/opt/android-sdk")
}

// HostTag is the NDK prebuilt folder for this machine: the prebuilts are x86_64 even on arm64
// Macs and Linux machines.
func HostTag() string {
	switch runtime.GOOS {
	case "darwin":
		return "darwin-x86_64"
	case "windows":
		return "windows-x86_64"
	}
	return "linux-x86_64"
}

// ExpectedSymbols are what the library must export: the JNI entry point of the wrapper's class
// and the two C symbols of the ABI.
func ExpectedSymbols(m *core.Manifest) []string {
	return []string{codegen.JNISymbol(codegen.JNIClass(m), "call"), core.ABICall, core.ABIFree}
}

// CheckSymbols checks that the built library exports every expected symbol, which catches a
// library that links but would fail `System.loadLibrary` with UnsatisfiedLinkError on the first
// call. It returns how many it checked.
func CheckSymbols(m *core.Manifest, a Abi, nm, library string) (int, error) {
	expected := ExpectedSymbols(m)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	have, err := exec.CommandContext(ctx, nm, "-D", "--defined-only", library).Output()
	if err != nil {
		return 0, fmt.Errorf("%s failed on %s: %v", nm, library, err)
	}
	var missing []string
	for _, s := range expected {
		found := false
		for _, l := range strings.Split(string(have), "\n") {
			for _, w := range strings.Fields(l) {
				if w == s {
					found = true
				}
			}
		}
		if !found {
			missing = append(missing, s)
		}
	}
	if len(missing) > 0 {
		return 0, fmt.Errorf("the %s library %s does not export %s", a, library, strings.Join(missing, ", "))
	}
	return len(expected), nil
}

// checkPageSize: every LOAD segment of a 64-bit Android library must be 16 KB aligned.
func checkPageSize(a Abi, readelf, library string) error {
	if !a.is64Bit() {
		return nil
	}
	text, err := run(exec.Command(readelf, "-l", library), "llvm-readelf -l (ABI "+string(a)+")")
	if err != nil {
		return err
	}
	if err := CheckAlignment(text); err != nil {
		return fmt.Errorf("checking %s: %w", library, err)
	}
	return nil
}

// CheckAlignment reads `llvm-readelf -l` and refuses a LOAD segment aligned below 16 KB.
func CheckAlignment(readelf string) error {
	var segments, misaligned []string
	for _, l := range strings.Split(readelf, "\n") {
		f := strings.Fields(l)
		if len(f) == 0 || f[0] != "LOAD" {
			continue
		}
		segments = append(segments, l)
		align, err := strconv.ParseUint(strings.TrimPrefix(f[len(f)-1], "0x"), 16, 64)
		if err != nil || align < 0x4000 {
			misaligned = append(misaligned, l)
		}
	}
	if len(segments) == 0 {
		return errors.New("llvm-readelf listed no LOAD segments")
	}
	if len(misaligned) > 0 {
		noun, verb := "LOAD segments", "are"
		if len(misaligned) == 1 {
			noun, verb = "LOAD segment", "is"
		}
		return fmt.Errorf("%d %s %s not 16 KB aligned: %s", len(misaligned), noun, verb, misaligned[0])
	}
	return nil
}

// run runs a build tool and returns its standard output, or its last 25 lines of standard error.
func run(cmd *exec.Cmd, what string) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		lines := strings.Split(strings.TrimRight(stderr.String(), "\n"), "\n")
		if len(lines) > 25 {
			lines = lines[len(lines)-25:]
		}
		return "", fmt.Errorf("%s failed (%v):\n%s", what, err, strings.Join(lines, "\n"))
	}
	return stdout.String(), nil
}

// install copies built to dest, dated when its build started: a source saved during the build is
// then newer than the library, and diff refuses it instead of testing the version before the edit.
func install(built, dest string, started time.Time) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	in, err := os.Open(built)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dest + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Chtimes(tmp, started, started); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
