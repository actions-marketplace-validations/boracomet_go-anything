package lang

import (
	"os"
	"unicode/utf16"
	"unicode/utf8"
)

// ReadSource reads a source file as `analyze` does: a UTF-16 file with a byte order mark is
// decoded to UTF-8, anything else is returned as it is. The plugins' `Exports` read through it,
// so a unit saved as UTF-16 keeps its exports (upstream #2225: `app front-door` on a library
// left such a unit out without a word).
func ReadSource(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return DecodeSource(data), nil
}

// DecodeSource is the UTF-8 text of data when it is UTF-16 with a byte order mark and an even
// number of bytes; any other data is returned unchanged.
func DecodeSource(data []byte) []byte {
	if len(data) < 2 || utf8.Valid(data) {
		return data
	}
	var le bool
	switch {
	case data[0] == 0xff && data[1] == 0xfe:
		le = true
	case data[0] == 0xfe && data[1] == 0xff:
	default:
		return data
	}
	body := data[2:]
	if len(body)%2 != 0 {
		return data
	}
	units := make([]uint16, len(body)/2)
	for i := range units {
		if le {
			units[i] = uint16(body[2*i]) | uint16(body[2*i+1])<<8
		} else {
			units[i] = uint16(body[2*i])<<8 | uint16(body[2*i+1])
		}
	}
	return []byte(string(utf16.Decode(units)))
}
