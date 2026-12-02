package port

import "testing"

func TestShout(t *testing.T) {
	got, err := Shout("hello")
	if err != nil || got != "hello!" {
		t.Errorf("Shout(hello) = %q, %v", got, err)
	}
	if _, err := Shout(""); err == nil {
		t.Error("Shout of the empty string must fail")
	}
}

func TestGrade(t *testing.T) {
	for score, want := range map[int64]string{95: "excellent result", 75: "passing result", 10: "failing result"} {
		got, err := Grade(score)
		if err != nil || got != want {
			t.Errorf("Grade(%d) = %q, %v; want %q", score, got, err, want)
		}
	}
	if _, err := Grade(-1); err == nil {
		t.Error("Grade of a negative score must fail")
	}
}

func TestHalf(t *testing.T) {
	if got, err := Half(5); err != nil || got != 2.5 {
		t.Errorf("Half(5) = %v, %v", got, err)
	}
}
