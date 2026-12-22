package recording

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// A file loaded by a path built from fixed parts is part of what was recorded: an edit there makes
// the recording stale.
func TestAFileRequiredByABuiltPathIsPartOfTheClosure(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"a.js":      "const path = require('path')\nconst b = require(path.join(__dirname, 'lib', 'b.js'))\nconst c = require('./lib/' + 'c')\nconst d = require(name)\nexports.f = b\n",
		"lib/b.js":  "module.exports = 1\n",
		"lib/c.js":  "module.exports = 1\n",
		"lib/no.js": "module.exports = 1\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := func(name string) string { return filepath.Join(root, filepath.FromSlash(name)) }
	if got, want := ImportedClosure(core.LangTS, root, []string{at("a.js")}), []string{at("a.js"), at("lib/b.js"), at("lib/c.js")}; !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}
