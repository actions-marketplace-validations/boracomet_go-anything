package lift

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// DecisionsFile is where the person names the targets the app ships for (rust-anything's
// `rust/DECISIONS.md`), as `GOOS/GOARCH` pairs.
var DecisionsFile = core.GoDir + "/DECISIONS.md"

var targetPair = regexp.MustCompile(`\b(?:aix|android|darwin|dragonfly|freebsd|illumos|ios|js|linux|netbsd|openbsd|plan9|solaris|wasip1|windows)/(?:386|amd64|arm|arm64|loong64|mips|mipsle|mips64|mips64le|ppc64|ppc64le|riscv64|s390x|wasm)\b`)

func goOutput(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TargetItems are the checklist's "target" lines: each GOOS/GOARCH pair go/DECISIONS.md names,
// built from appDir (the host's is the binary the replay ran). Go builds for any target it
// lists in `go tool dist list`, with cgo off when it is not the host.
func TargetItems(repo, appDir string) []Item {
	text, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(DecisionsFile)))
	if err != nil {
		return []Item{item("targets", Skip, "no "+DecisionsFile+": only the host target was built")}
	}
	var targets []string
	for _, t := range targetPair.FindAllString(string(text), -1) {
		if !slices.Contains(targets, t) {
			targets = append(targets, t)
		}
	}
	slices.Sort(targets)
	if len(targets) == 0 {
		return []Item{item("targets", Skip, DecisionsFile+" names no GOOS/GOARCH target: only the host target was built")}
	}
	host, _ := goOutput(appDir, nil, "env", "GOOS", "GOARCH")
	host = strings.Join(strings.Fields(host), "/")
	known, _ := goOutput(appDir, nil, "tool", "dist", "list")
	var items []Item
	for _, t := range targets {
		name := "target " + t
		switch {
		case t == host:
			items = append(items, item(name, Pass, "the host: built and tested above"))
		case !slices.Contains(strings.Fields(known), t):
			items = append(items, item(name, Skip, "not a target this Go builds for (`go tool dist list`)"))
		default:
			goos, goarch, _ := strings.Cut(t, "/")
			out, err := goOutput(appDir, []string{"GOOS=" + goos, "GOARCH=" + goarch, "CGO_ENABLED=0"}, "build", "./...")
			if err == nil {
				items = append(items, item(name, Pass, "`go build` passes (not run)"))
				continue
			}
			lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
			if len(lines) > 10 {
				lines = lines[len(lines)-10:]
			}
			detail := strings.Join(lines, "\n")
			if strings.TrimSpace(detail) == "" {
				detail = fmt.Sprint(err)
			}
			items = append(items, item(name, Fail, detail))
		}
	}
	return items
}
