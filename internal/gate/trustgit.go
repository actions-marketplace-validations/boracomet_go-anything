package gate

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/app"
)

// How `gate --base` reads an earlier version of a port: git objects only (`ls-tree`, `cat-file`),
// so the working tree, the index and HEAD stay as they are.

// gitMoved are the variables that point git at another repository. A git hook sets some of them,
// and `--base` compares the repository the module is in.
var gitMoved = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX",
}

func gitCommand(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "core.fsmonitor=false"}, args...)...)
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !slices.Contains(gitMoved, name) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	// No prompt, the commit as it is and not a `git replace` of it, and no lock on the index.
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0")
	return cmd
}

func gitProblem(what string, err error, stderr []byte) error {
	if !isExit(err) {
		return fmt.Errorf("git could not be started, and --base reads the earlier version with it: %w", err)
	}
	return fmt.Errorf("git %s failed: %s", what, strings.TrimSpace(string(stderr)))
}

func gitRead(dir string, args ...string) ([]byte, error) {
	cmd := gitCommand(dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, gitProblem(args[0], err, stderr.Bytes())
	}
	return stdout.Bytes(), nil
}

func gitLine(dir string, args ...string) (string, error) {
	out, err := gitRead(dir, args...)
	return strings.TrimRight(string(out), "\r\n"), err
}

// gitTree lists the files of a commit under prefix ("" is all of them), as paths from the top of
// the repository.
func gitTree(repo, commit, prefix string) ([]string, error) {
	args := []string{"ls-tree", "-r", "-z", "--name-only", "--full-tree", commit}
	if prefix != "" {
		args = append(args, "--", prefix+"/")
	}
	out, err := gitRead(repo, args...)
	if err != nil {
		return nil, err
	}
	return splitNul(out), nil
}

func splitNul(out []byte) []string {
	var paths []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths
}

// gitBlob is what a path of a commit holds. File is false for a folder or a link that leads out of
// the commit.
type gitBlob struct {
	Data []byte
	File bool
}

// gitBlobs reads paths of a commit, links inside the commit followed. A path the commit does not
// have is not in the answer.
func gitBlobs(repo, commit string, paths []string) (map[string]gitBlob, error) {
	for _, p := range paths {
		if strings.Contains(p, "\n") {
			return nil, errors.New("a file name with a line break cannot be read from a commit")
		}
	}
	found := map[string]gitBlob{}
	if len(paths) == 0 {
		return found, nil
	}
	cmd := gitCommand(repo, "cat-file", "--batch", "--follow-symlinks")
	var request strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&request, "%s:%s\n", commit, p)
	}
	cmd.Stdin = strings.NewReader(request.String())
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, gitProblem("cat-file", err, nil)
	}
	readErr := readBatch(bufio.NewReaderSize(stdout, 1<<16), paths, found)
	_, _ = io.Copy(io.Discard, stdout)
	if err := cmd.Wait(); err != nil {
		return nil, gitProblem("cat-file", err, stderr.Bytes())
	}
	if readErr != nil {
		return nil, readErr
	}
	return found, nil
}

// readBatch reads `cat-file --batch`'s answers, one per path: a header line, and unless the object
// is missing its size in bytes and a line end.
func readBatch(r *bufio.Reader, paths []string, found map[string]gitBlob) error {
	early := errors.New("git cat-file stopped early")
	for _, path := range paths {
		header, err := r.ReadString('\n')
		if err != nil {
			return early
		}
		header = strings.TrimSuffix(header, "\n")
		if strings.HasSuffix(header, " missing") || strings.HasSuffix(header, " ambiguous") {
			continue
		}
		words := strings.Split(header, " ")
		size, err := strconv.Atoi(words[len(words)-1])
		if err != nil || size < 0 {
			return fmt.Errorf("git cat-file answered `%s`", header)
		}
		data := make([]byte, size+1)
		if _, err := io.ReadFull(r, data); err != nil {
			return early
		}
		blob := gitBlob{File: len(words) == 3 && words[1] == "blob"}
		if blob.File {
			blob.Data = data[:size]
		}
		found[path] = blob
	}
	return nil
}

var commitID = regexp.MustCompile(`^[0-9a-fA-F]{7,}$`)

// resolveBase is the commit `--base` names, or how to get it.
func resolveBase(repo, base string) (string, error) {
	commit, err := gitLine(repo, "rev-parse", "--verify", "--quiet", base+"^{commit}")
	if err == nil {
		return commit, nil
	}
	fetch := "git fetch origin " + app.ShellQuote(base) + ", then give --base FETCH_HEAD"
	if branch, ok := strings.CutPrefix(base, "origin/"); ok {
		fetch = "git fetch origin " + app.ShellQuote(branch)
	} else if commitID.MatchString(base) {
		fetch = "git fetch origin " + app.ShellQuote(base)
	}
	return "", fmt.Errorf("this clone has no commit `%s` (a CI checkout is often shallow). Fetch it: %s", base, fetch)
}

// checkBase refuses what cannot name a commit and what git would read as an option.
func checkBase(base string) error {
	if strings.TrimSpace(base) == "" || strings.HasPrefix(base, "-") {
		return fmt.Errorf("--base needs a commit, branch or tag, not `%s`", base)
	}
	return nil
}

// baseHint is what to know about the commit compared with: that it is the one checked out, or that
// the branch does not contain it, so changes made there count too.
func baseHint(repo, base, commit string) (string, error) {
	head, err := gitLine(repo, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	if head == commit {
		return "that is the commit checked out here, so only uncommitted changes were compared", nil
	}
	shallow, err := gitLine(repo, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return "", err
	}
	if shallow != "true" {
		if _, err := gitRead(repo, "merge-base", "--is-ancestor", commit, "HEAD"); err != nil {
			return fmt.Sprintf("HEAD does not contain %s, so what changed there since the branch left it counts too: merge it first, or name the commit the branch started from", base), nil
		}
	}
	return "", nil
}

// repositoryOf is the top of the repository dir is in, links resolved.
func repositoryOf(dir string) (string, error) {
	top, err := gitLine(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(filepath.FromSlash(top))
}
