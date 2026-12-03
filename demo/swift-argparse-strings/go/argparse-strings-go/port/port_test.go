package port

import "testing"

func TestEditDistance(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int64
	}{{"kitten", "sitting", 3}, {"bar", "baz", 1}, {"", "abc", 3}, {"same", "same", 0}, {"é", "é", 0}, {"👍🏽", "👍", 1}} {
		if got, err := EditDistance(c.a, c.b); err != nil || got != c.want {
			t.Errorf("EditDistance(%q, %q) = %d, %v; want %d", c.a, c.b, got, err, c.want)
		}
	}
}

func TestConvertedToSnakeCase(t *testing.T) {
	for in, want := range map[string]string{"myProperty": "my_property", "myURLProperty": "my_url_property", "": "", "URLSession": "url_session"} {
		if got, err := ConvertedToSnakeCase(in, "_"); err != nil || got != want {
			t.Errorf("ConvertedToSnakeCase(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if got, _ := ConvertedToSnakeCase("myURLProperty", "-"); got != "my-url-property" {
		t.Errorf("with a dash: %q", got)
	}
}

func TestWrapped(t *testing.T) {
	if got, err := Wrapped("hello world this is a test", 10, 0); err != nil || got != "hello\nworld\nthis is a\ntest" {
		t.Errorf("Wrapped = %q, %v", got, err)
	}
	if got, _ := Wrapped("hello world", 8, 2); got != "  hello\n  world" {
		t.Errorf("with an indent: %q", got)
	}
}

func TestPrefixAndIndent(t *testing.T) {
	for in, want := range map[string]string{"hello": "my-hello", "hello_there": "my_hello_there", "hello-there": "my-hello-there", "helloThere": "myHelloThere"} {
		if got, err := AddingPrefixWithAutodetectedStyle(in, "my"); err != nil || got != want {
			t.Errorf("AddingPrefix(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if got, _ := IndentingEachLine("a\n\nb", 2); got != "  a\n\n  b" {
		t.Errorf("IndentingEachLine = %q", got)
	}
	if got, _ := HangingIndentingEachLine("a\nb\nc", 2); got != "a\n  b\n  c" {
		t.Errorf("HangingIndentingEachLine = %q", got)
	}
}
