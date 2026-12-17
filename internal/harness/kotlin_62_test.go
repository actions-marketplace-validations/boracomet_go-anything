package harness

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func TestParity62KotlinUsesClasspathEnv(t *testing.T) {
	extra := t.TempDir()
	t.Setenv("CLASSPATH", extra)
	cmd := kotlinJava(Run{ModuleDir: t.TempDir(), Manifest: &core.Manifest{ModuleName: "demo"}}, "/tmp/driver.jar", false)
	joined := strings.Join(cmd, " ")
	abs, _ := filepath.Abs(extra)
	if !strings.Contains(joined, abs) {
		t.Fatalf("expected kotlinJava -cp to include CLASSPATH %q, got %q", abs, joined)
	}
}
