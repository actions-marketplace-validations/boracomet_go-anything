package powershell

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/syntax"
)

// manifestStrings are the string values written under `key` of a `.psd1` manifest. ok is false
// when the key is absent, the entry does not parse, or a value is computed (`$names`, a script
// block): then the manifest says nothing a reader can rely on.
func manifestStrings(source []byte, key string) (values []string, ok bool) {
	tree, err := syntax.Parse(syntax.PowerShell, source)
	if err != nil {
		return nil, false
	}
	defer tree.Close()
	var body *sitter.Node
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		if body == nil && n.Kind() == "hash_literal_body" {
			body = n
		}
		return body == nil
	})
	if body == nil {
		return nil, false
	}
	var entry *sitter.Node
	for _, e := range syntax.NamedChildren(body) {
		if e.Kind() != "hash_entry" {
			continue
		}
		for _, k := range syntax.NamedChildren(e) {
			if k.Kind() == "key_expression" && strings.EqualFold(strings.Trim(strings.TrimSpace(syntax.Text(k, source)), `'"`), key) {
				entry = e
			}
		}
		if entry != nil {
			break
		}
	}
	if entry == nil || entry.HasError() {
		return nil, false
	}
	stack := []*sitter.Node{entry}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch n.Kind() {
		case "variable", "script_block_expression":
			return nil, false
		case "key_expression", "comment":
			continue
		case "string_literal":
			literal := syntax.Text(n, source)
			if body, found := strings.CutPrefix(literal, "@'\n"); found {
				if body, found = strings.CutSuffix(body, "\n'@"); found && body != "" {
					values = append(values, body)
				}
				continue
			}
			if len(literal) >= 2 && (literal[0] == '\'' || literal[0] == '"') && literal[len(literal)-1] == literal[0] {
				literal = literal[1 : len(literal)-1]
			}
			if literal != "" {
				values = append(values, literal)
			}
		default:
			cs := syntax.NamedChildren(n)
			for i := len(cs) - 1; i >= 0; i-- {
				stack = append(stack, cs[i])
			}
		}
	}
	return values, true
}

// decodeSource reads a source file as PowerShell does: UTF-16 with a byte-order mark, or UTF-8
// with or without one.
func decodeSource(data []byte) string {
	if len(data) >= 2 && (data[0] == 0xFF && data[1] == 0xFE || data[0] == 0xFE && data[1] == 0xFF) {
		little := data[0] == 0xFF
		units := make([]uint16, 0, len(data)/2)
		for i := 2; i+1 < len(data); i += 2 {
			if little {
				units = append(units, uint16(data[i])|uint16(data[i+1])<<8)
			} else {
				units = append(units, uint16(data[i+1])|uint16(data[i])<<8)
			}
		}
		return string(utf16.Decode(units))
	}
	return strings.TrimPrefix(string(data), "\ufeff")
}

// filterManifest limits the functions of `Mod.psm1` to what the sibling `Mod.psd1` lists under
// `FunctionsToExport`, the way `Import-Module` of the manifest does. A manifest whose RootModule
// is another file, one outside the root, or one with a computed list changes nothing.
func filterManifest(root, path string, fns []lang.Fn) []lang.Fn {
	if !strings.HasSuffix(strings.ToLower(path), ".psm1") {
		return fns
	}
	file := filepath.Join(root, filepath.FromSlash(path))
	manifest, err := filepath.EvalSymlinks(strings.TrimSuffix(file, filepath.Ext(file)) + ".psd1")
	if err != nil {
		return fns
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fns
	}
	if rel, err := filepath.Rel(realRoot, manifest); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fns
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		return fns
	}
	source := []byte(decodeSource(data))
	if modules, ok := manifestStrings(source, "RootModule"); ok {
		match := false
		for _, m := range modules {
			m = strings.TrimPrefix(strings.TrimPrefix(m, "./"), ".\\")
			match = match || strings.EqualFold(filepath.Base(file), m)
		}
		if !match {
			return fns
		}
	}
	patterns, ok := manifestStrings(source, "FunctionsToExport")
	if !ok {
		return fns
	}
	var kept []lang.Fn
	for _, f := range fns {
		for _, p := range patterns {
			if wildcard(p, f.Name) {
				kept = append(kept, f)
				break
			}
		}
	}
	return kept
}
