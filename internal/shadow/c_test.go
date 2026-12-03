package shadow_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/lang/c"
	"github.com/boracomet/go-anything/internal/shadow"
)

// The C shadow (rust-anything's shadow_c) with the real cc: a caller linked against the shadow,
// the original (renamed with -D) and the port gets the original's answers, and the shadow counts
// the calls where the port differs: none for a correct port, some for a wrong one.
func TestCShadowRunsBothAndCountsDifferences(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the port and C programs")
	}
	if _, err := exec.LookPath("cc"); err != nil {
		t.Skip("cc is not installed")
	}
	src := filepath.Join("..", "..", "testdata", "fixtures", "c")
	repo := filepath.Join(t.TempDir(), "repo")
	if err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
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
	}); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/buf.c", Lang: core.LangC})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	tmpl, err := os.ReadFile(filepath.Join(src, "ports", "buf.go.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	main := filepath.Join(t.TempDir(), "main.c")
	if err := os.WriteFile(main, []byte(`#include <stdio.h>
int casecmp(const char *a, const char *b);
int split(int *hi, int *lo, int v, int mode);
extern long goany_shadow_calls, goany_shadow_mismatches;
int main(void) {
	int hi = 0, lo = 0;
	int c = casecmp("Hello", "help"), s = split(&hi, &lo, -70000, 1);
	printf("%d %d %d %d %ld %ld\n", c, s, hi, lo, goany_shadow_calls, goany_shadow_mismatches);
	return 0;
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(port string) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, core.PortFile), []byte(port), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := build.Build(context.Background(), dir); err != nil {
			t.Fatal(err)
		}
		os.RemoveAll(filepath.Join(dir, "shadow"))
		sh, err := shadow.Shadow(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		work := t.TempDir()
		cc := func(args ...string) {
			t.Helper()
			if out, err := exec.Command("cc", args...).CombinedOutput(); err != nil {
				t.Fatalf("cc %v: %v\n%s", args, err, out)
			}
		}
		cc("-c", "-w", "-o", filepath.Join(work, "orig.o"), "-Dsum_update=sum_update__original", "-Dhex_encode=hex_encode__original",
			"-Dcasecmp=casecmp__original", "-Dsplit=split__original", "-iquote", filepath.Join(repo, "src"), filepath.Join(repo, "src", "buf.c"))
		cc("-c", "-w", "-DGOANY_SHADOW", "-o", filepath.Join(work, "bridge.o"), filepath.Join(dir, "build", "c_bridge.c"))
		link := []string{"-w", "-o", filepath.Join(work, "app"), main, sh.Path, filepath.Join(work, "orig.o"), filepath.Join(work, "bridge.o"), filepath.Join(dir, "build", "libbuf_go.a")}
		if runtime.GOOS == "darwin" {
			link = append(link, "-framework", "CoreFoundation", "-framework", "Security", "-lresolv")
		} else {
			link = append(link, "-lpthread", "-ldl", "-lm")
		}
		cc(link...)
		got, err := exec.Command(filepath.Join(work, "app")).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(got))
	}
	good := strings.ReplaceAll(string(tmpl), "{{NUL}}", " = 0")
	if got := run(good); got != "-4 1 -2 61072 2 0" {
		t.Errorf("correct port: %q, want the original's answers and no difference", got)
	}
	wrong := strings.Replace(good, "*hi = int64(x >> 16)", "*hi = int64(uint32(x) >> 16)", 1)
	if got := run(wrong); got != "-4 1 -2 61072 2 1" {
		t.Errorf("wrong port: %q, want the original's answers and one difference", got)
	}
}
