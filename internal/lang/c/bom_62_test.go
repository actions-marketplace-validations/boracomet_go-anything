package c

import "testing"

func TestParity62CSourceWithBOM(t *testing.T) {
	p := Prototypes("", "a.c", []byte("\xEF\xBB\xBFint f(int x) { return x + 1; }\n"))
	if len(p) != 1 || p[0].Name != "f" {
		t.Fatalf("%+v", p)
	}
}
