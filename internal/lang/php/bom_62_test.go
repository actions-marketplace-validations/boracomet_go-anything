package php

import "testing"

func TestParity62PHPSourceWithBOM(t *testing.T) {
	fns, _ := Read("a.php", []byte("\xEF\xBB\xBF<?php\nfunction f(int $x): int { return $x + 1; }\n"))
	if len(fns) != 1 || fns[0].Name != "f" {
		t.Fatalf("%+v", fns)
	}
}
