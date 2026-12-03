package pin

import (
	_ "embed"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Pinners.Register(core.LangTS, tsPinner{}) }

type tsPinner struct{}

func (tsPinner) DriverCode() string { return JS }

// JS is installed in the Node driver after the codec: a fixed Date and a seeded Math.random
// when GO_ANYTHING_NOW_MS is set, and pinCase(index) to call before each case.
//
//go:embed pin.mjs
var JS string
