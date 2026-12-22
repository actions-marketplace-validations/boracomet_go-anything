package builtfrom

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// run is a build of the module in dir whose compiler does compile.
func run(dir string, compile func()) error {
	return Run(context.Background(), dir, Host, nil,
		func() error { compile(); return nil },
		func() error { return nil },
		func() (map[string]string, error) { return map[string]string{"lib": "1"}, nil })
}

// Which version of a source saved during the build the library holds is not known: the build fails
// and leaves no record. go.mod and go.sum are completed by the go command itself.
func TestSourcesThatChangeWhileGoBuildsFailTheBuild(t *testing.T) {
	dir := t.TempDir()
	port := filepath.Join(dir, "port", "port.go")
	write(t, filepath.Join(dir, "go.mod"), "module x\n\ngo 1.25\n")
	write(t, port, "package port\n")
	if err := run(dir, func() { write(t, filepath.Join(dir, "go.sum"), "sum\n") }); err != nil {
		t.Fatal(err)
	}
	if why, err := Stale(dir, Host, nil, map[string]string{"lib": "1"}); err != nil || why != "" {
		t.Fatalf("after a build that completed go.sum: %q %v", why, err)
	}
	err := run(dir, func() { write(t, port, "package port\n\nvar Edited int\n") })
	if err == nil || !strings.Contains(err.Error(), "changed while go was building") || !strings.Contains(err.Error(), "go-anything build "+dir) {
		t.Fatalf("%v", err)
	}
	if why, err := Stale(dir, Host, nil, map[string]string{"lib": "1"}); err != nil || !strings.Contains(why, "no record") {
		t.Fatalf("the failed build left a record: %q %v", why, err)
	}
}

func TestSourceFilesAreWhatTheGoCommandCompiles(t *testing.T) {
	dir := t.TempDir()
	dep := filepath.Join(t.TempDir(), "dep")
	for _, f := range []string{"go.sum", "main.go", "bridge.c", "port/port.go", "port/build/x.go", "port/fast.s", "port/lib.syso"} {
		write(t, filepath.Join(dir, f), "package x\n")
	}
	for _, f := range []string{"port/port_test.go", "port/testdata/x.go", "build/lib.h", "node_modules/a/a.c", ".go-anything/x.go", "README.md"} {
		write(t, filepath.Join(dir, f), "package x\n")
	}
	write(t, filepath.Join(dir, "go.mod"), "module x\n\ngo 1.25\n\nreplace (\n\texample.com/dep => "+dep+"\n\texample.com/other => example.com/fork v1.0.0\n)\n")
	write(t, filepath.Join(dep, "go.mod"), "module example.com/dep\n")
	write(t, filepath.Join(dep, "dep.go"), "package dep\n")
	files, err := SourceFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		if rel, ok := strings.CutPrefix(f, dir+"/"); ok {
			got = append(got, rel)
		} else {
			got = append(got, "dep:"+strings.TrimPrefix(f, dep+"/"))
		}
	}
	want := map[string]bool{"go.mod": true, "go.sum": true, "main.go": true, "bridge.c": true, "port/port.go": true,
		"port/build/x.go": true, "port/fast.s": true, "port/lib.syso": true, "dep:go.mod": true, "dep:dep.go": true}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for _, f := range got {
		if !want[f] {
			t.Errorf("%s is not compiled into the library", f)
		}
	}
}

// An ABI built from the same sources stays recorded when another is built; one built from other
// sources does not.
func TestAndroidLibrariesAreRecordedByABI(t *testing.T) {
	dir := t.TempDir()
	port := filepath.Join(dir, "port", "port.go")
	write(t, port, "package port\n")
	lib := func(abi string) string { return filepath.Join(dir, "jniLibs", abi, "lib.so") }
	build := func(abi string) {
		t.Helper()
		if err := Android(context.Background(), dir, func() (map[string]string, error) {
			write(t, lib(abi), abi)
			return map[string]string{abi: lib(abi)}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	stale := func(abi string) string {
		t.Helper()
		why, err := AndroidStale(dir, abi, lib(abi))
		if err != nil {
			t.Fatal(err)
		}
		return why
	}
	build("arm64-v8a")
	build("x86_64")
	if a, b := stale("arm64-v8a"), stale("x86_64"); a != "" || b != "" {
		t.Fatalf("%q %q", a, b)
	}
	write(t, port, "package port\n\nvar Edited int\n")
	if why := stale("x86_64"); !strings.Contains(why, "other contents") {
		t.Fatal(why)
	}
	build("x86_64")
	if a, b := stale("arm64-v8a"), stale("x86_64"); a == "" || b != "" {
		t.Fatalf("%q %q", a, b)
	}
}
