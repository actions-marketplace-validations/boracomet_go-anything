package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/skills"
)

// skillRoot is where the workflow skill's files live for the MCP skills extension.
const skillRoot = "skill://" + core.Name + "/"

// fresh adds the cache fields a skills-extension result requires.
func fresh(result map[string]any) map[string]any {
	result["resultType"] = "complete"
	result["ttlMs"] = 300_000
	result["cacheScope"] = "public"
	return result
}

func skillDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// skillEntry is the skill's `skills/list` entry: its front matter and every file with its
// digest and size.
func skillEntry() map[string]any {
	front := map[string]any{}
	text := strings.ReplaceAll(skills.Skill(), "\r\n", "\n")
	if rest, ok := strings.CutPrefix(text, "---\n"); ok {
		if header, _, found := strings.Cut(rest, "\n---"); found {
			for _, line := range strings.Split(header, "\n") {
				if key, value, ok := strings.Cut(line, ":"); ok {
					front[strings.TrimSpace(key)] = strings.TrimSpace(value)
				}
			}
		}
	}
	var resources []any
	for _, f := range skills.Files() {
		resources = append(resources, map[string]any{
			"uri": skillRoot + f.Name, "digest": skillDigest(f.Text), "size": len(f.Text),
		})
	}
	return map[string]any{"uri": skillRoot + "SKILL.md", "frontmatter": front, "resources": resources}
}

func resourceList() []any {
	list := make([]any, 0)
	for _, f := range skills.Files() {
		list = append(list, map[string]any{
			"uri": skillRoot + f.Name, "name": core.Name + "/" + f.Name, "mimeType": "text/markdown",
		})
	}
	return list
}

// resourceRead is the `resources/read` result for one skill file.
func resourceRead(uri string) (map[string]any, bool) {
	name, ok := strings.CutPrefix(uri, skillRoot)
	if !ok {
		return nil, false
	}
	for _, f := range skills.Files() {
		if f.Name == name {
			return map[string]any{"contents": []any{map[string]any{
				"uri": uri, "mimeType": "text/markdown", "text": f.Text,
			}}}, true
		}
	}
	return nil, false
}
