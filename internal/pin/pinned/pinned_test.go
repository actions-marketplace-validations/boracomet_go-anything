package pinned

import (
	"math"
	"testing"
	"time"
)

func mulberry32(seed uint32, n int) []uint32 {
	state := seed
	out := make([]uint32, n)
	for i := range out {
		state += 0x6D2B79F5
		t := (state ^ (state >> 15)) * (state | 1)
		t ^= t + (t^(t>>7))*(t|61)
		out[i] = t ^ (t >> 14)
	}
	return out
}

// os.Setenv in a cgo program also sets the C library's environment, which is what the drivers
// change and the helper reads.
func TestTheGeneratorIsMulberry32AndRestartsWhenTheCaseChanges(t *testing.T) {
	t.Setenv(EnvSeed, "7")
	t.Setenv(EnvCase, "0")
	want := mulberry32(7, 3)
	for i, w := range want {
		if got := NextU32(); got != w {
			t.Fatalf("draw %d: %d, want %d", i, got, w)
		}
	}
	t.Setenv(EnvCase, "1")
	if got := NextU32(); got != want[0] {
		t.Errorf("not restarted at the next case: %d", got)
	}
	if got := NextU32(); got != want[1] {
		t.Errorf("restarted within a case: %d", got)
	}
}

func TestTheClockIsPinnedOnlyWhileTheVariableIsSet(t *testing.T) {
	t.Setenv(EnvNowMs, "1700000000123")
	if NowMs() != 1700000000123 || NowSecs() != 1700000000.123 {
		t.Errorf("%v %v", NowMs(), NowSecs())
	}
	t.Setenv(EnvNowMs, "")
	if d := math.Abs(NowMs() - float64(time.Now().UnixMilli())); d > 5000 {
		t.Errorf("unpinned clock off by %vms", d)
	}
}

func TestGetrandbitsAndRandbelowFollowCPython(t *testing.T) {
	t.Setenv(EnvSeed, "3")
	t.Setenv(EnvCase, "a")
	w := mulberry32(3, 6)
	if got := Getrandbits(5); got != uint64(w[0]>>27) {
		t.Errorf("5 bits: %d", got)
	}
	t.Setenv(EnvCase, "b")
	if got := Getrandbits(40); got != uint64(w[0])|uint64(w[1]>>24)<<32 {
		t.Errorf("40 bits: %d", got)
	}
	t.Setenv(EnvCase, "c")
	if got := Getrandbits(100); got != uint64(w[0])|uint64(w[1])<<32 || NextU32() != w[4] {
		t.Errorf("100 bits: %d, and the draws after it moved", got)
	}
	if Getrandbits(0) != 0 || Randbelow(0) != 0 {
		t.Error("zero")
	}
	for range 100 {
		if r := Randbelow(6); r >= 6 {
			t.Fatalf("Randbelow(6) = %d", r)
		}
	}
	if r := Random(); r < 0 || r >= 1 {
		t.Errorf("Random() = %v", r)
	}
}
