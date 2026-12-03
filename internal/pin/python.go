package pin

import (
	_ "embed"

	"github.com/boracomet/go-anything/internal/core"
)

func init() { Pinners.Register(core.LangPython, pythonPinner{}) }

type pythonPinner struct{}

func (pythonPinner) DriverCode() string { return Python }

// Python is installed in the Python driver: pin_clock() to call before the original is imported,
// and PIN_CASE(index) before each case once it ran.
//
//go:embed pin.py
var Python string
