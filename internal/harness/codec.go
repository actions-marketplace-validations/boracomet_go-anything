package harness

import (
	"fmt"
	"strings"
)

// PythonCodec is the part of the Python driver that turns values into the wire's JSON
// (`enc`, `enc_str`, `standard_value`, and `BIG` for them). The shadow module embeds it, so what it compares
// is encoded the way `record` and `diff` encode it. Cut out of the driver by its markers, as
// rust-anything cuts DRIVER_PY.
func PythonCodec() (string, error) {
	enc, err := between(string(driverPy), "def enc(", "\ndef dec(")
	if err != nil {
		return "", err
	}
	if !strings.Contains(string(driverPy), "BIG = 2 ** 53") {
		return "", fmt.Errorf("the driver no longer defines BIG: update harness/codec.go")
	}
	// Not the driver's `OUT = os.fdopen(3, ...)`, which sits between BIG and enc: a shadow module
	// lives in the app and owns no file descriptor.
	return "BIG = 2 ** 53\n\n\n" + enc, nil
}

// NodeCodec is the part of the Node driver that holds `enc` (and the marker list it uses), for
// the same reason.
func NodeCodec() (string, error) {
	return between(string(driverMjs), "const MARKERS = ", "const dec = (v) =>")
}

func between(text, from, to string) (string, error) {
	start := strings.Index(text, from)
	if start < 0 {
		return "", fmt.Errorf("the driver no longer has %q: update harness/codec.go", from)
	}
	end := strings.Index(text[start:], to)
	if end < 0 {
		return "", fmt.Errorf("the driver no longer has %q after %q: update harness/codec.go", to, from)
	}
	return text[start : start+end], nil
}
