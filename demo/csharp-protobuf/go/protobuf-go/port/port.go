// Package port is the Go port of `src/Google.Protobuf/CodedOutputStream.ComputeSize.cs` (C#).
//
// Google.Protobuf (protobuf v36.2), Copyright 2008 Google Inc., BSD-3-Clause: see LICENSE in
// demo/csharp-protobuf. The parameters are int64 because the bridge carries every C# integer as
// one; the C# wrapper only ever passes values of the original parameter type (`int`, `uint` or
// `long`), so each is cast back to that width first.
package port

import (
	"errors"
	"unicode/utf16"

	"protobuf_go/goany"
)

const (
	littleEndian64Size = 8
	littleEndian32Size = 4
	doubleSize         = littleEndian64Size
	floatSize          = littleEndian32Size
	boolSize           = 1
)

func rawVarint32Size(value uint32) int64 {
	for n := 1; n < 5; n++ {
		if value&(0xffffffff<<(7*n)) == 0 {
			return int64(n)
		}
	}
	return 5
}

func rawVarint64Size(value uint64) int64 {
	for n := 1; n < 10; n++ {
		if value&(0xffffffffffffffff<<(7*n)) == 0 {
			return int64(n)
		}
	}
	return 10
}

func ComputeDoubleSize(value float64) (int64, error) { return doubleSize, nil }

func ComputeFloatSize(value float64) (int64, error) { return floatSize, nil }

func ComputeInt64Size(value int64) (int64, error) { return rawVarint64Size(uint64(value)), nil }

func ComputeInt32Size(value int64) (int64, error) {
	if int32(value) >= 0 {
		return rawVarint32Size(uint32(value)), nil
	}
	// Must sign-extend.
	return 10, nil
}

func ComputeFixed32Size(value int64) (int64, error) { return littleEndian32Size, nil }

func ComputeBoolSize(value bool) (int64, error) { return boolSize, nil }

// utf8Count is Encoding.UTF8.GetByteCount over UTF-16 units: utf16.Decode replaces a lone
// surrogate by U+FFFD, three bytes, as .NET's encoder does.
func utf8Count(units []uint16) int64 { return int64(len(string(utf16.Decode(units)))) }

// ComputeStringSize takes the string as the wire sends it: a JSON string, or {"$utf16": [...]}
// when it holds a lone surrogate, which a Go string cannot.
func ComputeStringSize(value goany.Value) (int64, error) {
	if value.IsNull() {
		return 0, errors.New("System.ArgumentNullException: Value cannot be null. (Parameter 'chars')")
	}
	var units []uint16
	if s, ok := value.AsString(); ok {
		units = utf16.Encode([]rune(s))
	} else if marker, ok := value.Get("$utf16"); ok {
		for _, u := range marker.Items() {
			n, ok := u.AsInt()
			if !ok {
				return 0, errors.New("TypeError: expected UTF-16 code units in $utf16")
			}
			units = append(units, uint16(n))
		}
	} else {
		return 0, errors.New("TypeError: expected a string")
	}
	size := utf8Count(units)
	return rawVarint32Size(uint32(int32(size))) + size, nil
}

func ComputeUInt32Size(value int64) (int64, error) { return rawVarint32Size(uint32(value)), nil }

func ComputeEnumSize(value int64) (int64, error) {
	// Currently just a pass-through, but it's nice to separate it logically.
	return ComputeInt32Size(value)
}

func ComputeSFixed32Size(value int64) (int64, error) { return littleEndian32Size, nil }

func ComputeSFixed64Size(value int64) (int64, error) { return littleEndian64Size, nil }

func ComputeSInt32Size(value int64) (int64, error) {
	n := int32(value)
	return rawVarint32Size(uint32((n << 1) ^ (n >> 31))), nil
}

func ComputeSInt64Size(value int64) (int64, error) {
	return rawVarint64Size(uint64((value << 1) ^ (value >> 63))), nil
}

func ComputeLengthSize(length int64) (int64, error) {
	return rawVarint32Size(uint32(int32(length))), nil
}

func ComputeRawVarint32Size(value int64) (int64, error) { return rawVarint32Size(uint32(value)), nil }

func ComputeTagSize(fieldNumber int64) (int64, error) {
	return rawVarint32Size(uint32(int32(fieldNumber) << 3)), nil
}
