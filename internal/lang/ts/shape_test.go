package ts

import (
	"reflect"
	"testing"
)

func TestParsesShapes(t *testing.T) {
	got := ParseShape("{ readonly key: string, n?: number, kind: 'a' | 'b' }")
	want := Shape{Kind: ShapeObject, Props: []ShapeProp{
		{"key", false, Shape{Kind: ShapeStr}},
		{"n", true, Shape{Kind: ShapeNum}},
		{"kind", false, Shape{Kind: ShapeUnion, Items: []Shape{{Kind: ShapeLitStr, Str: "a"}, {Kind: ShapeLitStr, Str: "b"}}}},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if got, want := ParseShape("readonly string[]"), (Shape{Kind: ShapeArray, Items: []Shape{{Kind: ShapeStr}}}); !reflect.DeepEqual(got, want) {
		t.Errorf("array %+v", got)
	}
	got = ParseShape("Record<string, Leaf>")
	want = Shape{Kind: ShapeRef, Str: "Record", Items: []Shape{{Kind: ShapeStr}, {Kind: ShapeRef, Str: "Leaf"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("record %+v", got)
	}
	got = ParseShape("{ [k: string]: number }")
	num := Shape{Kind: ShapeNum}
	if want := (Shape{Kind: ShapeObject, Index: &num}); !reflect.DeepEqual(got, want) {
		t.Errorf("index %+v", got)
	}
}

func TestResolvesNamedTypes(t *testing.T) {
	types := localTypes("m.ts", "export interface Range { readonly start: number\n readonly end: number }\nexport type Leaf = string | null\n")
	got := ResolveShape("Range", nil, types)
	want := Shape{Kind: ShapeObject, Props: []ShapeProp{{"start", false, Shape{Kind: ShapeNum}}, {"end", false, Shape{Kind: ShapeNum}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Range %+v", got)
	}
	if got, want := ResolveShape("Leaf", nil, types), (Shape{Kind: ShapeUnion, Items: []Shape{{Kind: ShapeStr}, {Kind: ShapeNull}}}); !reflect.DeepEqual(got, want) {
		t.Errorf("Leaf %+v", got)
	}
	got = ResolveShape("Partial", []Shape{ParseShape("{ a: string }")}, types)
	if want := (Shape{Kind: ShapeObject, Props: []ShapeProp{{"a", true, Shape{Kind: ShapeStr}}}}); !reflect.DeepEqual(got, want) {
		t.Errorf("Partial %+v", got)
	}
}
