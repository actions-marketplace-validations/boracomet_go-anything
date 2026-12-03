package obligations

import (
	"sync"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
)

// DeclaredEntry is an entry point `analyze --whole-app` already read from a manifest.
type DeclaredEntry struct {
	Name     string
	Path     string
	Evidence string
}

// EntryGap is something a manifest declares that cannot be read: it leaves a site on each of the
// families.
type EntryGap struct {
	Families []Family
	Site     string
	Reason   string
}

// Entries is what a language's manifests declare beyond the source files: the scripts and
// command modules to read for their surface, what cannot be read, and whether a command exists.
type Entries struct {
	// Files are the files to read for their surface only, relative to the repository.
	Files []string
	Gaps  []EntryGap
	// CLI is set when a manifest or a shebang declares at least one command.
	CLI bool
}

// EntryReader reads the entry points a language's manifests declare (Python: `setup.py` scripts,
// `setup.cfg` and `pyproject.toml` entry points, files with a Python shebang). files are the
// repository's files, declared the entry points of the whole-app plan.
type EntryReader func(root string, ws *lang.Workspace, files []string, declared []DeclaredEntry) Entries

var (
	entryReadersMu sync.RWMutex
	entryReaders   = map[core.Lang]EntryReader{}
)

// RegisterEntryReader installs the manifest reader of a language; its package calls it from init.
func RegisterEntryReader(l core.Lang, r EntryReader) {
	entryReadersMu.Lock()
	defer entryReadersMu.Unlock()
	entryReaders[l] = r
}

func entriesOf(l core.Lang, root string, ws *lang.Workspace, files []string, declared []DeclaredEntry) Entries {
	entryReadersMu.RLock()
	r := entryReaders[l]
	entryReadersMu.RUnlock()
	if r == nil {
		return Entries{}
	}
	return r(root, ws, files, declared)
}
