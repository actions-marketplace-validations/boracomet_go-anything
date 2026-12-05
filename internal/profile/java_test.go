package profile

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
)

func TestJavaDeclarations(t *testing.T) {
	src := "class S {\n    static String slugify(String s) {\n        return s;\n    }\n    static int use() { return slugify(\"a\").length(); }\n}\n"
	if got := javaDeclaration(src, "slugify", 4); got != 2 {
		t.Errorf("%d", got)
	}
	if got := javaDeclaration(src, "slugify", 1); got != 0 {
		t.Errorf("%d", got)
	}
}

// A Java workload under Flight Recorder: the method it spends its time in is the hot one, with
// its file and declaration line.
func TestJavaWorkloadIsSampled(t *testing.T) {
	for _, tool := range []string{"javac", "java", "jfr"} {
		if _, err := exec.LookPath(tool); err != nil || testing.Short() {
			t.Skip("needs a JDK")
		}
	}
	// macOS ships a `javac` that only asks for a JDK to be installed.
	if why := doctor.JDKTooOld("javac", "java"); why != "" {
		t.Skip(why)
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "src", "work"), 0o755)
	os.WriteFile(filepath.Join(root, "src", "work", "Work.java"), []byte("package work;\n\npublic final class Work {\n    public static long busy(long n) {\n        long s = 0;\n        for (long i = 0; i < n; i++) {\n            s += (i * i) % 7;\n        }\n        return s;\n    }\n\n    public static void main(String[] args) {\n        long t = 0;\n        for (int k = 0; k < 400; k++) {\n            t += busy(3_000_000L + k);\n        }\n        System.out.println(t);\n    }\n}\n"), 0o644)
	if out, err := exec.Command("javac", "-d", filepath.Join(root, "classes"), filepath.Join(root, "src", "work", "Work.java")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	r, err := Profile(context.Background(), root, []string{"java", "-cp", "classes", "work.Work"}, core.LangJava)
	if err != nil {
		t.Fatal(err)
	}
	// main calls busy, so their totals are within a sample of each other and either can sort
	// first; the work itself is busy's own time.
	var top *Hot
	for i := range r.Hot {
		if top == nil || r.Hot[i].SelfMs > top.SelfMs {
			top = &r.Hot[i]
		}
	}
	if top == nil || top.Name != "busy" || top.File != "src/work/Work.java" || top.Line != 4 {
		t.Fatalf("%+v", r.Hot)
	}
}
