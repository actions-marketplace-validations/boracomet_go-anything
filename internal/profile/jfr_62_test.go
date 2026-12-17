package profile

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// Upstream 5.2.0 (entry 24): on macOS, `jfr` comes from the JDK /usr/libexec/java_home names when it
// is not on PATH.
func TestParity62JfrFallsBackToTheJavaHomeJDK(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS only")
	}
	home, err := exec.Command("/usr/libexec/java_home").Output()
	if err != nil {
		t.Skip("no JDK registered with java_home")
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	if _, err := exec.LookPath("jfr"); err == nil {
		t.Skip("jfr is on this PATH")
	}
	got := jfrTool()
	if !strings.HasPrefix(got, strings.TrimSpace(string(home))) || !strings.HasSuffix(got, "/bin/jfr") {
		t.Errorf("jfrTool() = %q", got)
	}
}
