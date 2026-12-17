package delivery

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// Upstream 6.1.0 #2111: `result` keeps the spaces of a JSON pointer, so `/name ` selects the key
// with a trailing space and not the key `name`.
func TestGapResultPointerKeepsItsSpaces(t *testing.T) {
	dir := scratch(t)
	v, err := jsonv.Parse([]byte(`{"name":"plain","name ":"spaced"}`))
	if err != nil {
		t.Fatal(err)
	}
	id := kept(t, dir, v)
	got, err := SelectIn(dir, Selection{ID: id, Pointer: "/name "}, budget(DefaultBudgetBytes))
	if err != nil {
		t.Fatal(err)
	}
	if s := got.String(); !strings.Contains(s, `"spaced"`) || strings.Contains(s, `"plain"`) {
		t.Errorf("%s", s)
	}
}
