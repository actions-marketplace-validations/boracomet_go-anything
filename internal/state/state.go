// Package state is what the command line last found for a port module, kept where any tool can
// read it (rust-anything's `state.rs`).
//
// A command saves its last result under `<module>/.go-anything/` (`go` writes last-go.json),
// stamped with the time and the port version it ran on. The port version is a hash of what
// decides the port's behavior: `port/`, `go.mod`, `cases.jsonl`, `known-diffs.jsonl` and
// `go-anything.json`. A saved result whose `port` differs from PortVersion now was made on
// another version of the port.
package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
)

// Where the results are saved, relative to the port module.
const (
	LastGate   = ".go-anything/last-gate.json"
	LastDiff   = ".go-anything/last-diff.json"
	LastGo     = ".go-anything/last-go.json"
	LastMutate = ".go-anything/last-mutate.json"
)

// Schema is the version of the JSON a command prints: `go-anything/<command>@1`. It goes up
// only when a field is removed or changes meaning; new fields keep it.
func Schema(command string) string { return core.Name + "/" + command + "@1" }

// inputs are the files of the port module, besides `port/`, that decide its behavior.
var inputs = []string{"go.mod", core.CasesFile, core.KnownDiffsFile, core.ManifestFile}

// filesUnder lists the files under dir, symbolic links followed (the compiler reads what they
// point at), each folder once. A linked folder, and a folder already read through a link, is
// listed too, so its name counts when its files are not read under it. It says whether dir was
// read.
func filesUnder(dir string, seen map[string]bool, out *[]string) bool {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || seen[real] {
		return false
	}
	seen[real] = true
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		switch {
		case info.IsDir():
			linked := e.Type()&os.ModeSymlink != 0
			if !filesUnder(path, seen, out) || linked {
				*out = append(*out, path)
			}
		case info.Mode().IsRegular():
			*out = append(*out, path)
		}
	}
	return true
}

// PortVersion is 16 hex digits of a SHA-256 over the port's inputs, their paths relative to the
// module included, so a renamed file is another version.
func PortVersion(moduleDir string) string {
	var files []string
	filesUnder(filepath.Join(moduleDir, core.PortDir), map[string]bool{}, &files)
	for _, f := range inputs {
		p := filepath.Join(moduleDir, f)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			files = append(files, p)
		}
	}
	h := sha256.New()
	for _, f := range files {
		rel, err := filepath.Rel(moduleDir, f)
		if err != nil {
			rel = f
		}
		h.Write([]byte(filepath.ToSlash(rel)))
		h.Write([]byte{0})
		data, _ := os.ReadFile(f)
		h.Write(data)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// Now is the time in UTC to the second: `2026-11-28T10:15:03Z`.
func Now() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

// Stamp is the time, schema and port version every saved and printed result carries.
type Stamp struct {
	Schema string `json:"schema"`
	// At is when the command ran, UTC.
	At string `json:"at"`
	// Port is the PortVersion of the module it ran on.
	Port string `json:"port"`
}

// NewStamp stamps a run of command on the module as it is now.
func NewStamp(moduleDir, command string) Stamp { return StampOf(PortVersion(moduleDir), command) }

// StampOf is a stamp for a run that read the port at version port: taken before the run, so an
// edit made while it ran does not pass for the code it checked.
func StampOf(port, command string) Stamp {
	return Stamp{Schema: Schema(command), At: Now(), Port: port}
}

// Save writes value to moduleDir/rel. The result was already printed, so a file that cannot be
// written is a warning on stderr, not an error.
func Save(moduleDir, rel string, value any) {
	path := filepath.Join(moduleDir, filepath.FromSlash(rel))
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	var data []byte
	if err == nil {
		data, err = json.MarshalIndent(value, "", "  ")
	}
	if err == nil {
		err = os.WriteFile(path, append(data, '\n'), 0o644)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: %s was not written: %v\n", path, err)
	}
}

// Load reads moduleDir/rel into value, and says whether it could.
func Load(moduleDir, rel string, value any) bool {
	data, err := os.ReadFile(filepath.Join(moduleDir, filepath.FromSlash(rel)))
	return err == nil && json.Unmarshal(data, value) == nil
}

// RelativeToRepo is text with the repository's absolute path taken out, so
// `built /home/me/app/go/x-go/build/libx.so` reads `built go/x-go/build/libx.so`.
func RelativeToRepo(text, repo string) string {
	var roots []string
	candidates := []string{repo}
	if real, err := filepath.EvalSymlinks(repo); err == nil {
		candidates = append(candidates, real)
	}
	for _, root := range candidates {
		root = strings.TrimRight(root, `/\`)
		if short, ok := strings.CutPrefix(root, "/private"); ok {
			roots = append(roots, short)
		} else if strings.HasPrefix(root, "/var/") || strings.HasPrefix(root, "/tmp/") {
			roots = append(roots, "/private"+root)
		}
		roots = append(roots, root)
	}
	sort.SliceStable(roots, func(i, j int) bool { return len(roots[i]) > len(roots[j]) })
	for _, root := range roots {
		if len(root) > 1 {
			text = strings.ReplaceAll(text, root+"/", "")
			text = strings.ReplaceAll(text, root+`\`, "")
		}
	}
	return text
}
