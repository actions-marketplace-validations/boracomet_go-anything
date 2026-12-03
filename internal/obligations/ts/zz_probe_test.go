package ts

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/syntax"
)

func TestZZProbe(t *testing.T) {
	data, _ := os.ReadFile("/private/tmp/claude-501/-Users-boradev-Desktop-golay--claude-worktrees-m2-gate-second-pass-3d1ed2/1b8cf497-59fb-4b3d-a208-4d0a8e3bc4ee/scratchpad/probe.txt")
	for _, src := range strings.Split(string(data), "\n----\n") {
		tree, err := syntax.Parse(syntax.TypeScript, []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("SRC: %s\n%s\n\n", src, tree.Root().ToSexp())
		tree.Close()
	}
}
