package gate

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	clang "github.com/boracomet/go-anything/internal/lang/c"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Languages.Register(core.LangC, cLanguage{}) }

// cLanguage reads C originals: no statement raises (a C function reports failure through its
// result or its `out` arguments, which the recording holds), and `//`, `/* */` comments.
type cLanguage struct{}

// RaiseKind names no node of the C grammar: C has nothing that raises.
func (cLanguage) RaiseKind() string { return "c has no raise statement" }

func (cLanguage) CodeLines(text string) int { return clang.CodeLines(text) }

// ErrorTextAgrees: a C original records no error but a crash, which only a crash agrees with.
func (cLanguage) ErrorTextAgrees(want core.Case, text string, o mismatch.Options) bool {
	return want.Error != nil && strings.HasPrefix(*want.Error, "crash") && strings.HasPrefix(text, "crash")
}
