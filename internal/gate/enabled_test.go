package gate

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
)

// `size` measures the original: the lines of the block `enable` adds to its files are not part of
// it, or a unit that is on would be allowed a bigger port than the same unit off.
func TestSourceLinesDoNotCountAnEnableBlock(t *testing.T) {
	py := "def f(x):\n    return x\n"
	blk := "# >>> go-anything: u-go is on. `go-anything disable x` removes this block.\nx = 1\ny = 2\n# <<< go-anything: u-go\n"
	if got, want := sourceLines(block.Insert(py, blk, block.Python), core.LangPython), sourceLines(py, core.LangPython); got != want {
		t.Errorf("python: %d lines with the block, %d without", got, want)
	}
	ts := "export function f(x) {\n  return x\n}\n"
	tsBlock := strings.ReplaceAll(blk, "#", "//")
	if got, want := sourceLines(block.Insert(ts, tsBlock, block.JS), core.LangTS), sourceLines(ts, core.LangTS); got != want {
		t.Errorf("ts: %d lines with the block, %d without", got, want)
	}
}
