package parser

import (
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

func cpuNow() time.Duration {
	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// TestCPUTimeLargestFiles reports CPU time (user+sys, all threads, GC included) per parse of the
// largest real files; CPU time is steadier than wall time on a loaded machine. Run with
// PARSER_CPUTIME=1.
func TestCPUTimeLargestFiles(t *testing.T) {
	if os.Getenv("PARSER_CPUTIME") == "" {
		t.Skip("set PARSER_CPUTIME=1")
	}
	for _, name := range []string{"eslint/lib/rules/utils/ast-utils.js", "eslint/lib/linter/code-path-analysis/code-path-state.js", "real/Fuse/dist/fuse.js", "eslint/lib/rules/indent.js"} {
		data, err := os.ReadFile("/Users/boradev/Desktop/golay/.ref/eslint-work/" + name)
		if err != nil {
			t.Skip(err)
		}
		st := "commonjs"
		if strings.HasPrefix(name, "real/Fuse") {
			st = "module"
		}
		for i := 0; i < 20; i++ {
			Parse(string(data), Options{EcmaVersion: LatestEcmaVersion, SourceType: st})
		}
		const n = 200
		c0 := cpuNow()
		for i := 0; i < n; i++ {
			Parse(string(data), Options{EcmaVersion: LatestEcmaVersion, SourceType: st})
		}
		t.Logf("%s (%d bytes): %.2f ms CPU/parse", name, len(data), float64(cpuNow()-c0)/n/1e6)
	}
}
