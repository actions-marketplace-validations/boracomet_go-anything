package lift

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// HiddenSuffix marks a top-level file or folder of the repository a lift moved away.
const HiddenSuffix = ".go-anything-hidden"

// RefuseLeftover fails when a top-level file or folder of the repository is still moved away by
// a lift that was stopped, or by one that is replaying now.
func RefuseLeftover(repo string) error {
	entries, err := os.ReadDir(repo)
	if err != nil {
		return fmt.Errorf("reading %s: %w", repo, err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), HiddenSuffix) {
			hidden := filepath.Join(repo, e.Name())
			return fmt.Errorf("%s is left over from an earlier lift that was stopped, or another lift is replaying now: once no lift runs, move it back to %s first",
				hidden, strings.TrimSuffix(hidden, HiddenSuffix))
		}
	}
	return nil
}

// Hidden is the original's files moved out of the way while the lifted binary is replayed; Restore
// puts them back (call it deferred: a failed lift, a panic and a finished lift alike).
type Hidden struct {
	root  string
	moved [][2]string
}

// Hide moves away what the recorded command runs: each word that names a file or folder of the
// repository (outside go/), as the top-level folder or file that holds it.
func Hide(repo string, run []string) (*Hidden, error) {
	if real, err := filepath.EvalSymlinks(repo); err == nil {
		repo = real
	}
	var tops []string
	for _, w := range run {
		if strings.HasPrefix(w, "-") {
			continue
		}
		path, err := filepath.EvalSymlinks(filepath.Join(repo, w))
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(repo, path)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		first := strings.Split(rel, string(filepath.Separator))[0]
		if first == core.GoDir || first == ".git" || strings.HasSuffix(first, HiddenSuffix) {
			continue
		}
		if top := filepath.Join(repo, first); !slices.Contains(tops, top) {
			tops = append(tops, top)
		}
	}
	if err := RefuseLeftover(repo); err != nil {
		return nil, err
	}
	h := &Hidden{root: repo}
	for _, top := range tops {
		target := top + HiddenSuffix
		if err := os.Rename(top, target); err != nil {
			h.Restore()
			return nil, fmt.Errorf("hiding %s to replay without the original: %w", top, err)
		}
		h.moved = append(h.moved, [2]string{top, target})
	}
	return h, nil
}

// Names are the hidden paths, relative to the repository.
func (h *Hidden) Names() []string {
	var out []string
	for _, m := range h.moved {
		rel, err := filepath.Rel(h.root, m[0])
		if err != nil {
			rel = m[0]
		}
		out = append(out, rel)
	}
	return out
}

// Restore moves everything back, last first, and says on standard error what it could not.
func (h *Hidden) Restore() {
	for i := len(h.moved) - 1; i >= 0; i-- {
		from, to := h.moved[i][0], h.moved[i][1]
		if err := os.Rename(to, from); err != nil {
			fmt.Fprintf(os.Stderr, "could not move %s back to %s: %v; move it back by hand\n", to, from, err)
		}
	}
	h.moved = nil
}
