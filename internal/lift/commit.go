package lift

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/frontdoor"
)

// CommitFile is the journal of a lift's commit (rust-anything's `rust/lift-commit.json`).
var CommitFile = core.GoDir + "/lift-commit.json"

// commitJournal is the commit of a lift that passed its checks: the checked copy and the folders
// it is copied into. It stays on disk until the lift is logged, so a lift that stops part way is
// finished by the next one instead of leaving the app lifted and a unit still bound.
type commitJournal struct {
	Stage string      `json:"stage"`
	Syncs [][2]string `json:"syncs"`
	// Removed are the files the copy removes, saved before it removes any.
	Removed []string `json:"removed"`
	// Copied: only the build is left, so a retry does not copy over what was edited since.
	Copied bool `json:"copied"`
	// Replay is the recorded cases against the checked copy.
	Replay *app.ReplayOutcome `json:"replay"`
}

func loadCommit(repo string) (*commitJournal, error) {
	path := filepath.Join(repo, filepath.FromSlash(CommitFile))
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	j := &commitJournal{}
	if err := json.Unmarshal(data, j); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	return j, nil
}

func (j *commitJournal) save(repo string) error {
	path := filepath.Join(repo, filepath.FromSlash(CommitFile))
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// apply copies the checked copy over each folder, once: the files it removes are saved first,
// and that it is done after.
func (j *commitJournal) apply(repo string) error {
	if j.Copied {
		return nil
	}
	dirs := []string{j.Stage}
	for _, s := range j.Syncs {
		dirs = append(dirs, s[0])
	}
	for _, dir := range dirs {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return fmt.Errorf("a lift stopped while it copied the lifted modules into go/, and the checked copy it copied from (%s) is gone: restore go/ from version control, delete %s, and lift again", dir, CommitFile)
		}
	}
	for _, s := range j.Syncs {
		from, to := s[0], s[1]
		_ = filepath.WalkDir(to, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(to, path)
			if _, err := os.Lstat(filepath.Join(from, rel)); errors.Is(err, fs.ErrNotExist) && !slices.Contains(j.Removed, path) {
				j.Removed = append(j.Removed, path)
			}
			return nil
		})
	}
	if err := j.save(repo); err != nil {
		return err
	}
	for _, s := range j.Syncs {
		if _, err := sync(s[0], s[1]); err != nil {
			return fmt.Errorf("copying the lifted app into %s (the checked copy is in %s): %w", s[1], s[0], err)
		}
	}
	j.Copied = true
	return j.save(repo)
}

// commit applies the journal and builds the lifted app; it gives the binary.
func commit(repo string, j *commitJournal) (string, *frontdoor.State, error) {
	if err := j.apply(repo); err != nil {
		return "", nil, err
	}
	state, err := frontdoor.LoadState(repo)
	if err != nil {
		return "", nil, err
	}
	binary, err := frontdoor.Build(repo, state)
	return binary, state, err
}

// finishCommit is for a commit that is logged: the journal goes, then the checked copy.
func finishCommit(repo string) {
	j, err := loadCommit(repo)
	if err != nil || j == nil {
		return
	}
	if err := os.Remove(filepath.Join(repo, filepath.FromSlash(CommitFile))); err != nil {
		fmt.Fprintf(os.Stderr, "warning: %s was not removed (%v): delete it, then %s\n", CommitFile, err, j.Stage)
		return
	}
	_ = os.RemoveAll(j.Stage)
}

func relativeTo(repo string, paths []string) []string {
	out := []string{}
	for _, p := range paths {
		if rel, err := filepath.Rel(repo, p); err == nil {
			p = rel
		}
		out = append(out, filepath.ToSlash(p))
	}
	return out
}

// localReplaces are the folders the replace directives of dir's go.mod point to.
func localReplaces(dir string) []string {
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return nil
	}
	var out []string
	block := false
	for _, line := range strings.Split(string(data), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		target := ""
		switch {
		case block && line == ")":
			block = false
		case block:
			target = line
		case line == "replace (":
			block = true
		case strings.HasPrefix(line, "replace "):
			target = strings.TrimPrefix(line, "replace ")
		}
		_, right, ok := strings.Cut(target, "=>")
		fields := strings.Fields(right)
		if !ok || len(fields) != 1 {
			continue // a module version, not a folder
		}
		path := fields[0]
		if strings.HasPrefix(path, "./") || strings.HasPrefix(path, "../") || filepath.IsAbs(path) {
			out = append(out, filepath.Join(dir, filepath.FromSlash(path)))
		}
	}
	return out
}

// pathDependencies are the modules under goDir the roots require from a folder, directly or
// through each other, without the roots, sorted.
func pathDependencies(roots []string, goDir string) []string {
	seen := map[string]bool{}
	for _, r := range roots {
		seen[r] = true
	}
	var found []string
	queue := append([]string{}, roots...)
	for len(queue) > 0 {
		dir := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, target := range localReplaces(dir) {
			real, err := filepath.EvalSymlinks(target)
			if err != nil {
				continue
			}
			rel, err := filepath.Rel(goDir, real)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || seen[real] {
				continue
			}
			seen[real] = true
			found = append(found, real)
			queue = append(queue, real)
		}
	}
	slices.Sort(found)
	return found
}
