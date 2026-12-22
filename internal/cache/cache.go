// Package cache is `clean`: it removes what a port module builds and what the tool keeps for it,
// and can remove the Go build cache too.
//
// rust-anything's `cache.rs` exists because cargo needs one shared target folder, or every port
// recompiles napi-rs and PyO3, and it guards the library names inside it (`owners.json`) so two
// crates cannot overwrite each other's artifact. Go has no such problem: every module on the
// machine already shares one build cache (GOCACHE), keyed by content, and a port's shared library
// is written into the port module's own `build/` folder. So there is no shared folder to own, no
// `owners.json`, and no lock; what is left is cleaning up. See DECISIONS.md.
package cache

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/portmap"
	"github.com/boracomet/go-anything/internal/recording"
)

// stateDir is the port module's scratch folder. `gate` keeps two files of it that must survive a
// clean: tests.json is the baseline that stops a port from passing by deleting tests or shrinking
// the recording, and last-gate.json is the last verdict `map` reads. The recording itself is in there
// when a `gate` was killed while its canary replay ran (recording.SwapDir). Everything else in it
// (left-out.json, bench.json, last-diff.json, leftovers of a killed run) is made again by the
// command that wrote it.
const stateDir = ".go-anything"

var keepInState = map[string]bool{"tests.json": true, "last-gate.json": true, path.Base(recording.SwapDir): true}

// Item is one folder `clean` removes (or would remove).
type Item struct {
	Path string `json:"path"`
	// What is `build` (the shared library), `node_modules` (koffi for a TS/JS wrapper), `state`
	// (a file of .go-anything/) or `go-cache` (GOCACHE).
	What  string `json:"what"`
	Bytes int64  `json:"bytes"`
}

// Cleaned is what `clean` did.
type Cleaned struct {
	// Modules counts the port modules looked at.
	Modules int    `json:"modules"`
	Items   []Item `json:"items"`
	Bytes   int64  `json:"bytes"`
	// Removed is false for a dry run, and for nothing found.
	Removed bool `json:"removed"`
	DryRun  bool `json:"dry_run"`
	// GoCache is GOCACHE, shared by every Go project on the machine: only listed in Items (and
	// removed) with Options.Cache and Options.Force.
	GoCache *Item `json:"go_cache,omitempty"`
	// GoCacheKept says why GOCACHE was left alone, when it was asked for.
	GoCacheKept string `json:"go_cache_kept,omitempty"`
}

// Options are `clean`'s flags.
type Options struct {
	// Path is a repository or a port module; the current folder when empty.
	Path   string
	DryRun bool
	// Cache also removes the Go build cache (`go clean -cache`), which every Go project on the
	// machine shares: it needs Force, as the reference's CARGO_TARGET_DIR does.
	Cache bool
	Force bool
}

// Clean removes the build output, the node_modules and the scratch state of the port modules at
// Path. With DryRun it only measures.
func Clean(opts Options) (*Cleaned, error) {
	path := opts.Path
	if path == "" {
		path = "."
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cleaning %s: %w", path, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is a file; `clean` takes a repository or a port module folder", path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	out := &Cleaned{Items: []Item{}, DryRun: opts.DryRun}
	for _, dir := range portmap.Modules(abs) {
		out.Modules++
		out.Items = append(out.Items, items(dir)...)
	}
	for _, it := range out.Items {
		out.Bytes += it.Bytes
	}
	if opts.Cache {
		if err := goCache(out, opts); err != nil {
			return nil, err
		}
	}
	if opts.DryRun {
		return out, nil
	}
	for _, it := range out.Items {
		if it.What == "go-cache" {
			continue // removed by `go clean -cache` below, never by deleting the folder
		}
		if err := remove(it.Path); err != nil {
			return out, fmt.Errorf("removing %s: %w", it.Path, err)
		}
		out.Removed = true
	}
	if out.GoCache != nil && opts.Force {
		cmd := exec.Command("go", "clean", "-cache")
		if output, err := cmd.CombinedOutput(); err != nil {
			return out, fmt.Errorf("go clean -cache: %v\n%s", err, strings.TrimSpace(string(output)))
		}
		out.Removed = true
	}
	return out, nil
}

// items are what one port module's clean removes.
func items(dir string) []Item {
	var out []Item
	add := func(rel, what string) {
		p := filepath.Join(dir, rel)
		if _, err := os.Lstat(p); err == nil {
			out = append(out, Item{Path: p, What: what, Bytes: size(p)})
		}
	}
	add("build", "build")
	add("node_modules", "node_modules")
	entries, _ := os.ReadDir(filepath.Join(dir, stateDir))
	for _, e := range entries {
		if !keepInState[e.Name()] {
			add(filepath.Join(stateDir, e.Name()), "state")
		}
	}
	// A leftover temporary file of an interrupted `record` or `fuzz --keep`.
	tmps, _ := filepath.Glob(filepath.Join(dir, "*.tmp"))
	for _, t := range tmps {
		if strings.HasPrefix(filepath.Base(t), core.CasesFile) || strings.HasPrefix(filepath.Base(t), "."+core.RecordedFromFile) {
			add(filepath.Base(t), "state")
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func goCache(out *Cleaned, opts Options) error {
	data, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		return fmt.Errorf("go env GOCACHE: %w", err)
	}
	dir := strings.TrimSpace(string(data))
	if dir == "" || dir == "off" {
		out.GoCacheKept = "GOCACHE is off: nothing to remove"
		return nil
	}
	if _, err := os.Stat(dir); err != nil {
		out.GoCacheKept = dir + " does not exist: nothing to remove"
		return nil
	}
	it := Item{Path: dir, What: "go-cache", Bytes: size(dir)}
	out.GoCache = &it
	if !opts.Force {
		out.GoCacheKept = fmt.Sprintf("%s (%s) is the Go build cache, which every Go project on this machine shares; pass --force to remove it", dir, Human(it.Bytes))
		out.GoCache = nil
		return nil
	}
	out.Items = append(out.Items, it)
	out.Bytes += it.Bytes
	return nil
}

// remove deletes a file or folder; a symbolic link is removed as a link, never followed.
func remove(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.IsDir() {
		return os.RemoveAll(path)
	}
	return os.Remove(path)
}

func size(path string) int64 {
	info, err := os.Lstat(path)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		return info.Size()
	}
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, err := d.Info(); err == nil && !d.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// Human writes a size in B, KB, MB or GB. One decimal of the unit below reads `1024.0` from
// `1023.95` up, so a value that rounds to it belongs in the next unit: Human(1_048_575) is
// `1.0 MB`, not `1024.0 KB`.
func Human(bytes int64) string {
	units := []string{"B", "KB", "MB", "GB"}
	value := float64(bytes)
	unit := 0
	for (unit == 0 && value >= 1023.5) || (unit > 0 && value >= 1023.95) {
		if unit == len(units)-1 {
			break
		}
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d B", bytes)
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

// Text is what `clean` prints without --json.
func (c *Cleaned) Text() string {
	var b strings.Builder
	verb := "Removed"
	if c.DryRun {
		verb = "would remove"
	}
	if len(c.Items) == 0 {
		fmt.Fprintf(&b, "nothing to remove in %s\n", plural(c.Modules, "port module"))
	}
	for _, it := range c.Items {
		fmt.Fprintf(&b, "%s %s (%s, %s)\n", verb, it.Path, it.What, Human(it.Bytes))
	}
	if len(c.Items) > 0 {
		fmt.Fprintf(&b, "%s: %s in %s; the next `build` makes them again\n", strings.ToUpper(verb[:1])+verb[1:], Human(c.Bytes), plural(c.Modules, "port module"))
	}
	if c.GoCacheKept != "" {
		fmt.Fprintf(&b, "%s\n", c.GoCacheKept)
	}
	return b.String()
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
