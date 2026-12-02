package jsonv

import "testing"

func TestRoundTripKeepsOrderAndNumberText(t *testing.T) {
	for _, src := range []string{
		`{"b":1,"a":2,"b":3}`,
		`[9223372036854775807,1.0,1e-7,-0,0.1,12345678901234567890]`,
		`{"s":"<é😀>\n","n":null,"t":true,"e":[],"o":{}}`,
		`"plain"`,
	} {
		v, err := Parse([]byte(src))
		if err != nil {
			t.Fatalf("Parse(%s): %v", src, err)
		}
		if got := v.String(); got != src {
			t.Errorf("round trip\n got %s\nwant %s", got, src)
		}
	}
}

func TestParseRejectsTrailingDataAndBadInput(t *testing.T) {
	for _, src := range []string{`1 2`, `{"a":}`, ``, `[1,`, `NaN`} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("Parse(%q) succeeded", src)
		}
	}
}

func TestEqual(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{`1`, `1.0`, true},
		{`0`, `-0`, false},
		{`0.0`, `0`, true},
		{`{"a":1,"b":2}`, `{"b":2,"a":1}`, false},
		{`12345678901234567890`, `12345678901234567891`, false},
		{`[1,"x",null]`, `[1,"x",null]`, true},
		{`"1"`, `1`, false},
	}
	for _, c := range cases {
		a, _ := Parse([]byte(c.a))
		b, _ := Parse([]byte(c.b))
		if got := Equal(a, b); got != c.want {
			t.Errorf("Equal(%s, %s) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestGetReturnsLastDuplicate(t *testing.T) {
	v, _ := Parse([]byte(`{"k":1,"k":2}`))
	got, ok := v.Get("k")
	if !ok || got.Literal() != "2" {
		t.Errorf("Get = %v, %v", got, ok)
	}
}

func TestNumberConstructors(t *testing.T) {
	if _, err := NumberLiteral("NaN"); err == nil {
		t.Error("NumberLiteral accepted NaN")
	}
	if _, err := NumberLiteral("1 "); err == nil {
		t.Error("NumberLiteral accepted trailing space")
	}
	v, err := FloatValue(0.1)
	if err != nil || v.Literal() != "0.1" {
		t.Errorf("FloatValue(0.1) = %v, %v", v, err)
	}
	zero := 0.0
	if _, err := FloatValue(zero / zero); err == nil {
		t.Error("FloatValue accepted NaN")
	}
}
