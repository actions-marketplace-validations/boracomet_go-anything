package android

import (
	"strings"
	"testing"
)

// Upstream 6.0.0 (#2261): a variable that points at a folder that is not a usable NDK is named.
func TestParity62NDKRootNamesTheVariableThatPointsAtANonNDK(t *testing.T) {
	t.Setenv("ANDROID_NDK_HOME", t.TempDir())
	_, err := NDKRoot("")
	if err == nil || !strings.Contains(err.Error(), "ANDROID_NDK_HOME") || !strings.Contains(err.Error(), "unset it") {
		t.Fatalf("%v", err)
	}
}
