package shadow_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
	"github.com/boracomet/go-anything/internal/shadow"
)

// The Java shadow on the JDK demo: compiled with the original classes, it returns the original's
// answers and exceptions, counts the calls, and reports a port that answers differently.
func TestJavaShadowComparesAndReturnsTheOriginal(t *testing.T) {
	for _, tool := range []string{"javac", "java", "go"} {
		if _, err := exec.LookPath(tool); err != nil || testing.Short() {
			t.Skip("needs javac, java and go")
		}
	}
	if why := doctor.JDKTooOld("javac", "java"); why != "" {
		t.Skip(why)
	}
	src := filepath.Join("..", "..", "demo", "java-jdk")
	repo := filepath.Join(t.TempDir(), "repo")
	if err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			if d.Name() == "build" || d.Name() == ".go-anything" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(repo, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(repo, rel), data, 0o644)
	}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "go", "jdk-go")
	if _, err := build.Build(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	out, err := shadow.Shadow(dir, "")
	if err != nil || !strings.HasSuffix(out.Path, "ShadowJdk.java") {
		t.Fatalf("%v %+v", err, out)
	}
	caller := filepath.Join(repo, "Caller.java")
	if err := os.WriteFile(caller, []byte(`import goanything.ShadowJdk;
public class Caller {
    public static void main(String[] a) {
        System.out.println(ShadowJdk.toRadix(255, 16));
        System.out.println(ShadowJdk.formDecode("caf%C3%A9+x"));
        System.out.println(ShadowJdk.toRadix(255, 99));
        try {
            ShadowJdk.parseInt("zz", 10);
        } catch (NumberFormatException e) {
            System.out.println(e.getMessage());
        }
        System.out.println(ShadowJdk.CALLS + " " + ShadowJdk.MISMATCHES);
    }
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func() (string, string) {
		classes := filepath.Join(t.TempDir(), "classes")
		var sources []string
		for _, glob := range []string{"original/src/main/java/com/example/jdk/*.java", "go/jdk-go/java/goanything/*.java", "go/jdk-go/shadow/*.java", "Caller.java"} {
			m, _ := filepath.Glob(filepath.Join(repo, glob))
			sources = append(sources, m...)
		}
		if out, err := exec.Command("javac", append([]string{"-encoding", "UTF-8", "-d", classes}, sources...)...).CombinedOutput(); err != nil {
			t.Fatalf("javac: %v\n%s", err, out)
		}
		// The build also writes the cgo header, libjdk_go.h, next to the library.
		m, err := core.ReadManifest(dir)
		if err != nil {
			t.Fatal(err)
		}
		lib := build.Library(dir, m)
		cmd := exec.Command("java", "--enable-native-access=ALL-UNNAMED", "-Dgo-anything.lib.jdk_go="+lib, "-cp", classes, "Caller")
		var stderr strings.Builder
		cmd.Stderr = &stderr
		stdout, err := cmd.Output()
		if err != nil {
			t.Fatalf("java: %v\n%s", err, stderr.String())
		}
		return string(stdout), stderr.String()
	}
	want := "ff\ncafé x\n255\nFor input string: \"zz\"\n4 "
	if got, errs := run(); got != want+"0\n" || errs != "" {
		t.Fatalf("%q\n%s", got, errs)
	}
	port := filepath.Join(dir, "port", "port.go")
	data, _ := os.ReadFile(port)
	wrong := strings.Replace(string(data), "\t\tradix = 10\n", "\t\tradix = 16\n", 1)
	if wrong == string(data) {
		t.Fatal("the port has no radix = 10")
	}
	if err := os.WriteFile(port, []byte(wrong), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := build.Build(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	got, errs := run()
	if got != want+"1\n" || !strings.Contains(errs, `[go-anything] mismatch in toRadix: expected "255", got "ff"`) {
		t.Fatalf("%q\n%s", got, errs)
	}
}
