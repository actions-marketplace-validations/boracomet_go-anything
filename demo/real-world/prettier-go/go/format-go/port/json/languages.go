// Ports Prettier 3.10.1's src/language-json/languages.evaluate.js (with linguist-languages
// 9.5.0's JSON, JSON with Comments and JSON5 data) and the file-name part of
// src/utilities/infer-parser.js (getLanguageByFileName).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// linguist-languages is MIT licensed (data from GitHub Linguist).
package json

import (
	"path"
	"strings"
)

type language struct {
	parser     string
	extensions []string
	filenames  []string
}

var jsonLanguages = []language{
	{parser: "json-stringify", extensions: []string{".importmap"}, filenames: []string{"package.json", "package-lock.json", "composer.json"}},
	{parser: "json", extensions: []string{".json", ".4DForm", ".4DProject", ".avsc", ".geojson", ".gltf", ".har", ".ice", ".JSON-tmLanguage", ".json.example", ".mcmeta", ".sarif", ".slnlaunch", ".tact", ".tfstate", ".tfstate.backup", ".topojson", ".webapp", ".webmanifest", ".yy", ".yyp"},
		filenames: []string{".all-contributorsrc", ".arcconfig", ".auto-changelog", ".c8rc", ".htmlhintrc", ".imgbotconfig", ".nycrc", ".releaserc", ".secrets.baseline", ".tern-config", ".tern-project", ".watchmanconfig", ".babelrc", ".jscsrc", ".jshintrc", ".jslintrc", ".swcrc"}},
	{parser: "jsonc", extensions: []string{".jsonc", ".code-snippets", ".code-workspace", ".hujson", ".sublime-build", ".sublime-color-scheme", ".sublime-commands", ".sublime-completions", ".sublime-keymap", ".sublime-macro", ".sublime-menu", ".sublime-mousemap", ".sublime-project", ".sublime-settings", ".sublime-theme", ".sublime-workspace", ".sublime_metrics", ".sublime_session"}},
	{parser: "json5", extensions: []string{".json5"}},
}

// otherFilenames are the file names other Prettier languages claim; inferParser matches file
// names of every language before any extension, and YAML comes before JSON (`.releaserc` is
// YAML).
var otherFilenames = []string{
	"Jakefile", "start.frag", "end.frag", "contents.lr", "README",
	".clang-format", ".clang-tidy", ".clangd", ".eslintrc", ".gemrc", ".releaserc", "CITATION.cff",
	"glide.lock", "pixi.lock", ".prettierrc", ".stylelintrc", ".lintstagedrc",
}

// ParserFor returns the JSON parser Prettier infers for filepath ("json", "json5", "jsonc" or
// "json-stringify"), or "" when Prettier would not format it as JSON.
func ParserFor(filepath string) string {
	base := strings.ToLower(path.Base(strings.ReplaceAll(filepath, "\\", "/")))
	for _, name := range otherFilenames {
		if strings.ToLower(name) == base {
			return ""
		}
	}
	for _, l := range jsonLanguages {
		for _, name := range l.filenames {
			if strings.ToLower(name) == base {
				return l.parser
			}
		}
	}
	for _, l := range jsonLanguages {
		for _, ext := range l.extensions {
			if strings.HasSuffix(base, ext) {
				return l.parser
			}
		}
	}
	return ""
}
