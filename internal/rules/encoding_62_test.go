package rules

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"unicode/utf16"
)

func utf16File(text string, le bool) []byte {
	b := []byte{0xFF, 0xFE}
	if !le {
		b = []byte{0xFE, 0xFF}
	}
	for _, u := range utf16.Encode([]rune(text)) {
		if le {
			b = append(b, byte(u), byte(u>>8))
		} else {
			b = append(b, byte(u>>8), byte(u))
		}
	}
	return b
}

// A RULES.md with a byte order mark, or saved as UTF-16, is read whole, and `--add` appends in the
// file's own encoding (upstream #2258: the mark hid the first rule, UTF-16 read as no rules).
func TestRulesFileWithABOMOrInUTF16(t *testing.T) {
	text := "# Port rules\r\n\r\n- Keep the é.\r\n- Round half up.\r\n"
	for name, data := range map[string][]byte{
		"utf8 bom": append([]byte("\xEF\xBB\xBF"), text...),
		"utf16le":  utf16File(text, true),
		"utf16be":  utf16File(text, false),
	} {
		root := t.TempDir()
		file := File(root)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
		want := []string{"Keep the é.", "Round half up."}
		got, err := Load(root)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: Load = %q, %v", name, got, err)
		}
		out, err := Add(root, []string{"New rule."})
		if err != nil || !reflect.DeepEqual(out.Added, []string{"New rule."}) {
			t.Fatalf("%s: Add = %+v, %v", name, out, err)
		}
		again, _ := Load(root)
		if !reflect.DeepEqual(again, append(want, "New rule.")) {
			t.Errorf("%s: after add %q", name, again)
		}
	}
}
