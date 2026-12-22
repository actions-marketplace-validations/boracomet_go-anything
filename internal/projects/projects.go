// Package projects lists the projects in the folders given and how many of their units can be
// ported. It reads only: no project code runs and nothing is written. It is the counterpart of
// rust-anything's `projects.rs`, without the measured answers of `worth-it`, which go-anything
// does not have.
package projects

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/portmap"
	"github.com/boracomet/go-anything/internal/profile"
	"github.com/boracomet/go-anything/internal/walk"
)

// Schema is the version of the JSON output. Bump on any breaking change to its shape.
const Schema = "go-anything/projects@1"

// DefaultDepth is how many levels below the folders given are looked in.
const DefaultDepth = 3

// limits keep a home folder, or a disk, from being read whole. What one of them leaves out is
// named in List.Skipped.
type limits struct {
	folders  int // folders looked in for a project
	projects int // projects analyzed
	files    int // files of one project
}

var standard = limits{folders: 20_000, projects: 200, files: 20_000}

// Options says where to look.
type Options struct {
	Folders []string
	// Depth is how many levels below each folder are looked in; 0 looks at the folders alone.
	Depth int
}

// List is the answer.
type List struct {
	Schema string `json:"schema"`
	At     string `json:"at"`
	// Complete is false when a limit left folders or projects out; Skipped names which.
	Complete bool      `json:"complete"`
	Projects []Project `json:"projects"`
	Skipped  []Skipped `json:"skipped"`
}

// Skipped is a folder that was not looked in or not analyzed, and why.
type Skipped struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// Units counts a project's units by the status `analyze` gives them, demos included and installed
// code left out.
type Units struct {
	Ready   int `json:"ready"`
	Caution int `json:"caution"`
	Blocked int `json:"blocked"`
	Keep    int `json:"keep"`
}

// Project is one row.
type Project struct {
	Root     string    `json:"root"`
	Name     string    `json:"name"`
	Language core.Lang `json:"language"`
	// Commit is the HEAD commit, null outside a git repository.
	Commit *string `json:"commit"`
	Git    bool    `json:"git"`
	Units  Units   `json:"units"`
	// StartHere are the best first ports of `analyze` that have no port module yet, best first.
	StartHere []string `json:"start_here"`
	// Ported counts the units that have a port module.
	Ported int `json:"ported"`
	// Commands were found in the project's files and look like a workload. None was run.
	Commands []Suggestion `json:"commands"`
	Next     string       `json:"next"`
}

// Portable is whether any unit can be ported.
func (p *Project) Portable() bool { return p.Units.Ready+p.Units.Caution > 0 }

// Find lists the projects below the folders of opts.
func Find(opts Options) (*List, error) { return find(opts, standard) }

func find(opts Options, max limits) (*List, error) {
	if len(opts.Folders) == 0 {
		return nil, fmt.Errorf("give at least one folder to look in, e.g. `%s projects ~/work`", core.Name)
	}
	if opts.Depth < 0 {
		return nil, fmt.Errorf("`--depth` must be 0 or more, not %d", opts.Depth)
	}
	s := &search{max: max, complete: true, seen: map[string]int{}, roots: map[string]bool{}, skipped: map[string]string{}}
	s.home, _ = os.UserHomeDir()
	if real, err := filepath.EvalSymlinks(s.home); err == nil {
		s.home = real
	}
	for _, folder := range opts.Folders {
		top, err := walk.ResolveRoot(folder)
		if err != nil {
			s.skip(folder, err.Error())
			continue
		}
		if info, err := os.Stat(top); err != nil || !info.IsDir() {
			s.skip(folder, "a file; `projects` takes folders")
			continue
		}
		s.look(top, opts.Depth)
	}
	list := &List{Schema: Schema, At: audit.UTC(audit.Clock()), Projects: []Project{}, Skipped: []Skipped{}}
	for i, root := range s.found {
		if i == max.projects {
			s.cut(root, fmt.Sprintf("not analyzed, like %s found after it: the limit is %d projects. Give a folder with fewer",
				counted(len(s.found)-i-1, "project"), max.projects))
			break
		}
		p, err := inspect(root, max.files)
		if err != nil {
			s.skip(root, err.Error())
			continue
		}
		list.Projects = append(list.Projects, *p)
	}
	sort.SliceStable(list.Projects, func(i, j int) bool {
		a, b := &list.Projects[i], &list.Projects[j]
		if a.Portable() != b.Portable() {
			return a.Portable()
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Root < b.Root
	})
	for path, why := range s.skipped {
		list.Skipped = append(list.Skipped, Skipped{Path: path, Why: why})
	}
	sort.Slice(list.Skipped, func(i, j int) bool { return list.Skipped[i].Path < list.Skipped[j].Path })
	list.Complete = s.complete
	return list, nil
}

// search looks for the folders that are projects.
type search struct {
	max      limits
	home     string
	complete bool
	looked   int
	// seen has the depth a folder was looked in with: two of the folders given may overlap.
	seen    map[string]int
	roots   map[string]bool
	found   []string // the roots, nearest first
	skipped map[string]string
}

func (s *search) skip(path, why string) { s.skipped[path] = why }

func (s *search) cut(path, why string) {
	s.complete = false
	s.skip(path, why)
}

type step struct {
	dir   string
	depth int
}

// look goes through the folders below top level by level, so a limit cuts the deepest ones.
func (s *search) look(top string, depth int) {
	queue := []step{{top, depth}}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if before, seen := s.seen[at.dir]; seen && before >= at.depth {
			continue
		}
		if s.looked == s.max.folders {
			s.cut(top, fmt.Sprintf("only partly looked in: the limit is %d folders. Give a folder below it, or a smaller --depth", s.max.folders))
			return
		}
		s.looked++
		s.seen[at.dir] = at.depth
		entries, err := os.ReadDir(at.dir)
		if err != nil {
			s.skip(at.dir, "the folder could not be read: "+cause(err))
			continue
		}
		if s.isProject(at.dir, entries) || at.depth == 0 {
			continue
		}
		for _, e := range entries {
			path := filepath.Join(at.dir, e.Name())
			switch {
			case strings.HasPrefix(e.Name(), ".") || neverSource[e.Name()]:
			case s.isAppData(at.dir, e.Name()):
				s.skip(path, "what programs keep for you: not looked in. Give the folder itself if you want it listed")
			case e.Type()&fs.ModeSymlink != 0:
				if real, err := filepath.EvalSymlinks(path); err == nil && !inside(real, top) && isDir(real) {
					s.skip(path, "a link out of the folder: links are not followed. Give the folder it points to if you want it listed")
				}
			case e.IsDir():
				queue = append(queue, step{path, at.depth - 1})
			}
		}
	}
}

// isProject says whether nothing below dir is looked at: dir is a project, which is added to the
// roots, or a port module.
func (s *search) isProject(dir string, entries []fs.DirEntry) bool {
	marker := ""
	for _, e := range entries {
		if e.Name() == core.ManifestFile {
			return true
		}
		if marker == "" && (e.Name() == ".git" || isManifest(e.Name())) {
			marker = e.Name()
		}
	}
	if marker == "" {
		return false
	}
	// Dotfiles kept in git, or a package.json that a stray `npm install` left behind, do not make
	// everything a person has one project.
	if dir == s.home {
		s.skip(dir, fmt.Sprintf("your home folder, not one project although it has %s: the folders in it are looked in", marker))
		return false
	}
	if !s.roots[dir] {
		s.roots[dir] = true
		s.found = append(s.found, dir)
	}
	return true
}

// neverSource are the folders that hold installed or built code, as `walk` skips them.
var neverSource = map[string]bool{"node_modules": true, "vendor": true, "target": true, "dist": true, "build": true, "__pycache__": true}

// installed is code of others that `analyze` plans when no ignore rule hides it.
var installed = []string{"node_modules/", "vendor/"}

// isAppData is whether the folder holds what programs keep for a person, not what they work on:
// large, and on macOS reading it asks for permissions.
func (s *search) isAppData(dir, name string) bool {
	return dir == s.home && (runtime.GOOS == "darwin" && name == "Library" || runtime.GOOS == "windows" && name == "AppData")
}

// manifests are the project files of the languages that can be ported. `go.mod` is not one: that
// code is Go already.
var manifests = map[string]bool{
	"package.json": true, "pyproject.toml": true, "setup.py": true, "setup.cfg": true,
	"pom.xml": true, "build.gradle": true, "build.gradle.kts": true, "settings.gradle": true, "settings.gradle.kts": true,
	"Directory.Build.props": true, "Gemfile": true, "composer.json": true, "Package.swift": true, "Cargo.toml": true,
}

func isManifest(name string) bool {
	switch filepath.Ext(name) {
	case ".csproj", ".sln", ".slnx", ".gemspec":
		return true
	}
	return manifests[name]
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// inside is whether path is dir or below it.
func inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// cause is the error without the path, which the entry names already.
func cause(err error) string {
	var at *fs.PathError
	if errors.As(err, &at) {
		return at.Err.Error()
	}
	return err.Error()
}

// inspect analyzes one project. A bug in the analysis costs that project, not the list.
func inspect(root string, maxFiles int) (p *Project, err error) {
	defer func() {
		if recover() != nil {
			p, err = nil, fmt.Errorf("the analysis stopped on a bug in %s: `%s analyze %s` shows it", core.Name, core.Name, app.ShellQuote(root))
		}
	}()
	files, hasInstalled, err := sources(root, maxFiles)
	if err != nil {
		return nil, err
	}
	var opts analyze.Options
	if hasInstalled {
		opts.Scope.Exclude = installed
	}
	report, err := analyze.Run(root, opts)
	if err != nil {
		if hasInstalled {
			if _, whole := analyze.Run(root, analyze.Options{}); whole != nil {
				return nil, whole
			}
			return nil, errors.New("no source files outside node_modules and vendor")
		}
		return nil, err
	}
	if report.Summary.SourceFiles == 0 && report.Summary.Units == 0 {
		if len(report.Warnings) > 0 {
			return nil, errors.New(report.Warnings[0])
		}
		return nil, errors.New("no source files to look at")
	}
	p = &Project{
		Root: root, Name: filepath.Base(root), Language: report.Language, Git: inGit(root),
		Units: Units{Ready: report.Summary.Ready, Caution: report.Summary.Caution,
			Blocked: report.Summary.Blocked, Keep: report.Summary.Keep},
		StartHere: []string{},
		Commands:  suggestions(root, report.Language, files),
	}
	ported, covered := portmap.Ported(root, report.Units)
	p.Ported = ported
	for _, unit := range report.StartHere {
		if !covered[unit] {
			p.StartHere = append(p.StartHere, unit)
		}
	}
	if p.Git {
		if commit := audit.Commit(root); commit != "" {
			p.Commit = &commit
		}
	}
	p.Next = next(p)
	return p, nil
}

// sources lists the project's files, or says that there are too many to analyze here.
// hasInstalled is whether it holds installed code that no ignore rule hides.
func sources(root string, max int) (files []string, hasInstalled bool, err error) {
	n := 0
	files, err = walk.Files(root, func(rel string, isDir bool) bool {
		if n > max {
			return false
		}
		if base := filepath.Base(rel); isDir && neverSource[base] {
			hasInstalled = hasInstalled || base == "node_modules" || base == "vendor"
			return false
		}
		if !isDir {
			n++
		}
		return true
	})
	if err != nil {
		return nil, false, fmt.Errorf("the folder could not be read: %s", cause(err))
	}
	if n > max {
		return nil, false, fmt.Errorf("more than %d files, too many to analyze in a list: run `%s analyze %s`", max, core.Name, app.ShellQuote(root))
	}
	return files, hasInstalled, nil
}

func inGit(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// next is the step to take with the project.
func next(p *Project) string {
	at := app.ShellQuote(p.Root)
	switch {
	case !p.Portable():
		return fmt.Sprintf("Keep the original. `%s analyze %s` says why.", core.Name, at)
	case !profile.Profilers.Has(p.Language):
		return fmt.Sprintf("See the plan: `%s analyze %s`. `profile` does not run %s programs: profile it with its own tools and import a pprof file, `%s profile %s --pprof FILE`.",
			core.Name, at, p.Language.DisplayName(), core.Name, at)
	case len(p.Commands) == 0:
		return fmt.Sprintf("Measure one realistic run (this runs the project's code): `%s profile %s -- <your workload>`.", core.Name, at)
	}
	words := make([]string, len(p.Commands[0].Command))
	for i, w := range p.Commands[0].Command {
		words[i] = app.ShellQuote(w)
	}
	command := strings.Join(words, " ")
	return fmt.Sprintf("Check that `%s` is safe and does realistic work, then measure it (this runs the project's code): `%s profile %s -- %s`.",
		command, core.Name, at, command)
}

func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
