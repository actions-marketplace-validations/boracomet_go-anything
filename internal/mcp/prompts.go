package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/rules"
	"github.com/boracomet/go-anything/skills"
)

// The prompts are the skill's playbooks as ready-to-send messages, for agents that load prompts
// rather than skills: `port_unit` and `port_whole_app`, as rust-anything has. The whole-app guide
// is the "A whole app" section of SKILL.md (rust-anything keeps it in a file of its own).
var promptNames = []string{"port_unit", "port_whole_app"}

// wholeAppSection is the heading of the skill's whole-app guide.
const wholeAppSection = "## A whole app"

func promptList() map[string]any {
	names := languageNames()
	which := strings.Join(names, " or ")
	if len(names) > 1 {
		which = strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
	}
	return map[string]any{"prompts": []any{
		map[string]any{
			"name":        "port_unit",
			"title":       "Port one unit to Go",
			"description": "Port one unit of a repository to Go: analyze, bridge, record, port, build, diff, shadow, gate.",
			"arguments": []any{
				map[string]any{"name": "path", "description": "Repository root.", "required": true},
				map[string]any{"name": "unit", "description": "Unit id from analyze; the best first port from `start_here` when omitted.", "required": false},
				map[string]any{"name": "language", "description": fmt.Sprintf("The unit's language (%s): adds how its constructs map to Go and the traps that make cases differ.", which), "required": false},
			},
		},
		map[string]any{
			"name":        "port_whole_app",
			"title":       "Port a whole app to Go",
			"description": "Rewrite a whole app (CLI or server) as a pure Go app: record the app, front door, port every unit, lift.",
			"arguments": []any{
				map[string]any{"name": "path", "description": "Repository root.", "required": true},
			},
		},
	}}
}

// promptGet is the `prompts/get` result, or the message of the JSON-RPC invalid-params error.
func promptGet(name string, rawArgs json.RawMessage) (map[string]any, error) {
	known := false
	for _, p := range promptNames {
		known = known || p == name
	}
	if !known {
		quoted := make([]string, len(promptNames))
		for i, p := range promptNames {
			quoted[i] = "`" + p + "`"
		}
		return nil, fmt.Errorf("unknown prompt `%s`: the prompts are %s", name, strings.Join(quoted, " and "))
	}
	var args map[string]any
	_ = json.Unmarshal(rawArgs, &args)
	arg := func(key string) string {
		text, _ := args[key].(string)
		return strings.TrimSpace(text)
	}
	path := arg("path")
	if path == "" {
		return nil, fmt.Errorf("prompt `%s` needs the `path` argument", name)
	}
	if name == "port_whole_app" {
		return promptMessage("Port a whole app to Go", wholeAppText(path), path), nil
	}
	var target string
	if unit := arg("unit"); unit != "" {
		target = fmt.Sprintf("Port the unit `%s` of the repository at %s to Go with %s.", unit, path, core.Name)
	} else {
		target = fmt.Sprintf("Port one unit of the repository at %s to Go with %s: run analyze on it first and take the best first port from `start_here`.", path, core.Name)
	}
	language := ""
	if lang := arg("language"); lang != "" {
		text, err := languageFile(lang)
		if err != nil {
			return nil, err
		}
		language = "\n\n" + strings.TrimSpace(text)
	}
	text := fmt.Sprintf("%s Call the port done only when gate passes.\n\nFollow this guide:\n\n%s%s", target, body(skills.Skill()), language)
	return promptMessage("Port one unit to Go", text, path), nil
}

// promptMessage is a prompts/get result: the text, with the repository's project rules last.
func promptMessage(description, text, path string) map[string]any {
	if section := rulesSection(path); section != "" {
		text += "\n\n" + strings.TrimRight(section, "\n")
	}
	return map[string]any{
		"description": description,
		"messages": []any{map[string]any{
			"role": "user", "content": map[string]any{"type": "text", "text": text},
		}},
	}
}

// wholeAppText is the port_whole_app message: the opening that says when the port is done and
// whose decisions the obligations are, the skill's whole-app guide, then the per-unit loop.
func wholeAppText(path string) string {
	skill := body(skills.Skill())
	guide := ""
	if _, after, ok := strings.Cut(skill, wholeAppSection+"\n"); ok {
		guide = wholeAppSection + "\n" + after
		if end := strings.Index(after, "\n## "); end >= 0 {
			guide = wholeAppSection + "\n" + after[:end]
		}
	}
	return fmt.Sprintf("Rewrite the app at %s as a pure Go app with %s, keeping the original only as reference. "+
		"The port is done only when `%s obligations %s --check` lists nothing (the obligations_check tool says the "+
		"same) and `app lift` has passed: passing every recorded case is not enough while an obligation has no "+
		"case. Waiving an obligation, attesting a family or binding cases to an obligation by hand is the user's "+
		"decision, never yours.\n\nFollow this guide:\n\n%s\n\nEach unit goes through the per-unit loop:\n\n%s",
		path, core.Name, core.Name, cliPath(path), strings.TrimSpace(guide), skill)
}

// rulesSection is the `## Project rules` section of an agent prompt; empty when the repository
// has none. A repository's rules are read where `rules` writes them (go/RULES.md).
func rulesSection(root string) string {
	list, err := rules.Load(root)
	if err != nil || len(list) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## Project rules\n\nFrom `%s`: behavior the port must keep exactly, learned from corrections. Follow every one.\n\n",
		filepath.ToSlash(core.RulesFile))
	for _, rule := range list {
		fmt.Fprintf(&b, "- %s\n", rule)
	}
	return b.String()
}

// languageNames are the names `language` accepts: every language file the skill ships, in the
// order they ship.
func languageNames() []string {
	var names []string
	for _, f := range skills.Files() {
		if name, ok := strings.CutPrefix(f.Name, "languages/"); ok {
			if name, ok := strings.CutSuffix(name, ".md"); ok {
				names = append(names, name)
				if name == "typescript" {
					// `ts` is the name `analyze --json` reports and every tool's `lang` takes.
					names = append(names, "ts")
				}
			}
		}
	}
	return names
}

func languageFile(name string) (string, error) {
	if name == "ts" {
		name = "typescript"
	}
	for _, f := range skills.Files() {
		if f.Name == "languages/"+name+".md" {
			return f.Text, nil
		}
	}
	return "", errors.New("`language` is one of " + strings.Join(languageNames(), ", ") + ", not `" + name + "`")
}

// body is a markdown file without its front matter, LF or CRLF.
func body(markdown string) string {
	text := strings.ReplaceAll(markdown, "\r\n", "\n")
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		if _, after, found := strings.Cut(rest, "\n---\n"); found {
			return strings.TrimSpace(after)
		}
	}
	return strings.TrimSpace(markdown)
}
