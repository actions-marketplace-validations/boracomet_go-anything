package goany

import (
	"errors"
	"strings"
	"testing"
)

type counter struct{ n int64 }

var testClasses = map[string]Class{
	"Counter": {
		New: func(a *Args) (any, error) {
			start, err := Arg(a, 0, "start", Int64)
			if err != nil {
				return nil, err
			}
			if start < 0 {
				return nil, errors.New("ValueError: start must not be negative")
			}
			return &counter{start}, nil
		},
		Methods: map[string]Method{"inc": func(o any, a *Args) Answer {
			c := o.(*counter)
			c.n++
			return Return(Int(c.n), nil)
		}},
	},
	"Other": {New: func(*Args) (any, error) { return &counter{}, nil }, Methods: map[string]Method{}},
}

func serve(t *testing.T, request string) string {
	t.Helper()
	return string(ServeAll([]byte(request), map[string]Func{"f": func(*Args) Answer { return Return(Str("fn"), nil) }}, testClasses))
}

func TestObjectsLiveInGoBehindHandles(t *testing.T) {
	live := Live()
	a := serve(t, `{"new":"Counter","args":[5]}`)
	b := serve(t, `{"new":"Counter","args":[0]}`)
	if !strings.HasPrefix(a, `{"handle":`) || a == b {
		t.Fatalf("%s %s", a, b)
	}
	ha, hb := strings.TrimSuffix(strings.TrimPrefix(a, `{"handle":`), "}"), strings.TrimSuffix(strings.TrimPrefix(b, `{"handle":`), "}")
	for want, req := range map[string]string{
		`{"ok":6}`: `{"class":"Counter","method":"inc","handle":` + ha + `,"args":[]}`,
		`{"ok":1}`: `{"class":"Counter","method":"inc","handle":` + hb + `,"args":[]}`,
	} {
		if got := serve(t, req); got != want {
			t.Errorf("%s: %s, want %s", req, got, want)
		}
	}
	if got := serve(t, `{"class":"Counter","method":"inc","handle":`+ha+`,"args":[]}`); got != `{"ok":7}` {
		t.Errorf("state between calls: %s", got)
	}
	if Live() != live+2 || serve(t, `{"live":true}`) != `{"ok":`+itoa(live+2)+`}` {
		t.Fatalf("live %d", Live())
	}
	if got := serve(t, `{"release":`+ha+`}`); got != `{"ok":null}` || Live() != live+1 {
		t.Fatalf("%s %d", got, Live())
	}
	for want, req := range map[string]string{
		"it was released":                     `{"class":"Counter","method":"inc","handle":` + ha + `,"args":[]}`,
		"is a Counter, not a Other":           `{"class":"Other","method":"inc","handle":` + hb + `,"args":[]}`,
		`has no method \"dec\"`:               `{"class":"Counter","method":"dec","handle":` + hb + `,"args":[]}`,
		"needs the handle":                    `{"class":"Counter","method":"inc","args":[]}`,
		`no class \"Nope\"`:                   `{"new":"Nope","args":[]}`,
		"a request names a function":          `{"x":1}`,
		"ValueError: start must not be":       `{"new":"Counter","args":[-1]}`,
		"TypeError: missing argument 'start'": `{"new":"Counter","args":[]}`,
	} {
		if got := serve(t, req); !strings.Contains(got, want) {
			t.Errorf("%s: %s, want %q", req, got, want)
		}
	}
	if got := serve(t, `{"fn":"f","args":[]}`); got != `{"ok":"fn"}` {
		t.Errorf("a function through ServeAll: %s", got)
	}
	if serve(t, `{"release":`+hb+`}`); Live() != live {
		t.Fatalf("live %d after releasing both", Live())
	}
}

func itoa(n int) string { return Int(int64(n)).String() }
