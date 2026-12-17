package swift

import "testing"

func TestParity62SwiftSourceWithBOM(t *testing.T) {
	fns := FileExports("a.swift", []byte("\xEF\xBB\xBFimport SwiftUI\nfunc f(_ x: Int) -> Int { return x + 1 }\n"))
	if len(fns) != 1 || fns[0].Name != "f" {
		t.Fatalf("%+v", fns)
	}
}
