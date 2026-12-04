package shadow_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/languages"
	"github.com/boracomet/go-anything/internal/shadow"
)

// The Kotlin shadow on rust-anything's Kotlin fixture: compiled in place of Strings.kt, it returns
// the original's answers and errors, counts the calls, and reports a port that answers differently.
func TestKotlinShadowComparesAndReturnsTheOriginal(t *testing.T) {
	for _, tool := range []string{"kotlinc", "java", "go"} {
		if _, err := exec.LookPath(tool); err != nil || testing.Short() {
			t.Skip("needs kotlinc, java and go")
		}
	}
	// macOS ships a `java` that only asks for a JDK to be installed.
	if err := exec.Command("java", "-version").Run(); err != nil {
		t.Skipf("java does not run: %v", err)
	}
	src := filepath.Join("..", "..", "testdata", "fixtures", "kotlin")
	repo := filepath.Join(t.TempDir(), "repo")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(repo, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(repo, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/main/kotlin/com/example/text/Strings.kt", Lang: core.LangKotlin, Name: "text-go"})
	if err != nil {
		t.Fatal(err)
	}
	dir := b.ModuleDir
	port, err := os.ReadFile(filepath.Join(src, "port.go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	// A wrong gcd: the shadow reports it and still answers with the original's.
	text := strings.NewReplacer("{{MOD}}", "text_go", "{{SLUG}}", "", "{{FREQ}}", "", "{{DIVZERO}}", "ArithmeticException",
		"{{DIV}}", "(int32(total) + int32(perPage) - 1) / int32(perPage)", "\treturn x, nil\n", "\treturn x + 1, nil\n").Replace(string(port))
	if err := os.WriteFile(filepath.Join(dir, core.PortFile), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := build.Build(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	out, err := shadow.Shadow(dir, "")
	if err != nil || !strings.HasSuffix(out.Path, "text.shadow.kt") {
		t.Fatalf("%v %+v", err, out)
	}
	main := filepath.Join(t.TempDir(), "Main.kt")
	os.WriteFile(main, []byte(`import com.example.text.*
import goanything.text_go.GAShadow

fun main() {
    println(slugify("Hello, World!", 0))
    println(Nums.gcd(12, 18))
    try { Nums.pages(1, 0) } catch (e: ArithmeticException) { println("threw " + e.message) }
    println("calls=" + GAShadow.calls + " mismatches=" + GAShadow.mismatches)
}
`), 0o644)
	jar := filepath.Join(t.TempDir(), "shadow.jar")
	runtime := filepath.Join(dir, filepath.FromSlash(codegen.KotlinRuntimePath(b.Manifest)))
	if o, err := exec.Command("kotlinc", "-nowarn", "-include-runtime", "-d", jar, out.Path, runtime, main).CombinedOutput(); err != nil {
		t.Fatalf("kotlinc: %v\n%s", err, o)
	}
	lib, _ := filepath.Abs(build.Library(dir, b.Manifest))
	cmd := exec.Command("java", "--enable-native-access=ALL-UNNAMED", "-Dgo-anything.lib.text_go="+lib, "-cp", jar, "MainKt")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	got, err := cmd.Output()
	if err != nil {
		t.Fatalf("java: %v\n%s", err, stderr.String())
	}
	want := "hello-world\n6\nthrew / by zero\ncalls=3 mismatches=1\n"
	if string(got) != want {
		t.Fatalf("got %q, want %q (stderr %s)", got, want, stderr.String())
	}
	if !strings.Contains(stderr.String(), "mismatch in gcd: expected ok 6, got ok 7") {
		t.Fatalf("stderr %q", stderr.String())
	}
}
