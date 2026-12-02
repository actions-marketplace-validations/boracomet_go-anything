// Package skills holds the workflow skill the coding agents read, inside the binary: `setup`
// copies it into each agent's skills folder and `mcp` serves it as prompts and resources.
//
// The files are the ones in `skills/go-anything/`; `plugin/skills/go-anything/` is a copy of
// them, and a test keeps the two the same.
package skills

import (
	"io/fs"
	"path"
	"sort"
	"strings"
)

// Name is the skill's folder name and its `name:` in SKILL.md.
const Name = "go-anything"

// File is one file of the skill: its path inside the skill folder (slash separated, SKILL.md or
// languages/python.md) and its text.
type File struct {
	Name string
	Text string
}

// Files lists every file of the skill, SKILL.md first and the rest in name order. A file added
// to the folder is installed by `setup` with no list to update.
func Files() []File {
	var files []File
	err := fs.WalkDir(embedded, Name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(embedded, p)
		if err != nil {
			return err
		}
		files = append(files, File{Name: strings.TrimPrefix(p, Name+"/"), Text: string(data)})
		return nil
	})
	if err != nil {
		// The files are compiled in; a failure to read them is a broken build.
		panic("go-anything: the embedded skill cannot be read: " + err.Error())
	}
	sort.SliceStable(files, func(i, j int) bool {
		if (files[i].Name == "SKILL.md") != (files[j].Name == "SKILL.md") {
			return files[i].Name == "SKILL.md"
		}
		return files[i].Name < files[j].Name
	})
	return files
}

// Skill is SKILL.md.
func Skill() string {
	data, err := fs.ReadFile(embedded, path.Join(Name, "SKILL.md"))
	if err != nil {
		panic("go-anything: the embedded skill has no SKILL.md: " + err.Error())
	}
	return string(data)
}
