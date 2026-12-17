package enable

import "testing"

// A UTF-16 file (Windows PowerShell's `>`, Notepad) is read as text and written back in the
// encoding it had (upstream 6.2.0: "preserves UTF-16LE on cutover").
func TestDecodeTextAndEncodeRoundTripEveryEncoding(t *testing.T) {
	text := "function A { 'é' }\r\n"
	for name, raw := range map[string]string{
		"plain":   text,
		"utf8bom": "\xEF\xBB\xBF" + text,
		"utf16le": fileText{enc: "utf16le"}.encode(text),
		"utf16be": fileText{enc: "utf16be"}.encode(text),
	} {
		f := decodeText([]byte(raw))
		if f.text != text {
			t.Errorf("%s: decoded %q", name, f.text)
		}
		if got := f.encode(f.text + "# x\n"); got != f.encode(text+"# x\n") || (name != "plain" && got == text+"# x\n") {
			t.Errorf("%s: encode %q", name, got)
		}
		if f.encode(f.text) != raw {
			t.Errorf("%s: not byte for byte", name)
		}
	}
	if le := (fileText{enc: "utf16le"}).encode("A"); le != "\xFF\xFEA\x00" {
		t.Errorf("utf16le bytes %q", le)
	}
}
