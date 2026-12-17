// Package rules keeps the port rules: behavior the port must keep exactly, learned from the
// user's corrections. They live in `<repo>/go/RULES.md`, one `- rule` bullet each, next to the
// port's decisions, and every agent prompt go-anything writes includes them, so a correction made
// once reaches every later unit and every agent.
//
// This is the port of rust-anything's src/rules.rs: the same file format and the same behavior.
package rules

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
)

// header is written when the file is created by the first rule.
const header = "# Port rules\n\n" +
	"Behavior the port must keep exactly, learned from corrections. Every agent prompt go-anything " +
	"writes includes these rules. Edit them by hand, or add one with `go-anything rules --add`.\n\n"

// Outcome is what `rules` reports: where the rules are, the rules now, and what one call added
// or skipped.
type Outcome struct {
	File    string   `json:"file"`
	Rules   []string `json:"rules"`
	Added   []string `json:"added"`
	Skipped []string `json:"skipped,omitempty"` // rules given to add that the file already had
}

// RepoOf is the repository a path stands for: a port module made by `bridge` stands for its
// original's repository, any other folder for itself.
func RepoOf(path string) string {
	m, err := core.ReadManifest(path)
	if err != nil {
		return path
	}
	root, err := m.OriginalRoot(path)
	if err != nil {
		return path
	}
	return root
}

// File is the rules file of the repository root or port module stands for.
func File(root string) string {
	repo := RepoOf(root)
	if app.IsNewApp(repo) {
		// A new app keeps its rules with its spec.
		return filepath.Join(repo, "spec", "RULES.md")
	}
	return filepath.Join(repo, filepath.FromSlash(core.RulesFile))
}

// Parse reads the rules out of a rules file. A rule is a `- ` or `* ` bullet; the indented lines
// under it are joined on, and whitespace is collapsed the way Add collapses it, so a rule reads
// the same whichever way it was written. Anything else is kept as written and not read as a rule.
func Parse(text string) []string {
	var rules []string
	inRule := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
		switch {
		case strings.HasPrefix(trimmed, "- "):
			rules = append(rules, trimmed[len("- "):])
			inRule = true
		case strings.HasPrefix(trimmed, "* "):
			rules = append(rules, trimmed[len("* "):])
			inRule = true
		case inRule && trimmed != "" && startsWithSpace(line) && len(rules) > 0:
			rules[len(rules)-1] += " " + trimmed
		default:
			inRule = false
		}
	}
	var out []string
	for _, r := range rules {
		if r = collapse(r); r != "" {
			out = append(out, r)
		}
	}
	return out
}

func startsWithSpace(line string) bool {
	for _, r := range line {
		return unicode.IsSpace(r)
	}
	return false
}

// collapse joins the words of a rule with single spaces.
func collapse(rule string) string {
	return strings.Join(strings.Fields(rule), " ")
}

// Load returns the rules in the repository's rules file, in order. A missing file has no rules
// and is not an error.
func Load(root string) ([]string, error) {
	data, err := os.ReadFile(File(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	text, _ := decode(data)
	return Parse(text), nil
}

// decode is a rules file's text, read past a UTF-8 byte order mark or as UTF-16 with one (Notepad,
// PowerShell 5's `>`), and the byte order of the UTF-16 when it was (upstream #2258).
func decode(data []byte) (string, binary.AppendByteOrder) {
	var order interface {
		binary.ByteOrder
		binary.AppendByteOrder
	}
	switch {
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE:
		order = binary.LittleEndian
	case len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF:
		order = binary.BigEndian
	default:
		return strings.TrimPrefix(string(data), "\uFEFF"), nil
	}
	body := data[2 : len(data)-len(data)%2]
	units := make([]uint16, len(body)/2)
	for i := range units {
		units[i] = order.Uint16(body[2*i:])
	}
	return string(utf16.Decode(units)), order
}

// Add appends each rule the file does not hold yet, and creates the file when it is missing. With
// no rules to add it only reads. The file is locked from the read to the write, so two adds at
// once keep both rules (see lock_unix.go for where the lock is taken).
func Add(root string, rules []string) (Outcome, error) {
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return Outcome{}, fmt.Errorf("no folder %s", root)
	}
	file := File(root)
	cleaned := make([]string, 0, len(rules))
	for _, r := range rules {
		cleaned = append(cleaned, collapse(r))
	}
	for _, r := range cleaned {
		if r == "" {
			return Outcome{}, errors.New("a rule needs text")
		}
	}
	if len(cleaned) == 0 {
		have, err := Load(root)
		return outcome(file, have, nil, nil), err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return Outcome{}, fmt.Errorf("creating %s: %w", filepath.Dir(file), err)
	}
	handle, err := os.OpenFile(file, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return Outcome{}, fmt.Errorf("opening %s: %w", file, err)
	}
	defer handle.Close()
	if err := lockFile(handle); err != nil {
		return Outcome{}, fmt.Errorf("locking %s: %w", file, err)
	}
	data, err := io.ReadAll(handle)
	if err != nil {
		return Outcome{}, fmt.Errorf("reading %s: %w", file, err)
	}
	text, utf16Order := decode(data)
	have := Parse(text)
	var added, skipped []string
	for _, rule := range cleaned {
		if contains(have, rule) {
			skipped = append(skipped, rule)
			continue
		}
		have = append(have, rule)
		added = append(added, rule)
	}
	if len(added) > 0 {
		var tail strings.Builder
		switch {
		case text == "":
			tail.WriteString(header)
		case !strings.HasSuffix(text, "\n"):
			tail.WriteString("\n")
		}
		for _, rule := range added {
			tail.WriteString("- " + rule + "\n")
		}
		if _, err := handle.Seek(0, io.SeekEnd); err != nil {
			return Outcome{}, fmt.Errorf("writing %s: %w", file, err)
		}
		out := []byte(tail.String())
		if utf16Order != nil {
			out = nil
			for _, u := range utf16.Encode([]rune(tail.String())) {
				out = utf16Order.AppendUint16(out, u)
			}
		}
		if _, err := handle.Write(out); err != nil {
			return Outcome{}, fmt.Errorf("writing %s: %w", file, err)
		}
	}
	return outcome(file, have, added, skipped), nil
}

// outcome builds the report with `rules` and `added` always lists: the reference's JSON prints
// `[]` for them, never `null`.
func outcome(file string, rules, added, skipped []string) Outcome {
	if rules == nil {
		rules = []string{}
	}
	if added == nil {
		added = []string{}
	}
	return Outcome{File: file, Rules: rules, Added: added, Skipped: skipped}
}

// Section is the `## Project rules` section of an agent prompt: the rules of the repository,
// each as a bullet, under a line saying where they come from. It is empty when the repository
// has none (or the file cannot be read), so a prompt without rules has no section.
func Section(root string) string {
	have, err := Load(root)
	if err != nil || len(have) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Project rules\n\nFrom `" + core.RulesFile + "`: behavior the port must keep exactly, " +
		"learned from corrections. Follow every one.\n\n")
	for _, rule := range have {
		b.WriteString("- " + rule + "\n")
	}
	return b.String()
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
