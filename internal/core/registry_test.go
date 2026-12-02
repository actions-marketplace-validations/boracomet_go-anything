package core

import (
	"errors"
	"strings"
	"testing"
)

type part interface{ Name() string }

type namedPart string

func (n namedPart) Name() string { return string(n) }

func panics(t *testing.T, what string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s did not panic", what)
		}
	}()
	f()
}

func TestAnUnregisteredLanguageGetsAnErrorNamingItAndTheStep(t *testing.T) {
	r := NewRegistry[part]("test-unregistered", nil)
	_, err := r.For(LangRuby, nil, "")
	var missing *MissingStep
	if !errors.As(err, &missing) || missing.Lang != LangRuby || missing.Step != "test-unregistered" || !errors.Is(err, ErrNotImplemented) {
		t.Fatalf("%#v", err)
	}
	if err.Error() != "`test-unregistered` is not available for Ruby: no language provides it yet" {
		t.Error(err)
	}
	r.Register(LangPython, namedPart("py"))
	r.Register(LangTS, namedPart("ts"))
	_, err = r.For(LangSwift, nil, "")
	if err.Error() != "`test-unregistered` is not available for Swift: it is available for Python and TypeScript/JavaScript" || !IsMissingStep(err, "test-unregistered") || IsMissingStep(err, StepShadow) {
		t.Error(err)
	}
	if p, err := r.For(LangTS, nil, ""); err != nil || p.Name() != "ts" {
		t.Fatal(p, err)
	}
	if _, ok := r.Lookup(LangRuby); ok || !r.Has(LangPython) {
		t.Error("Lookup or Has")
	}
	if got := r.Languages(); len(got) != 2 || got[0] != LangPython {
		t.Error(got)
	}
	steps := Provides(LangTS)
	found := false
	for _, s := range steps {
		found = found || s == "test-unregistered"
	}
	if !found {
		t.Errorf("Provides(ts) = %v", steps)
	}
}

func TestAStepWordsItsOwnSentenceAndALanguageItsRefusal(t *testing.T) {
	r := NewRegistry[part]("test-shadow", func(l Lang, have []Lang) string {
		return "there is no shadow module for " + l.DisplayName() + "; " + LangList(have) + " have one"
	})
	r.Register(LangTS, namedPart("ts"))
	if _, err := r.For(LangC, nil, ""); err == nil || err.Error() != "there is no shadow module for C; TypeScript/JavaScript have one" {
		t.Error(err)
	}
	r.Refuse(LangPHP, func(m *Manifest, dir string) string {
		return "PHP cannot redefine a function once the original is loaded; require " + dir + "/php/" + m.ModuleName + ".php"
	})
	_, err := r.For(LangPHP, &Manifest{ModuleName: "x_go"}, "/m")
	if !IsMissingStep(err, "test-shadow") || !strings.HasSuffix(err.Error(), "require /m/php/x_go.php") {
		t.Error(err)
	}
	if r.Has(LangPHP) {
		t.Error("a refusing language has the step")
	}
}

func TestRegisteringTwicePanics(t *testing.T) {
	r := NewRegistry[part]("test-twice", nil)
	r.Register(LangPython, namedPart("a"))
	panics(t, "a second Register", func() { r.Register(LangPython, namedPart("b")) })
	panics(t, "Refuse after Register", func() { r.Refuse(LangPython, func(*Manifest, string) string { return "" }) })
	r.Refuse(LangPHP, func(*Manifest, string) string { return "no" })
	panics(t, "Register after Refuse", func() { r.Register(LangPHP, namedPart("c")) })
	panics(t, "a second registry for one step", func() { NewRegistry[part]("test-twice", nil) })
}

func TestLangList(t *testing.T) {
	for want, langs := range map[string][]Lang{
		"no language": nil, "C": {LangC}, "C and Ruby": {LangC, LangRuby}, "Python, Ruby and Java": {LangPython, LangRuby, LangJava},
	} {
		if got := LangList(langs); got != want {
			t.Errorf("%v: %q", langs, got)
		}
	}
}

func TestListsInTheReferencesOrderAndByShortName(t *testing.T) {
	if got := ShortList(InOrder([]Lang{LangPython, LangTS})); got != "TS/JS and Python" {
		t.Error(got)
	}
	if got := ShortList([]Lang{LangPython, LangTS}); got != "Python and TS/JS" {
		t.Error(got)
	}
	if got := InOrder([]Lang{Lang("zz"), LangRust, LangRuby, LangTS}); got[0] != LangTS || got[1] != LangRuby || got[2] != LangRust || got[3] != "zz" {
		t.Error(got)
	}
	if len(Langs) != 11 || Langs[0] != LangTS || Langs[1] != LangPython {
		t.Error(Langs)
	}
}
