package loop

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// retryKey identifies a failed comparison for `--stop-on-repeat` (rust-anything's `retry_key`):
// the port's source, the built library, the recording and every mismatch. Only a complete,
// ordinary failure has one, so a changing report, a missing library, a wasm build, a custom
// batch index or a case accepted through known-diffs.jsonl can never establish a repeat and is
// left to the turn limit. A passing run has no key: a pass is never reused.
func retryKey(moduleDir string, m *core.Manifest, d *harness.Outcome) string {
	if d.Failed == 0 || d.Accepted != 0 || len(d.Missing) > 0 || d.Failed != len(d.Mismatches) ||
		len(d.Batches) > 0 || len(m.Batches) > 0 || m.Kind == core.BridgeWasm {
		return ""
	}
	h := sha256.New()
	add := func(label string, data []byte) {
		h.Write([]byte(label))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	library, err := os.ReadFile(build.Library(moduleDir, m))
	if err != nil {
		return ""
	}
	add("library", library)
	if cases, err := os.ReadFile(filepath.Join(moduleDir, core.CasesFile)); err == nil {
		add("cases", cases)
	}
	var files []string
	err = filepath.WalkDir(filepath.Join(moduleDir, filepath.Dir(core.PortFile)), func(p string, e fs.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		return ""
	}
	sort.Strings(files)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return ""
		}
		rel, _ := filepath.Rel(moduleDir, f)
		add("port:"+rel, data)
	}
	for _, s := range d.Mismatches {
		add("mismatch", []byte(s.Value().String()))
	}
	return hex.EncodeToString(h.Sum(nil))
}
