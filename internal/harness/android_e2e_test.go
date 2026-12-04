package harness_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/android"
	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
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
