package obligations

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
)

// SourceFile says where the original is and what it is, when the repository does not say it: an
// original kept out of sight (an ignored `reference/` folder, an executable with no extension)
// is otherwise read as the language of the files left.
//
//	lang = "python"
//	entry = ["reference/src/src"]
//	commands = ["status", "commit"]
//	flags = ["--verbose", "commit --message"]
//	package = ["tool"]
//	include = ["src/**"]
//	exclude = ["src/generated/"]
//
// `lang` forces the language for `obligations`, `obligations --check` and `app lift` alike.
// `entry` lists the original's executables, from the root: each is read for its commands, flags,
// environment and error paths even when it is ignored or has no extension, and the application
// counts as a CLI; its functions are not exports, as nobody calls them from outside. `commands`
// and `flags` list what the detectors cannot see (a dispatch table, `getattr`): a flag is written
// alone (global) or after its command. `package`, `include` and `exclude` limit the registry to part
// of the repository, as `analyze --package`, `--include` and `--exclude` limit the plan; without
// them it covers everything. The file is read strictly and every fault is reported at
// once: a wrong entry would make the registry read nothing and call it empty. It is
// rust-anything's `rust/obligations-source.toml`.
const SourceFile = "go/obligations-source.toml"

var sourceKeys = []string{"lang", "entry", "commands", "flags", "package", "include", "exclude"}

// DeclaredFlag is a flag listed in SourceFile; Command is "" for a global flag.
type DeclaredFlag struct {
	Command string
	Name    string
}

// Source is what SourceFile says. A missing file says nothing.
type Source struct {
	Lang     core.Lang
	Entries  []string
	Commands []string
	Flags    []DeclaredFlag
	// Scope limits the registry to part of the repository; the zero Scope covers everything.
	Scope analyze.Scope
}

// ReadSource reads SourceFile of the repository at root.
func ReadSource(root string) (*Source, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(SourceFile)))
	if errors.Is(err, fs.ErrNotExist) {
		return &Source{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s is not opened: %w", SourceFile, err)
	}
	return parseSource(root, data)
}

func parseSource(root string, data []byte) (*Source, error) {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", SourceFile, err)
	}
	var faults []string
	keys := make([]string, 0, len(doc))
	for k := range doc {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !contains(sourceKeys, k) {
			faults = append(faults, fmt.Sprintf("unknown key `%s` (one of %s)", k, strings.Join(sourceKeys, ", ")))
		}
	}
	src := &Source{}
	if v, ok := doc["lang"]; ok {
		name, isString := v.(string)
		switch {
		case !isString:
			faults = append(faults, "`lang` must be a string")
		case sourceLang(name) == "":
			faults = append(faults, fmt.Sprintf("`lang = %q` is not a language (one of %s)", name, langList()))
		default:
			src.Lang = sourceLang(name)
		}
	}
	for _, e := range sourceStrings(doc, "entry", &faults) {
		switch why := entryFault(root, e); {
		case why != "":
			faults = append(faults, why)
		case contains(src.Entries, e):
			faults = append(faults, fmt.Sprintf("entry `%s` is listed twice", e))
		default:
			src.Entries = append(src.Entries, e)
		}
	}
	for _, c := range sourceStrings(doc, "commands", &faults) {
		if c == "" || strings.HasPrefix(c, "-") || strings.ContainsAny(c, " \t\r\n") {
			faults = append(faults, fmt.Sprintf("command `%s` must be one word that does not start with `-`", c))
		} else if !contains(src.Commands, c) {
			src.Commands = append(src.Commands, c)
		}
	}
	for _, f := range sourceStrings(doc, "flags", &faults) {
		words := strings.Fields(f)
		var parsed *DeclaredFlag
		switch {
		case len(words) == 1 && isFlagWord(words[0]):
			parsed = &DeclaredFlag{Name: words[0]}
		case len(words) == 2 && !strings.HasPrefix(words[0], "-") && isFlagWord(words[1]):
			parsed = &DeclaredFlag{Command: words[0], Name: words[1]}
		}
		if parsed == nil {
			faults = append(faults, fmt.Sprintf("flag `%s` must be `--name`, `-n` or `<command> --name`", f))
			continue
		}
		dup := false
		for _, have := range src.Flags {
			dup = dup || have == *parsed
		}
		if !dup {
			src.Flags = append(src.Flags, *parsed)
		}
	}
	for _, limit := range []struct {
		key  string
		list *[]string
	}{{"package", &src.Scope.Packages}, {"include", &src.Scope.Include}, {"exclude", &src.Scope.Exclude}} {
		for _, v := range sourceStrings(doc, limit.key, &faults) {
			if v == "" {
				faults = append(faults, fmt.Sprintf("`%s` holds an empty string", limit.key))
			} else if !contains(*limit.list, v) {
				*limit.list = append(*limit.list, v)
			}
		}
	}
	if len(faults) == 0 {
		return src, nil
	}
	return nil, fmt.Errorf("invalid %s:\n  - %s", SourceFile, strings.Join(faults, "\n  - "))
}

func isFlagWord(w string) bool { return len(w) > 1 && strings.HasPrefix(w, "-") && w != "--" }

// sourceLang is the language a name in SourceFile means, or "".
func sourceLang(name string) core.Lang {
	for _, l := range core.Langs {
		if strings.EqualFold(string(l), name) {
			return l
		}
	}
	return ""
}

func langList() string {
	names := make([]string, len(core.Langs))
	for i, l := range core.Langs {
		names[i] = string(l)
	}
	return strings.Join(names, ", ")
}

// sourceStrings are the strings of the array key; a value that is not one is a fault.
func sourceStrings(doc map[string]any, key string, faults *[]string) []string {
	v, ok := doc[key]
	if !ok {
		return nil
	}
	arr, ok := v.([]any)
	if !ok {
		*faults = append(*faults, fmt.Sprintf("`%s` must be an array of strings", key))
		return nil
	}
	var out []string
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			*faults = append(*faults, fmt.Sprintf("`%s` holds a value that is not a string", key))
			continue
		}
		out = append(out, strings.TrimSpace(s))
	}
	return out
}

// entryFault is why entry cannot be read as a file of the repository, or "".
func entryFault(root, entry string) string {
	clean := path.Clean(entry)
	if entry == "" || path.IsAbs(entry) || filepath.IsAbs(entry) || strings.Contains(entry, `\`) || clean != entry ||
		clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(entry, "./") {
		return fmt.Sprintf("entry `%s` must be a path from the root of the repository, with `/` and no `..`", entry)
	}
	full := filepath.Join(root, filepath.FromSlash(entry))
	info, err := os.Stat(full)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Sprintf("entry `%s` does not exist", entry)
	}
	if err != nil {
		return fmt.Sprintf("entry `%s` is not opened: %v", entry, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Sprintf("entry `%s` is not opened: not a file", entry)
	}
	// A link that leaves the repository is not read, wherever it comes from.
	if real, err := filepath.EvalSymlinks(full); err == nil {
		r := realPath(root)
		if rel, err := filepath.Rel(r, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Sprintf("entry `%s` is not opened: it is a link that leaves the repository", entry)
		}
	}
	return ""
}

// declaredSource adds what SourceFile says: a site on the commands and the flags of an entry where
// no detector saw any, unless a person listed them; then the listed commands and flags, as
// obligations of the first entry (of SourceFile itself without one).
func (inv *inventory) declaredSource(src *Source) {
	fromFile := func(f Family, file string) bool {
		for _, d := range inv.surface {
			if d.o.Family == f && d.file == file {
				return true
			}
		}
		for _, s := range inv.sites {
			if s.family == f && s.file == file {
				return true
			}
		}
		return false
	}
	for _, e := range src.Entries {
		for _, fam := range []struct {
			f      Family
			listed bool
			key    string
		}{{Command, len(src.Commands) > 0, "commands"}, {Flag, len(src.Flags) > 0, "flags"}} {
			if fam.listed || fromFile(fam.f, e) {
				continue
			}
			inv.site(fam.f, e, 1, fmt.Sprintf("no %s was detected in this entry point: a dispatch the detectors cannot "+
				"follow (a table of handlers, getattr, argv read by hand) hides them; list them under `%s` in %s, "+
				"or attest the family if it has none", fam.f.Noun(), fam.key, SourceFile))
		}
	}
	owner := SourceFile
	if len(src.Entries) > 0 {
		owner = src.Entries[0]
	}
	detail := "declared in " + SourceFile
	var found []Found
	for _, c := range src.Commands {
		found = append(found, Found{Family: Command, Name: c, Line: 1, Detail: detail})
	}
	for _, f := range src.Flags {
		found = append(found, Found{Family: Flag, Name: f.Name, Line: 1, Scope: f.Command, Detail: detail})
	}
	for _, f := range found {
		id := surfaceID(f, owner)
		if id == "" {
			continue
		}
		dup := false
		for _, d := range inv.surface {
			dup = dup || d.o.ID == id
		}
		if dup {
			continue
		}
		d := f.Detail
		inv.surface = append(inv.surface, mkDraft(f.Family, id, f.Name, owner, f.Line, "", &d))
		inv.recognised[recognisedKey{f.Family, SourceFile}] = true
	}
}
