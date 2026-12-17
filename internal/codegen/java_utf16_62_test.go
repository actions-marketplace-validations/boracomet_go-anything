package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Upstream 5.2.0 (#1291): a Java string with a lone UTF-16 surrogate is written as
// {"$utf16": [code units]}, a pair stays text, a map key keeps text with U+FFFD for the lone half,
// and the reader takes the marker back as a String.
func TestParity62JavaLoneSurrogateIsAUtf16Marker(t *testing.T) {
	for _, tool := range []string{"javac", "java"} {
		if _, err := exec.LookPath(tool); err != nil || testing.Short() {
			t.Skip("needs a JDK")
		}
	}
	if err := exec.Command("javac", "-version").Run(); err != nil {
		t.Skipf("javac does not run: %v", err)
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "goanything"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "goanything", "GoAnythingJson.java"), []byte(javaJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	check := `import goanything.GoAnythingJson;
import java.util.*;

public class CheckUtf16 {
    static void eq(String got, String want) {
        if (!got.equals(want)) {
            throw new AssertionError(got + " != " + want);
        }
    }

    public static void main(String[] args) {
        eq(GoAnythingJson.write("\ud83d"), "{\"$utf16\":[55357]}");
        eq(GoAnythingJson.write("a\ude00b"), "{\"$utf16\":[97,56832,98]}");
        eq(GoAnythingJson.write(Arrays.asList("x", "\ud83d")), "[\"x\",{\"$utf16\":[55357]}]");
        eq(GoAnythingJson.write('\ud83d'), "{\"$utf16\":[55357]}");
        eq(GoAnythingJson.write("😀"), "\"\\ud83d\\ude00\"");
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("k\ud83d", 1);
        eq(GoAnythingJson.write(m), "{\"k\\ufffd\":1}");
        Object back = GoAnythingJson.convert(GoAnythingJson.parse("{\"$utf16\":[55357]}"), String.class);
        eq(String.valueOf((int) ((String) back).charAt(0)), "55357");
        System.out.println("ok");
    }
}
`
	if err := os.WriteFile(filepath.Join(root, "CheckUtf16.java"), []byte(check), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("javac", "-d", filepath.Join(root, "classes"), filepath.Join(root, "goanything", "GoAnythingJson.java"), filepath.Join(root, "CheckUtf16.java")).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	if out, err := exec.Command("java", "-cp", filepath.Join(root, "classes"), "CheckUtf16").CombinedOutput(); err != nil || string(out) != "ok\n" {
		t.Fatalf("java: %v\n%s", err, out)
	}
}
