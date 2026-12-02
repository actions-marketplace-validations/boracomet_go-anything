// Package pinned is the clock and random numbers the original saw while go-anything recorded it.
//
// Written by `go-anything record --pin-clock` into the port module as pinned/pinned.go. Import it
// from port/port.go as "<module>/pinned", then call pinned.NowMs() or pinned.NowSecs() where the
// original reads the clock and pinned.Random() where it draws a random number. While `record`,
// `diff`, `fuzz` and `gate` run, the clock is fixed at GO_ANYTHING_NOW_MS (time zone UTC) and the
// numbers come from mulberry32 seeded with GO_ANYTHING_SEED, restarted at every case (the drivers
// change GO_ANYTHING_CASE between cases). Without those variables (in production) the real clock
// and a clock seed are used.
//
// The variables are read with the C library's getenv: the drivers change GO_ANYTHING_CASE after
// this library is loaded, and Go's own os.Getenv keeps the environment the process started with.
//
// The generator, as the drivers run it, on wrapping uint32 arithmetic:
//
//	state = state + 0x6D2B79F5
//	t = (state ^ (state >> 15)) * (state | 1)
//	t = t ^ (t + (t ^ (t >> 7)) * (t | 61))
//	next = t ^ (t >> 14)
//
// JS Math.random() and Python random.random() are next / 2^32. Python's getrandbits(k) is
// next >> (32 - k) up to 32 bits and fills wider values 32 bits at a time from the low end;
// randint, choice, shuffle and the other `random` functions are CPython's own on top of those
// two, drawing indexes with Randbelow (for n up to 2^64). random.seed() does nothing while pinned. Date.now(),
// new Date() and Date() read NowMs; time.time(), datetime.now(), datetime.utcnow() and
// date.today() read NowSecs.
package pinned

/*
#include <stdlib.h>
*/
import "C"

import (
	"math"
	"math/bits"
	"strconv"
	"sync"
	"time"
	"unsafe"
)

// The variables the drivers set.
const (
	EnvNowMs = "GO_ANYTHING_NOW_MS"
	EnvSeed  = "GO_ANYTHING_SEED"
	EnvCase  = "GO_ANYTHING_CASE"
)

func getenv(name string) (string, bool) {
	key := C.CString(name)
	defer C.free(unsafe.Pointer(key))
	v := C.getenv(key)
	if v == nil {
		return "", false
	}
	return C.GoString(v), true
}

func intVar(name string) (int64, bool) {
	s, ok := getenv(name)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

func realMs() float64 { return float64(time.Now().UnixNano()) / 1e6 }

// NowMs is milliseconds since the Unix epoch, like JS Date.now().
func NowMs() float64 {
	if ms, ok := intVar(EnvNowMs); ok {
		return float64(ms)
	}
	return math.Floor(realMs())
}

// NowSecs is seconds since the Unix epoch, like Python time.time().
func NowSecs() float64 {
	if ms, ok := intVar(EnvNowMs); ok {
		return float64(ms) / 1000
	}
	return realMs() / 1000
}

var generator struct {
	sync.Mutex
	started  bool
	lastCase string
	hadCase  bool
	state    uint32
}

// NextU32 is the next 32 random bits.
func NextU32() uint32 {
	seedText, hasSeed := getenv(EnvSeed)
	seed, err := strconv.ParseUint(seedText, 10, 32)
	hasSeed = hasSeed && err == nil
	caseText, hasCase := getenv(EnvCase)
	g := &generator
	g.Lock()
	defer g.Unlock()
	if !g.started || (hasSeed && (caseText != g.lastCase || hasCase != g.hadCase)) {
		if hasSeed {
			g.state = uint32(seed)
		} else {
			g.state = uint32(math.Float64bits(realMs()))
		}
	}
	g.started, g.lastCase, g.hadCase = true, caseText, hasCase
	g.state += 0x6D2B79F5
	s := g.state
	t := (s ^ (s >> 15)) * (s | 1)
	t ^= t + (t^(t>>7))*(t|61)
	return t ^ (t >> 14)
}

// Random is a float in [0, 1), like JS Math.random() and Python random.random().
func Random() float64 { return float64(NextU32()) / 4294967296 }

// Getrandbits is Python's random.getrandbits(k). Above 64 bits it is the low 64 bits of
// Python's value, drawing as many numbers as Python does, so the draws after it stay the same.
func Getrandbits(k uint) uint64 {
	var out uint64
	for shift := uint(0); k > 0; shift += 32 {
		r := NextU32()
		if k < 32 {
			r >>= 32 - k
		}
		if shift < 64 {
			out |= uint64(r) << shift
		}
		if k < 32 {
			break
		}
		k -= 32
	}
	return out
}

// Randbelow is CPython's Random._randbelow(n): an integer in [0, n), as randint, randrange,
// choice and shuffle draw them.
func Randbelow(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	k := uint(bits.Len64(n))
	for {
		if r := Getrandbits(k); r < n {
			return r
		}
	}
}
