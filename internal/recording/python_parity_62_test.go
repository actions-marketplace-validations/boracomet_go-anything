package recording

import (
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"
)

func TestParity62PythonUsesRegex(t *testing.T) {
	s := pythonSource{}
	for _, yes := range []string{
		"import re",
		"import re\r\n",
		"import os, re\n",
		"import re as rx\n",
		"from re import (\n    compile,\n)\n",
		"import regex\n",
		"x = re.compile('a')\n",
	} {
		if !s.UsesRegex(yes) {
			t.Errorf("expected UsesRegex=true for %q", yes)
		}
	}
	for _, no := range []string{
		"import requests\n",
		"import result\n",
		"from re_utils import x\n",
		"# import re\nx = 'from re import match'\n",
	} {
		if s.UsesRegex(no) {
			t.Errorf("expected UsesRegex=false for %q", no)
		}
	}
}

func TestParity62PythonDataclassEncodings(t *testing.T) {
	dir := t.TempDir()
	src := "from dataclasses import dataclass\n\n@dataclass\nclass Point:\n    x: int\n    y: int\n"
	// UTF-8 with BOM.
	bomFile := filepath.Join(dir, "bom.py")
	if err := os.WriteFile(bomFile, append([]byte{0xef, 0xbb, 0xbf}, []byte(src)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if types := PythonTypes(dir, "bom.py"); len(types) != 1 || types[0].Name != "Point" {
		t.Fatalf("UTF-8 BOM dataclass: got %+v", types)
	}
	// UTF-16LE with BOM.
	units := utf16.Encode([]rune(src))
	utf16le := []byte{0xff, 0xfe}
	for _, u := range units {
		utf16le = append(utf16le, byte(u), byte(u>>8))
	}
	u16dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(u16dir, "u16.py"), utf16le, 0o644); err != nil {
		t.Fatal(err)
	}
	if types := PythonTypes(u16dir, "u16.py"); len(types) != 1 || types[0].Name != "Point" {
		t.Fatalf("UTF-16LE BOM dataclass: got %+v", types)
	}
}
