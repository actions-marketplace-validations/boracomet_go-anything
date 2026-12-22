package personaldata

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// Every address, number and key here is made up: the card numbers are the networks' published test
// numbers, and the keys are a repeated pattern.

func kindsIn(text string) []Kind {
	seen := map[Kind]bool{}
	inText(text, seen)
	return ordered(seen)
}

func ordered(seen map[Kind]bool) []Kind {
	var out []Kind
	for _, k := range kinds {
		if seen[k.Kind] {
			out = append(out, k.Kind)
		}
	}
	return out
}

func key(prefix string, n int) string {
	return prefix + strings.Repeat("A1b2C3d4E5", n/10+1)[:n]
}

func TestEachKindIsSeenWherePeopleWriteIt(t *testing.T) {
	for _, c := range []struct {
		kind  Kind
		texts []string
	}{
		{EmailAddress, []string{
			"erika@corp-mail.com", "Erika <erika.m+shop@mail.corp.co.uk>, hello", "mailto:erika@corp.com",
			"https://shop.io/unsubscribe?email=erika@corp.com", "/users/erika%40corp.com",
			`{"email":"ERIKA@CORP.COM"}`, "10001@163.com",
		}},
		{CardNumber, []string{
			"4111111111111111", "card 4111 1111 1111 1111.", "5500-0000-0000-0004,ok",
			"3782 822463 10005", "number=6011111111111117;",
		}},
		{PrivateKey, []string{
			"x\n-----BEGIN PRIVATE " + "KEY-----\nMII", "-----BEGIN RSA PRIVATE " + "KEY-----",
			"-----BEGIN OPENSSH PRIVATE " + "KEY-----", "-----BEGIN ENCRYPTED PRIVATE " + "KEY-----",
		}},
		{AccessKey, []string{
			strings.ToUpper(key("AKIA", 16)), key("ghp_", 36), key("github_pat_", 30),
			"Bearer " + key("sk_live_", 24), key("sk-ant-", 30), key("xoxb-", 20), key("AIza", 35),
		}},
	} {
		for _, text := range c.texts {
			if got := kindsIn(text); !slices.Equal(got, []Kind{c.kind}) {
				t.Errorf("%q: %v, want %s", text, got, c.kind)
			}
		}
	}
}

func TestTextThatOnlyLooksSimilarIsLeftAlone(t *testing.T) {
	for _, text := range []string{
		"user@example.com", "User@Mail.EXAMPLE.org", "a@shop.test", "a@b.com",
		"git@github.com:org/repo.git", "ssh://deploy@host.corp.com/repo",
		"postgres://app:secret@db.corp.com/main", "logo@2x.png", "lodash@4.17.21",
		"pkg@1.0.0-beta.rc", "@scope/name", "a @ b.com",
		"4111111111111112", "4111 1111 1111 1112", "1234567890123452", "1672552800000",
		"4398046511105", "4043406815764702962", "9007199254740993", "id-4111111111111111",
		"0.4111111111111111", "4111111111111111.5", "4111-1111 1111-1111",
		"disk-" + "ant-0123456789012345678901", "sk_test_0123456789012345678901",
		"-----BEGIN PUBLIC KEY-----", "-----BEGIN CERTIFICATE-----", "",
	} {
		if got := kindsIn(text); got != nil {
			t.Errorf("%q: %v, want nothing", text, got)
		}
	}
}

func parse(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestTheWarningNamesThePlaceAndHoldsNoValue(t *testing.T) {
	kwargs, ok := parse(t, `{"to": "ann@corp.com"}`), jsonv.StringValue("ann@corp.com")
	cases := map[int]core.Case{
		7:  {Fn: "send", Args: []jsonv.Value{parse(t, `"erika@corp.com 4111 1111 1111 1111"`)}},
		9:  {Fn: "send", Args: []jsonv.Value{parse(t, `[{"to": ["bob@corp.com"]}]`)}},
		11: {Class: "Card", Ctor: []jsonv.Value{parse(t, `4111111111111111`)}},
		12: {Fn: "notify", Kwargs: &kwargs},
		13: {Fn: "count", Args: []jsonv.Value{parse(t, `{"ann@corp.com": 1}`)}},
		// Only the answer holds one: it is not an input.
		14: {Fn: "owner", Args: []jsonv.Value{parse(t, `"x"`)}, OK: &ok},
	}
	f := Check(cases, Supplied)
	if f == nil || f.Cases != 5 || f.Kinds[EmailAddress] != 4 || f.Kinds[CardNumber] != 2 {
		t.Fatalf("%+v", f)
	}
	for _, want := range []string{
		"5 cases recorded from the inputs you supplied hold", "an email address in 4, a card number in 2",
		"In cases.jsonl: line 7 (send), line 9 (send), line 11 (Card), line 12 (notify), line 13 (count).",
	} {
		if !strings.Contains(f.Warning, want) {
			t.Errorf("no %q in %q", want, f.Warning)
		}
	}
	whole, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"erika", "bob", "ann", "4111", "corp"} {
		if bytes.Contains(whole, []byte(value)) {
			t.Errorf("%q is in %s", value, whole)
		}
	}
	if f := Check(map[int]core.Case{14: cases[14]}, Supplied); f != nil {
		t.Errorf("%+v", f)
	}
	if f := Check(map[int]core.Case{7: cases[7]}, Journal); !strings.HasPrefix(f.Warning, "1 case kept from the journal holds ") {
		t.Errorf("%q", f.Warning)
	}
}

// The committed recordings are full of ids, times and addresses at reserved domains: a check that
// cries wolf on them would teach people to skip the warning. The three that warn hold other
// projects' published files, with their authors' addresses.
func TestTheDemoRecordingsRaiseNoFalseWarning(t *testing.T) {
	root := filepath.Join("..", "..")
	listed, err := exec.Command("git", "-C", root, "ls-files", "-z", "demo").Output()
	if err != nil {
		t.Skipf("not a git checkout: %v", err)
	}
	published := []string{
		"demo/real-world/eslint-go/go/report-go/cases.jsonl",
		"demo/real-world/prettier-go/go/format-go/cases.jsonl",
		"demo/real-world/prettier-go/go/print-doc-go/cases.jsonl",
	}
	files := 0
	for _, name := range strings.Split(string(listed), "\x00") {
		if filepath.Base(name) != core.CasesFile {
			continue
		}
		recorded, err := core.ReadCases(filepath.Join(root, filepath.Dir(name)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		files++
		cases := map[int]core.Case{}
		for i, c := range recorded {
			cases[i+1] = c
		}
		f := Check(cases, Supplied)
		if slices.Contains(published, name) {
			if f == nil || f.Kinds[EmailAddress] != f.Cases || len(f.Kinds) != 1 {
				t.Errorf("%s: %+v, want the authors' addresses", name, f)
			}
			continue
		}
		if f != nil {
			t.Errorf("%s: %s", name, f.Warning)
		}
	}
	if files < 20 {
		t.Fatalf("only %d recordings were read", files)
	}
}

// The lines of an `app record --inputs` file: arguments, stdin, files and request bodies are all
// looked at, places are lines of that file, and the warning holds no value.
func TestTheInputsOfAnAppAreLookedAt(t *testing.T) {
	data := "\uFEFF" + `{"args":["list"]}` + "\n\n" +
		`{"args":["add"],"stdin":"jane.roe@corp-mail.com"}` + "\n" +
		`{"method":"POST","path":"/users","body":"{\"mail\":\"joe@corp-mail.com\"}"}` + "\n" +
		`{"args":["add","a@example.com"]}` + "\n" + `not json` + "\n"
	f := CheckInputs([]byte(data))
	if f == nil || f.Cases != 2 || f.Places[0].Line != 3 || f.Places[1].Line != 4 {
		t.Fatalf("%+v", f)
	}
	if !strings.Contains(f.Warning, "In the --inputs file: line 3, line 4.") || strings.Contains(f.Warning, "corp-mail") {
		t.Errorf("%s", f.Warning)
	}
	if f := CheckInputs([]byte(`{"args":["a@example.com"]}`)); f != nil {
		t.Errorf("%+v", f)
	}
}
