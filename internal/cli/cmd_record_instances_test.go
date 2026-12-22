package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRecordWarnsAboutReturnedInstances(t *testing.T) {
	needTools(t, "python3")
	root := project(t, map[string]string{
		"pyproject.toml": pyproject,
		"m.py":           "from collections import namedtuple\n\nPair = namedtuple('Pair', 'a')\n\n\ndef pair(x: bool) -> Pair:\n    return Pair(x)\n\n\ndef flip(x: bool) -> bool:\n    return not x\n",
	})
	dir := filepath.Join(root, "port")
	mustRun(t, "bridge", root, "m.py", "--out", dir)
	printed := mustRun(t, "record", dir, "--count", "2")
	for _, want := range []string{"Warning: `gate` and `enable` refuse", "`pair` returned an instance of `Pair`", "`--force --keep pair`"} {
		if !strings.Contains(printed, want) {
			t.Errorf("record does not say %q:\n%s", want, printed)
		}
	}
	mustRun(t, "bridge", root, "m.py", "--out", dir, "--force", "--keep", "pair")
	if printed = mustRun(t, "record", dir, "--count", "2"); strings.Contains(printed, "instance") {
		t.Errorf("a kept function is still named:\n%s", printed)
	}
}
