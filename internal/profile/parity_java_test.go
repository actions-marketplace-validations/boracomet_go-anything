package profile

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
)

// Ports of the Java tests of rust-anything's tests/profile.rs: a workload that starts another
// JVM. The child inherits JAVA_TOOL_OPTIONS, so the recording must neither print into the child's
// stdout nor lose the child's samples.

const pjHot = `package demo;

public class Hot {
    public static int lev(String a, String b) {
        int[] dp = new int[b.length() + 1];
        for (int j = 0; j <= b.length(); j++) dp[j] = j;
        for (int i = 1; i <= a.length(); i++) {
            int prev = dp[0];
            dp[0] = i;
            for (int j = 1; j <= b.length(); j++) {
                int cur = dp[j];
                dp[j] = a.charAt(i - 1) == b.charAt(j - 1)
                    ? prev
                    : 1 + Math.min(prev, Math.min(dp[j], dp[j - 1]));
                prev = cur;
            }
        }
        return dp[b.length()];
    }

    public static void spin() {
        long total = 0;
        long end = System.nanoTime() + 2_000_000_000L;
        while (System.nanoTime() < end) {
            for (int i = 0; i < 1000; i++) total += lev("kitten", "sitting");
        }
        if (total <= 0) throw new IllegalStateException("no work");
    }
}
`

func pjWorkload(t *testing.T, main string) string {
	t.Helper()
	for _, tool := range []string{"javac", "java", "jfr"} {
		if _, err := exec.LookPath(tool); err != nil || testing.Short() {
			t.Skip("needs a JDK")
		}
	}
	if why := doctor.JDKTooOld("javac", "java"); why != "" {
		t.Skip(why)
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "demo"), 0o755)
	os.WriteFile(filepath.Join(root, "demo", "Hot.java"), []byte(pjHot), 0o644)
	os.WriteFile(filepath.Join(root, "demo", "Main.java"), []byte(main), 0o644)
	javac := exec.Command("javac", "-d", "out", "demo/Hot.java", "demo/Main.java")
	javac.Dir = root
	if out, err := javac.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	return root
}

func pjWantHotWork(t *testing.T, root string) {
	t.Helper()
	r, err := Profile(context.Background(), root, []string{"java", "-cp", "out", "demo.Main"}, core.LangJava)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range r.Hot {
		if (h.Name == "lev" || h.Name == "spin") && strings.HasSuffix(h.File, "Hot.java") {
			return
		}
	}
	t.Fatalf("expected `lev` or `spin` in Hot.java, got %+v", r.Hot)
}

func TestParityProfileJavaWorkloadWhoseChildJVMPrintsToAPipe(t *testing.T) {
	pjWantHotWork(t, pjWorkload(t, `package demo;

import java.nio.charset.StandardCharsets;

public class Main {
    public static void main(String[] args) throws Exception {
        if (args.length > 0) {
            System.out.println("probe ok");
            return;
        }
        String java = ProcessHandle.current().info().command().orElse("java");
        Process probe = new ProcessBuilder(
                java, "-cp", System.getProperty("java.class.path"), "demo.Main", "probe")
            .redirectError(ProcessBuilder.Redirect.DISCARD)
            .start();
        String out = new String(probe.getInputStream().readAllBytes(), StandardCharsets.UTF_8);
        if (probe.waitFor() != 0 || !out.strip().equals("probe ok")) {
            System.err.println("unexpected probe output: " + out);
            System.exit(3);
        }
        Hot.spin();
    }
}
`))
}

func TestParityProfileJavaKeepsTheSamplesOfAChildJVM(t *testing.T) {
	pjWantHotWork(t, pjWorkload(t, `package demo;

public class Main {
    public static void main(String[] args) throws Exception {
        if (args.length > 0) {
            Hot.spin();
            return;
        }
        String java = ProcessHandle.current().info().command().orElse("java");
        Process child = new ProcessBuilder(
                java, "-cp", System.getProperty("java.class.path"), "demo.Main", "work")
            .redirectOutput(ProcessBuilder.Redirect.DISCARD)
            .redirectError(ProcessBuilder.Redirect.DISCARD)
            .start();
        if (child.waitFor() != 0) {
            System.exit(3);
        }
    }
}
`))
}
