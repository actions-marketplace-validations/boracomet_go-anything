package jsonv

import (
	"errors"
	"testing"
)

func TestParseUniquePreservesValidAndRejectsDuplicates(t *testing.T) {
	valid := []byte(`[{"id":18446744073709551615},{"id":-1},true,null,0.25,"text"]`)
	got, err := ParseUnique(valid)
	if err != nil {
		t.Fatalf("ParseUnique(valid) failed: %v", err)
	}
	want, err := Parse(valid)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != want.String() {
		t.Fatalf("got %s, want %s", got.String(), want.String())
	}

	// Duplicate keys (literal and escaped) must fail with ErrDuplicateKey.
	for _, dup := range []string{
		`{"a":1,"a":1}`,
		`{"x":[{"a":false,"\u0061":null}]}`,
	} {
		if _, err := ParseUnique([]byte(dup)); !errors.Is(err, ErrDuplicateKey) {
			t.Fatalf("ParseUnique(%s) = %v, want ErrDuplicateKey", dup, err)
		}
	}

	// Trailing data and syntax errors must fail.
	for _, bad := range []string{
		`{} {}`,
		`[1,]`,
	} {
		if _, err := ParseUnique([]byte(bad)); err == nil {
			t.Fatalf("ParseUnique(%s) succeeded, want error", bad)
		}
	}
}
