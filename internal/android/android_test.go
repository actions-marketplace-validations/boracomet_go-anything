package android

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func TestParsesGradleABINames(t *testing.T) {
	for _, name := range []string{"arm64-v8a", "armeabi-v7a", "x86_64", "x86"} {
		if a, err := ParseAbi(name); err != nil || string(a) != name {
			t.Fatalf("%s: %v %v", name, a, err)
		}
	}
	if _, err := ParseAbi("mips"); err == nil || err.Error() != "unknown Android ABI `mips`; use one of arm64-v8a, armeabi-v7a, x86_64, x86" {
		t.Fatal(err)
	}
	for a, want := range map[Abi][2]string{Arm64: {"arm64", ""}, Armv7: {"arm", "7"}, X86_64: {"amd64", ""}, X86: {"386", ""}} {
		if arch, arm := a.GoArch(); arch != want[0] || arm != want[1] {
			t.Fatalf("%s: %s %s", a, arch, arm)
		}
	}
}

func TestClangDriverNamesMatchTheNDK(t *testing.T) {
	if got := Arm64.ClangPrefix() + "21-clang"; got != "aarch64-linux-android21-clang" {
		t.Fatal(got)
	}
	if got := Armv7.ClangPrefix() + "21-clang"; got != "armv7a-linux-androideabi21-clang" {
		t.Fatal(got)
	}
}

func TestRejectsTooLowAnAPI(t *testing.T) {
	if err := CheckAPI(DefaultAPI); err != nil {
		t.Fatal(err)
	}
	if err := CheckAPI(21); err == nil || !strings.Contains(err.Error(), "API 26") {
		t.Fatal(err)
	}
}

func TestTheNewestCompleteNDKWins(t *testing.T) {
	dir := t.TempDir()
	for _, v := range []string{"25.1.8937393", "30.0.16248370", "99.0.0", "4.0"} {
		root := filepath.Join(dir, v)
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "source.properties"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		// 99.0.0 is an interrupted download: no clang toolchain.
		if v != "99.0.0" {
			if err := os.MkdirAll(toolchainBin(root), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := newestNDK(dir); filepath.Base(got) != "30.0.16248370" {
		t.Fatal(got)
	}
	if newestNDK(filepath.Join(dir, "none")) != "" {
		t.Fatal("an NDK in a missing folder")
	}
}

// --ndk wins, then ANDROID_NDK_HOME (even when it is not usable: the user said where it is),
// then the SDK's newest complete NDK.
func TestNDKDiscoveryOrder(t *testing.T) {
	sdk := t.TempDir()
	good := filepath.Join(sdk, "ndk", "28.0.1")
	if err := os.MkdirAll(toolchainBin(good), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(good, "source.properties"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANDROID_NDK_ROOT", "")
	os.Unsetenv("ANDROID_NDK_ROOT")
	t.Setenv("ANDROID_NDK_HOME", filepath.Join(sdk, "nowhere"))
	t.Setenv("ANDROID_HOME", sdk)
	if _, err := NDKRoot(""); err == nil || !strings.Contains(err.Error(), "is not a usable Android NDK") {
		t.Fatal(err)
	}
	if got, err := NDKRoot(good); err != nil || got != good {
		t.Fatal(got, err)
	}
	os.Unsetenv("ANDROID_NDK_HOME")
	if got, err := NDKRoot(""); err != nil || got != good {
		t.Fatal(got, err)
	}
}

func TestThe16KBCheckReadsELFLoadAlignment(t *testing.T) {
	aligned := "  LOAD 0x000000 0x00000000 0x00000000 0x1000 0x1000 R E 0x4000\n  LOAD 0x001000 0x00001000 0x00001000 0x0200 0x0200 R W 0x4000\n"
	if err := CheckAlignment(aligned); err != nil {
		t.Fatal(err)
	}
	bad := strings.ReplaceAll(aligned, "0x4000\n", "0x1000\n")
	if err := CheckAlignment(bad); err == nil || !strings.HasPrefix(err.Error(), "2 LOAD segments are not 16 KB aligned: ") {
		t.Fatal(err)
	}
	oneBad := strings.Replace(aligned, "0x4000\n", "0x1000\n", 1)
	if err := CheckAlignment(oneBad); err == nil || !strings.HasPrefix(err.Error(), "1 LOAD segment is not 16 KB aligned: ") {
		t.Fatal(err)
	}
	if CheckAlignment("no segments here") == nil {
		t.Fatal("no LOAD segments passed")
	}
}

func TestTheSymbolCheckReportsMissingEntries(t *testing.T) {
	dir := t.TempDir()
	script := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	m := &core.Manifest{Language: core.LangJava, ModuleName: "fake-go"}
	nm := script("nm", "#!/bin/sh\necho '0000 T GoAnythingCall'\necho '0000 T GoAnythingFree'\n")
	_, err := CheckSymbols(m, Arm64, nm, "libfake.so")
	if err == nil || !strings.Contains(err.Error(), "Java_goanything_NativeFakeGo_00024Jni_call") || !strings.Contains(err.Error(), "arm64-v8a") || strings.Contains(err.Error(), "GoAnythingCall") {
		t.Fatal(err)
	}
	nm = script("nm-found", "#!/bin/sh\necho '0000 T GoAnythingCall'\necho '0000 T GoAnythingFree'\necho '0000 T Java_goanything_NativeFakeGo_00024Jni_call'\n")
	if n, err := CheckSymbols(m, Arm64, nm, "libfake.so"); err != nil || n != 3 {
		t.Fatal(n, err)
	}
}
