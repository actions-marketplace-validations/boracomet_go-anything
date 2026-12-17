package harness_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/lang/java"
)

// Upstream 5.2.0..5.3.0 (#1253, #1334, #1979, #1854): the generated Java wrapper and shadow class
// compile when a source parameter has the name of one of their locals, and when a signature uses
// ArrayList, HashMap, OptionalInt or a fully written java.util.Optional.
func TestParity62JavaWrapperAndShadowCompileWithCollidingNames(t *testing.T) {
	need(t, "javac")
	if err := exec.Command("javac", "-version").Run(); err != nil {
		t.Skipf("javac does not run: %v", err)
	}
	repo := t.TempDir()
	src := `package demo;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.OptionalInt;

public final class Names {
    private Names() {}

    public static int collide(int type, int port, int result, int thrown, int t, int state, int count, int env, int e, int slot, int fx, int expected, int answer, int MODE) {
        return type + port + result + thrown + t + state + count + env + e + slot + fx + expected + answer + MODE;
    }

    public static int sum(ArrayList<Integer> xs) {
        int n = 0;
        for (int x : xs) {
            n += x;
        }
        return n;
    }

    public static HashMap<String, Integer> counts(String s) {
        HashMap<String, Integer> m = new HashMap<>();
        m.put(s, s.length());
        return m;
    }

    public static OptionalInt first(String s) {
        return s.isEmpty() ? OptionalInt.empty() : OptionalInt.of(s.charAt(0));
    }

    public static java.util.Optional<String> maybe(java.util.Optional<String> s) {
        return s;
    }
}
`
	path := filepath.Join(repo, "src", "main", "java", "demo", "Names.java")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := core.PluginFor(core.LangJava)
	if err != nil {
		t.Fatal(err)
	}
	unit := "src/main/java/demo/"
	ux, err := p.Exports(repo, unit)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ux.Exports {
		t.Logf("export %s", e.Name)
	}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: unit, Lang: core.LangJava, Name: "names-go"}, ux)
	if err != nil {
		t.Fatal(err)
	}
	m := out.Manifest
	if len(m.Exports) != 5 {
		t.Fatalf("bridged %d of 5: %+v", len(m.Exports), m.Exports)
	}
	shadow, err := codegen.JavaShadowSource(m, repo, "GO_ANYTHING_KILL", core.EnvMode)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	_ = filepath.WalkDir(out.ModuleDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".java") {
			files = append(files, p)
		}
		return nil
	})
	javac := func(what string, files ...string) {
		t.Helper()
		if b, err := exec.Command("javac", append([]string{"-d", t.TempDir()}, files...)...).CombinedOutput(); err != nil {
			t.Fatalf("javac %s: %v\n%s", what, err, b)
		}
	}
	// The wrapper replaces the original; the shadow class runs beside it.
	javac("the wrapper", files...)
	var support []string
	for _, f := range files {
		if filepath.Base(filepath.Dir(f)) == "goanything" {
			support = append(support, f)
		}
	}
	shadowDir := t.TempDir()
	shadowPath := filepath.Join(shadowDir, codegen.JavaShadowClass(strings.TrimSuffix(m.ModuleName, core.ModuleSuffix))+".java")
	if err := os.WriteFile(shadowPath, []byte(shadow), 0o644); err != nil {
		t.Fatal(err)
	}
	javac("the shadow", append(support, shadowPath, path)...)
}
