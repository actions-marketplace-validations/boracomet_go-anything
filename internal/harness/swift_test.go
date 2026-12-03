package harness_test

import (
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func errLine(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// Swift compares an error's type and its text, always; a trap agrees with a trap.
func TestSwiftErrorsAgreeOnTypeAndText(t *testing.T) {
	d, err := harness.Drivers.For(core.LangSwift, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	agree := func(expected, actual string) bool {
		return d.ErrorsAgree(errLine(t, expected), errLine(t, actual), mismatch.Options{})
	}
	const rec = `{"error":"outOfRange(150)","error_type":"ScoreError"}`
	for _, c := range []struct {
		name, actual string
		want         bool
	}{
		{"the same error", rec, true},
		{"another text", `{"error":"outOfRange(151)","error_type":"ScoreError"}`, false},
		{"another type", `{"error":"outOfRange(150)","error_type":"OtherError"}`, false},
		{"a trap where it threw", `{"error":"Fatal error: x","error_type":"trap"}`, false},
	} {
		if got := agree(rec, c.actual); got != c.want {
			t.Errorf("%s: agree = %v", c.name, got)
		}
	}
	if !agree(`{"error":"Fatal error: Arithmetic overflow","error_type":"trap"}`, `{"error":"go-anything: arithmetic overflow","error_type":"trap"}`) {
		t.Error("two traps with two messages must agree: the message is the platform's")
	}
	if agree(`{"error":"Fatal error: x","error_type":"trap"}`, rec) {
		t.Error("an error where the original trapped agreed")
	}
}
