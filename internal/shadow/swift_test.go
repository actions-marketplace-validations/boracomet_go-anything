package shadow

import (
	"errors"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The reference's `shadow` refuses Swift with this sentence: calls bind when it compiles.
func TestShadowRefusesSwiftAndSaysWhereTheWrapperIs(t *testing.T) {
	m := &core.Manifest{Language: core.LangSwift, ModuleName: "textkit-go"}
	_, err := Shadowers.For(core.LangSwift, m, "/repo/go/textkit-go")
	if err == nil || !errors.Is(err, core.ErrNotImplemented) {
		t.Fatalf("%v", err)
	}
	want := "Swift binds calls when it compiles, so there is no shadow module for Swift yet; once `diff` passes, compile /repo/go/textkit-go/swift/TextkitGo.swift into the target in place of the original file"
	if err.Error() != want {
		t.Errorf("%s\nwant %s", err, want)
	}
	if !core.IsMissingStep(err, core.StepShadow) || !strings.Contains(err.Error(), "no shadow module for Swift") {
		t.Errorf("%v", err)
	}
}
