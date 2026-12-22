package harness_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/android"
	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/recording"
)

// needNDK skips when no Android NDK is installed: `build --profile android` needs its clang.
func needNDK(t *testing.T) string {
	t.Helper()
	need(t, "go")
	ndk, err := android.NDKRoot("")
	if err != nil {
		t.Skipf("no Android NDK on this machine: %v", err)
	}
	return ndk
}

// javaAndroidModule bridges the Java fixture's text unit and writes its correct port.
func javaAndroidModule(t *testing.T) string {
	t.Helper()
	repo := copyFixtureTree(t, filepath.Join("..", "..", "testdata", "fixtures", "java"))
	p, err := core.PluginFor(core.LangJava)
	if err != nil {
		t.Fatal(err)
	}
	unit := "src/main/java/com/example/text/"
	ux, err := p.Exports(repo, unit)
	if err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: unit, Lang: core.LangJava, Name: "textkit-go"}, ux)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "java", "go-port", "port.go.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	writePort(t, out.ModuleDir, strings.ReplaceAll(string(data), "{{lib}}", "textkit_go"))
	return out.ModuleDir
}

func copyFixtureTree(t *testing.T, src string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "repo")
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	return dst
}

// rust-anything's Android build, run for real: one library per ABI, linked by the NDK's clang,
// exporting the JNI entry point of the wrapper's class and the two C symbols, 16 KB aligned on
// 64-bit, installed into jniLibs/<abi>/, and the module left as it was (the JNI glue removed).
func TestAndroidBuildJavaForEveryKindOfABI(t *testing.T) {
	ndk := needNDK(t)
	need(t, "javac", "java")
	dir := javaAndroidModule(t)
	report, err := android.Build(context.Background(), dir, android.Options{ABIs: []string{"arm64-v8a", "x86", "arm64-v8a"}})
	if err != nil {
		t.Fatal(err)
	}
	if report.NDK != ndk || report.API != android.DefaultAPI || len(report.Libraries) != 2 {
		t.Fatalf("%+v", report)
	}
	bin := filepath.Join(ndk, "toolchains", "llvm", "prebuilt", android.HostTag(), "bin")
	for _, l := range report.Libraries {
		if l.Path != filepath.Join(dir, "jniLibs", l.ABI, "libtextkit_go.so") || l.EntryPoints != 3 {
			t.Fatalf("%+v", l)
		}
		out, err := exec.Command(filepath.Join(bin, "llvm-readelf"), "-h", l.Path).Output()
		if err != nil {
			t.Fatal(err)
		}
		machine := map[string]string{"arm64-v8a": "AArch64", "x86": "Intel 80386"}[l.ABI]
		if !strings.Contains(string(out), machine) {
			t.Fatalf("%s is not built for %s:\n%s", l.Path, machine, out)
		}
	}
	syms, err := exec.Command(filepath.Join(bin, "llvm-nm"), "-D", "--defined-only", report.Libraries[0].Path).Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(syms), "Java_goanything_NativeTextkitGo_00024Jni_call") {
		t.Fatalf("no JNI entry point:\n%s", syms)
	}
	if _, err := os.Stat(filepath.Join(dir, android.GlueFile)); err == nil {
		t.Fatal("the JNI glue was left in the port module")
	}
	// The host build is unaffected by the Android one.
	mustBuild(t, dir)
	expectAllMatch(t, diffAfterRecord(t, dir))
}

func diffAfterRecord(t *testing.T, dir string) *harness.Outcome {
	t.Helper()
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 10}); err != nil {
		t.Fatal(err)
	}
	return diff(t, dir)
}

// The Kotlin runtime's JNI object has its own entry point, in the module's package.
func TestAndroidBuildKotlin(t *testing.T) {
	needNDK(t)
	repo := copyKotlinFixture(t)
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/main/kotlin/com/example/text/Strings.kt", Lang: core.LangKotlin, Name: "text-go"})
	if err != nil {
		t.Fatal(err)
	}
	writePort(t, out.ModuleDir, kotlinPortWith("text_go", nil))
	report, err := android.Build(context.Background(), out.ModuleDir, android.Options{ABIs: []string{"x86_64"}, API: 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Libraries) != 1 || report.API != 30 || report.Libraries[0].EntryPoints != 3 {
		t.Fatalf("%+v", report)
	}
	m, err := core.ReadManifest(out.ModuleDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := android.ExpectedSymbols(m)[0]; got != "Java_goanything_text_1go_GAJni_call" {
		t.Fatalf("Kotlin JNI symbol %s", got)
	}
}

// The refusals come before anything is built: a unit of another language, too low an API, an
// unknown ABI, an NDK that is not one, and a wrapper generated before the JNI path.
func TestAndroidBuildRefusals(t *testing.T) {
	need(t, "go")
	dir := javaAndroidModule(t)
	ctx := context.Background()
	for _, c := range []struct {
		opts android.Options
		want string
	}{
		{android.Options{API: 21}, "--api 21 is too low: the generated Java runtime needs API 26+"},
		{android.Options{NDK: t.TempDir()}, "is not a usable Android NDK (no toolchains/llvm/prebuilt/"},
	} {
		if _, err := android.Build(ctx, dir, c.opts); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%+v: %v", c.opts, err)
		}
	}
	if _, err := android.NDKRoot(""); err == nil {
		if _, err := android.Build(ctx, dir, android.Options{ABIs: []string{"mips"}}); err == nil || !strings.Contains(err.Error(), "unknown Android ABI `mips`") {
			t.Fatal(err)
		}
		m, _ := core.ReadManifest(dir)
		native := filepath.Join(dir, codegen.JavaDir, "goanything", codegen.JavaNative(m)+".java")
		data, _ := os.ReadFile(native)
		old := strings.Replace(string(data), "static native byte[] call(byte[] request);", "", 1)
		if err := os.WriteFile(native, []byte(old), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := android.Build(ctx, dir, android.Options{}); err == nil || !strings.Contains(err.Error(), "was generated before the Android JNI path: run `go-anything refresh") {
			t.Fatal(err)
		}
	}
	m := filepath.Join(t.TempDir(), "py")
	if err := os.MkdirAll(m, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (&core.Manifest{Schema: core.ManifestSchema, Root: ".", Unit: "x.py", Language: core.LangPython, Kind: core.BridgeCShared, ModuleName: "x-go"}).Write(m); err != nil {
		t.Fatal(err)
	}
	if _, err := android.Build(ctx, m, android.Options{}); err == nil || err.Error() != "an Android build needs a JNI port module (Java or Kotlin), not Python" {
		t.Fatal(err)
	}
}

// needDevice skips without a connected device (and the SDK's d8 and android.jar the drivers are
// dexed with), and connects to it otherwise.
func needDevice(t *testing.T, moduleDir string) *android.Device {
	t.Helper()
	if _, _, err := android.SDKTools(); err != nil {
		t.Skipf("no Android SDK build-tools: %v", err)
	}
	if _, err := android.ADBPath(); err != nil {
		t.Skip(err)
	}
	if _, err := android.Select(""); err != nil {
		t.Skipf("no Android device: %v", err)
	}
	d, err := android.Connect("", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// rust-anything's on-device loop, run on a connected device or emulator: the original Java
// recorded under ART, the port built for the device's ABI and diffed under ART, every case
// matching; then a wrong port is refused there too, and a library older than the port's
// sources is refused before anything runs.
func TestAndroidDeviceRecordAndDiffJava(t *testing.T) {
	needNDK(t)
	need(t, "javac", "java")
	dir := javaAndroidModule(t)
	dev := needDevice(t, dir)
	ctx := harness.OnDevice(context.Background(), dev)
	rec, err := harness.Record(ctx, dir, harness.RecordOptions{Cases: 20})
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := core.ReadCases(dir)
	var sawChecked bool
	for _, c := range cases {
		sawChecked = sawChecked || (c.Fn == "hexByte" && c.ErrorType != nil && *c.ErrorType == "BadInputException")
	}
	if rec.Cases < 100 || !sawChecked {
		t.Fatalf("recorded %d on the device, checked exception %v", rec.Cases, sawChecked)
	}
	abi, err := dev.ABI()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := harness.Diff(ctx, dir, core.DiffOptions{}); err == nil || !strings.Contains(err.Error(), "for the device ABI "+string(abi)+"; run `go-anything build") {
		t.Fatalf("diff before the Android build: %v", err)
	}
	if _, err := android.Build(context.Background(), dir, android.Options{ABIs: []string{string(abi)}}); err != nil {
		t.Fatal(err)
	}
	// The port written against the desktop JVM differs under ART on whitespace only: ART's regex
	// `\s` (ICU) is Unicode White_Space, HotSpot's is ASCII, so `split("\\s+")` splits on a
	// no-break space, U+2028 and an ideographic space there. The port that agrees with ART
	// splits as strings.Fields does.
	expectOnlyWhitespaceDiffers(t, ctx, dir)
	data, _ := os.ReadFile(filepath.Join(dir, core.PortFile))
	desktop := "strings.FieldsFunc(javaTrim(text), javaSpace)"
	if !strings.Contains(string(data), desktop) {
		t.Fatalf("the port has no %s", desktop)
	}
	onART := strings.Replace(string(data), desktop, "strings.Fields(javaTrim(text))", 1)
	writePort(t, dir, onART)
	if _, err := android.Build(context.Background(), dir, android.Options{ABIs: []string{string(abi)}}); err != nil {
		t.Fatal(err)
	}
	d, err := harness.Diff(ctx, dir, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	expectAllMatch(t, d)
	wrong := strings.Replace(onART, `"ParseException: not a digit"`, `"IllegalStateException: not a digit"`, 1)
	writePort(t, dir, wrong)
	if _, err := harness.Diff(ctx, dir, core.DiffOptions{}); err == nil || !strings.Contains(err.Error(), "was built from other contents than the port's sources have now") {
		t.Fatalf("a stale device library: %v", err)
	}
	if _, err := android.Build(context.Background(), dir, android.Options{ABIs: []string{string(abi)}}); err != nil {
		t.Fatal(err)
	}
	d, err = harness.Diff(ctx, dir, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Failed == 0 {
		t.Fatal("the device diff passed a port that throws the wrong class")
	}
	for _, m := range d.Mismatches {
		if m.Fn != "digit" {
			t.Fatalf("refused %s", m.Fn)
		}
	}
}

// The Kotlin unit on the device: kotlinc's jar with its runtime, dexed, recorded and diffed
// under ART.
func TestAndroidDeviceRecordAndDiffKotlin(t *testing.T) {
	needNDK(t)
	needKotlin(t)
	repo := copyKotlinFixture(t)
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/main/kotlin/com/example/text/Strings.kt", Lang: core.LangKotlin, Name: "text-go"})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	writePort(t, dir, kotlinPortWith("text_go", nil))
	dev := needDevice(t, dir)
	ctx := harness.OnDevice(context.Background(), dev)
	if _, err := harness.Record(ctx, dir, harness.RecordOptions{Cases: 15}); err != nil {
		t.Fatal(err)
	}
	abi, err := dev.ABI()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := android.Build(context.Background(), dir, android.Options{ABIs: []string{string(abi)}}); err != nil {
		t.Fatal(err)
	}
	expectOnlyWhitespaceDiffers(t, ctx, dir)
	desktop := `strings.FieldsFunc(t, func(r rune) bool { return strings.ContainsRune(" \t\n\x0B\f\r", r) })`
	src := kotlinPortWith("text_go", nil)
	if !strings.Contains(src, desktop) {
		t.Fatalf("the port has no %s", desktop)
	}
	writePort(t, dir, strings.Replace(src, desktop, "strings.Fields(t)", 1))
	if _, err := android.Build(context.Background(), dir, android.Options{ABIs: []string{string(abi)}}); err != nil {
		t.Fatal(err)
	}
	d, err := harness.Diff(ctx, dir, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	expectAllMatch(t, d)
}

// expectOnlyWhitespaceDiffers: the device diff of a port written against the desktop JVM fails,
// and only on `words` and `frequencies` given a non-ASCII space (ART's Unicode `\s`).
func expectOnlyWhitespaceDiffers(t *testing.T, ctx context.Context, dir string) {
	t.Helper()
	d, err := harness.Diff(ctx, dir, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Failed == 0 || d.Passed == 0 {
		t.Fatalf("the desktop port on ART: %d passed, %d failed", d.Passed, d.Failed)
	}
	for _, m := range d.Mismatches {
		args := m.Args.String()
		ascii := true
		for _, r := range args {
			ascii = ascii && r < 0x80
		}
		if (m.Fn != "words" && m.Fn != "frequencies") || (ascii && !strings.Contains(args, `\u`)) {
			t.Fatalf("the desktop port differs on ART at %s%s", m.Fn, args)
		}
	}
}

// rust-anything's `android_profile_reports_non_jvm_language`.
func TestAndroidProfileReportsANonJVMLanguage(t *testing.T) {
	m := &core.Manifest{Schema: core.ManifestSchema, Root: ".", Unit: "src/add.ts", Language: core.LangTS, Kind: core.BridgeCShared, ModuleName: "add-go"}
	if err := harness.CheckAndroid(m); err == nil || err.Error() != "--profile android needs a JVM unit (Java or Kotlin), not TypeScript/JavaScript" {
		t.Fatal(err)
	}
	m.Language = core.LangKotlin
	if err := harness.CheckAndroid(m); err != nil {
		t.Fatal(err)
	}
}

// rust-anything's `an_android_diff_waits_for_the_recording`: a device diff reads cases.jsonl
// only once the record that holds the recording is done.
func TestAnAndroidDiffWaitsForTheRecording(t *testing.T) {
	dir := t.TempDir()
	m := &core.Manifest{Schema: core.ManifestSchema, Root: ".", Unit: "src/X.java", Language: core.LangJava, Kind: core.BridgeCShared, ModuleName: "x-go"}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	_, unlock, err := recording.LockRecording(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = harness.Diff(harness.OnDevice(context.Background(), &android.Device{Serial: "no-such-device"}), dir, core.DiffOptions{})
	}()
	waited := true
	select {
	case <-done:
		waited = false
	case <-time.After(150 * time.Millisecond):
	}
	unlock()
	<-done
	if !waited {
		t.Fatal("the diff read the recording while a record held it")
	}
}
