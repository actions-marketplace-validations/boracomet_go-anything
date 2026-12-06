package java

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/syntax"
)

// The tests of rust-anything's `lang/java.rs`, on this plugin.

func byName(t *testing.T, fns []lang.Fn, name string) lang.Fn {
	t.Helper()
	for _, f := range fns {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no %s in %+v", name, fns)
	return lang.Fn{}
}

func TestACStyleArrayParameterKeepsItsDimensions(t *testing.T) {
	src := "package acme;\npublic class Stats {\n    public static int sum(int values[]) { return 0; }\n    public static int plain(int[] values) { return 0; }\n    public static int grid(int rows[][]) { return 0; }\n    public static int tabbed(int xs[\t]) { return 0; }\n}\n"
	fns := FileExports("acme/Stats.java", []byte(src))
	var got [][2]string
	for _, f := range fns {
		got = append(got, [2]string{f.Name, f.Params[0].TSType})
	}
	want := [][2]string{{"sum", "int[]"}, {"plain", "int[]"}, {"grid", "int[][]"}, {"tabbed", "int[]"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	if d := Decls([]byte(src)); d[0].Types[0] != "int[]" || d[2].Types[0] != "int[][]" {
		t.Fatalf("%+v", d)
	}
}

func TestBoundedExtendsWildcardsMapInParamsAndStayRefusedInReturns(t *testing.T) {
	for _, ty := range []string{"List<? extends CharSequence>", "List<? extends Number>"} {
		_, why := ToTS(ty)
		if !strings.Contains(why, "wildcard") || strings.Contains(why, "uses the class") {
			t.Errorf("%s: %s", ty, why)
		}
	}
	for _, f := range []func(string) (string, string){ToTS, ToTSParam} {
		if _, why := f("List<? super String>"); !strings.Contains(why, "? super String") {
			t.Error(why)
		}
		if _, why := f("List<?>"); !strings.Contains(why, "values of any type") {
			t.Error(why)
		}
	}
	for ty, want := range map[string]string{
		"List<? extends CharSequence>":                  "string[]",
		"Map<String, ? extends Integer>":                "Record<string, int>",
		"Map<? extends CharSequence, ? extends Double>": "Record<string, number>",
		"Optional<? extends String>":                    "string | undefined",
		"List<? extends List<? extends CharSequence>>":  "string[][]",
	} {
		if got, why := ToTSParam(ty); got != want {
			t.Errorf("%s: %q %s", ty, got, why)
		}
	}
	if _, why := ToTSParam("List<? extends Number>"); why != "uses the class `Number`" {
		t.Error(why)
	}
	if _, why := ToTSParam("List<? extends Object>"); !strings.Contains(why, "values of any type") {
		t.Error(why)
	}
}

func TestExportsAcceptExtendsWildcardsInParametersOnly(t *testing.T) {
	src := `package acme;
import java.util.List;
import java.util.Map;
import java.util.Optional;
public class Totals {
    public static int count(List<? extends CharSequence> xs) { return xs.size(); }
    public static int lookup(Map<String, ? extends Integer> m, Optional<? extends CharSequence> k) { return m.size(); }
    public static double total(List<? extends Number> xs) { return 0.0; }
    public static List<? extends CharSequence> echo(List<? extends CharSequence> xs) { return xs; }
    public static void add(List<? super String> xs) {}
    public static int anyLen(List<?> xs) { return xs.size(); }
}
`
	fns := FileExports("acme/Totals.java", []byte(src))
	if c := byName(t, fns, "count"); c.Blocker != "" || c.Params[0].TSType != "string[]" {
		t.Errorf("%+v", c)
	}
	if l := byName(t, fns, "lookup"); l.Blocker != "" || l.Params[0].TSType != "Record<string, int>" || l.Params[1].TSType != "string | undefined" {
		t.Errorf("%+v", l)
	}
	for name, want := range map[string]string{
		"total": "uses the class `Number`",
		"echo":  "uses a wildcard `? extends CharSequence`",
		"add":   "uses a wildcard `? super String`",
	} {
		if got := byName(t, fns, name).Blocker; got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if b := byName(t, fns, "anyLen").Blocker; !strings.Contains(b, "values of any type") {
		t.Error(b)
	}
	if d := Decls([]byte(src)); d[0].Types[0] != "List<? extends CharSequence>" {
		t.Errorf("%+v", d[0])
	}
}

func TestAHashCollectionWithAQualifiedTypeArgumentIsFound(t *testing.T) {
	for _, creation := range []string{"new HashMap<String, java.lang.Integer>()", "new java.util.HashMap<>()", "new java.util.HashSet<java.util.List<String>>()"} {
		facts := scan("package a;\npublic class A {\n  void f() { Object m = " + creation + "; }\n}\n")
		if len(facts.Risks[risks.UnorderedIteration]) == 0 {
			t.Errorf("%s: %v", creation, facts.Risks)
		}
	}
	if facts := scan("package a;\npublic class A {\n  void f() { Object m = new TreeMap<String, java.lang.Integer>(); }\n}\n"); len(facts.Risks[risks.UnorderedIteration]) != 0 {
		t.Error(facts.Risks)
	}
}

func TestOnlyAClassAccessorOrAChangingStaticFieldReadsAppState(t *testing.T) {
	source := "package a;\n" +
		"public class Cache {\n" +
		"private static int hits;\n" +
		"private static final int SIZE = 4;\n" +
		"public static int size(Holder holder) { return holder.instance().size() + SIZE; }\n" +
		"public static int name() { return Registry.getInstanceName().length(); }\n" +
		"public static int other(Cache cache) { return cache.hits; }\n" +
		"public static int lambda(int[] xs) { return java.util.Arrays.stream(xs).map(hits -> hits + 1).sum(); }\n" +
		"public static int bump() { hits = hits + 1; return 0; }\n" +
		"public static int own() { return getInstance().size(); }\n" +
		"}\n"
	fns := FileExports("src/a/Cache.java", []byte(source))
	appState := func(name string) string {
		b := byName(t, fns, name).Blocker
		if strings.HasPrefix(b, "reads app state") {
			return b
		}
		return ""
	}
	for _, name := range []string{"size", "name", "other", "lambda"} {
		if got := appState(name); got != "" {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := appState("bump"); got != "reads app state (the static field `hits`)" {
		t.Error(got)
	}
	if got := appState("own"); got != "reads app state (`Cache.getInstance`)" {
		t.Error(got)
	}
	if got := scan(source).Risks[risks.AppState]; !reflect.DeepEqual(got, []int{3, 10}) {
		t.Error(got)
	}
}

func TestAMethodThatReadsTheClockOrTheDefaultLocaleStaysInJava(t *testing.T) {
	source := "package a;\n" +
		"public class Clock {\n" +
		"public static long stamps() { return System.currentTimeMillis(); }\n" +
		"public static String upper(String s) { return s.toUpperCase(Locale.getDefault()); }\n" +
		"public static long plain() { return 1L; }\n" +
		"}\n"
	fns := FileExports("src/a/Clock.java", []byte(source))
	if got := byName(t, fns, "stamps").Blocker; got != "reads the clock (`System.currentTimeMillis`)" {
		t.Error(got)
	}
	if got := byName(t, fns, "upper").Blocker; got != "reads the default locale (`Locale.getDefault`)" {
		t.Error(got)
	}
	if got := byName(t, fns, "plain").Blocker; got != "" {
		t.Error(got)
	}
}

func TestAMethodThatTouchesAStaticMutableFieldStaysInJava(t *testing.T) {
	source := "package a;\n" +
		"public class Counter {\n" +
		"public static final int LIMIT = 3;\n" +
		"static int calls = 0;\n" +
		"public static int bump() { calls = calls + 1; return calls; }\n" +
		"public static void reset() { Counter.calls++; }\n" +
		"public static int plain(int calls) { return calls + LIMIT; }\n" +
		"}\n"
	fns := FileExports("src/a/Counter.java", []byte(source))
	for _, name := range []string{"bump", "reset"} {
		if got := byName(t, fns, name).Blocker; got != "reads app state (the static field `calls`)" {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := byName(t, fns, "plain").Blocker; got != "" {
		t.Error("a parameter of the same name shadows the field, and a `final` field is not state: " + got)
	}
}

func TestMapsTypes(t *testing.T) {
	for ty, want := range map[string]string{"List<String>": "string[]", "Map<String, List<Integer>>": "Record<string, int[]>", "double[]": "number[]"} {
		if got, why := ToTS(ty); got != want {
			t.Errorf("%s: %q %s", ty, got, why)
		}
	}
	if _, why := ToTS("Point"); why == "" {
		t.Error("Point crossed")
	}
}

func TestFindsPublicStaticMethods(t *testing.T) {
	src := "package com.example.text;\nimport java.util.List;\npublic final class Strings {\n" +
		"private Strings() {}\n" +
		"public static String slugify(String text, int max) { return text; }\n" +
		"public static List<String> words(final String text) { return null; }\n" +
		"public static <T> T id(T x) { return x; }\n" +
		"static int hidden() { return 1; }\n" +
		"public int instance() { return 1; }\n}\n"
	fns := FileExports("src/main/java/com/example/text/Strings.java", []byte(src))
	var names []string
	for _, f := range fns {
		names = append(names, f.Name)
	}
	if !reflect.DeepEqual(names, []string{"slugify", "words", "id"}) || fns[0].Params[1].TSType != "int" || fns[1].Returns != "string[]" || fns[2].Blocker == "" {
		t.Fatalf("%+v", fns)
	}
	if d := Decls([]byte(src)); d[0].Class != "com.example.text.Strings" || d[0].Name != "slugify" || d[1].Types[0] != "final String" && d[1].Types[0] != "String" {
		t.Fatalf("%+v", d)
	}
}

func TestEveryOverloadOfANameIsBlocked(t *testing.T) {
	src := "package com.example;\npublic final class Nums {\n" +
		"public static int add(int a, int b) { return a + b; }\n" +
		"public static double add(double a, double b) { return a + b; }\n" +
		"public static int one() { return 1; }\n}\n"
	var got []string
	for _, f := range FileExports("src/main/java/com/example/Nums.java", []byte(src)) {
		got = append(got, f.Name+":"+map[bool]string{true: "kept", false: "ported"}[f.Blocker != ""])
	}
	if !reflect.DeepEqual(got, []string{"add:kept", "add:kept", "one:ported"}) {
		t.Fatal(got)
	}
}

func TestOrderedSetsBridgeAndUnorderedSetsExplainWhy(t *testing.T) {
	for _, ty := range []string{"SortedSet<String>", "NavigableSet<String>", "TreeSet<String>", "LinkedHashSet<String>", "java.util.TreeSet<String>", "SortedSet<? extends CharSequence>"} {
		if got, why := ToTSParam(ty); got != "string[]" {
			t.Errorf("%s: %q %s", ty, got, why)
		}
	}
	if got, _ := ToTS("TreeSet<Integer>"); got != "int[]" {
		t.Error(got)
	}
	if got, _ := ToTS("LinkedHashSet<Double>"); got != "number[]" {
		t.Error(got)
	}
	if _, why := ToTS("TreeSet"); why != "raw `TreeSet`" {
		t.Error(why)
	}
	for ty, want := range map[string]string{"Set<String>": "uses `Set`, an unordered collection", "HashSet<String>": "uses `HashSet`, an unordered collection", "java.util.Set<Integer>": "uses `Set`, an unordered collection"} {
		_, a := ToTS(ty)
		_, b := ToTSParam(ty)
		if a != want || b != want {
			t.Errorf("%s: %q %q", ty, a, b)
		}
	}
	for _, ty := range []string{"com.acme.Set", "acme.util.TreeSet<String>"} {
		if _, why := ToTS(ty); !strings.HasPrefix(why, "uses the class") {
			t.Errorf("%s: %s", ty, why)
		}
	}
	if _, why := ToTSParam("List<Set<String>>"); !strings.Contains(why, "unordered collection") {
		t.Error(why)
	}
}

func TestAStrippedKeywordNeedsWhitespaceAfterIt(t *testing.T) {
	for _, c := range []struct {
		s, kw, want string
		ok          bool
	}{
		{"static int x", "static", "int x", true}, {"static\tint x", "static", "int x", true},
		{"static  int x", "static", "int x", true}, {"final List<String> xs", "final", "List<String> xs", true},
		{"statical", "static", "", false}, {"finalize", "final", "", false}, {"static", "static", "", false}, {"int x", "static", "", false},
	} {
		if got, ok := stripKW(c.s, c.kw); got != c.want || ok != c.ok {
			t.Errorf("%q: %q %v", c.s, got, ok)
		}
	}
}

func TestOnlyAnUnqualifiedOrJavaUtilSetIsTheJDKs(t *testing.T) {
	for _, q := range []string{"Set", "TreeSet", "java.util.Set", "java.util.TreeSet"} {
		if !jdkSet(q) {
			t.Error(q)
		}
	}
	for _, q := range []string{"com.example.Set", "com.google.common.collect.ImmutableSet", "acme.util.TreeSet"} {
		if jdkSet(q) {
			t.Error(q)
		}
	}
}

func TestAPackageLineNamesTheDottedPackage(t *testing.T) {
	for src, want := range map[string]string{
		"package a.b.c;\n\npublic class C {}\n":                              "a.b.c",
		"package acme;\nclass C {}\n":                                        "acme",
		"// header\n/* block */\npackage a.b;\nclass C {}\n":                 "a.b",
		"public class C {}\n":                                                "",
		"package com. /* package comment */ measured; // trailing comment\n": "com.measured",
	} {
		tree, err := syntax.Parse(syntax.Java, []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if got := PackageName(tree.Root(), []byte(src)); got != want {
			t.Errorf("%q: %q", src, got)
		}
		tree.Close()
	}
}

func TestDependenciesOfAPomAndAGradleBuild(t *testing.T) {
	pom := `<project><dependencies>
<dependency><groupId>com.google.guava</groupId><artifactId>guava</artifactId></dependency>
<!-- <dependency><groupId>x</groupId><artifactId>gone</artifactId></dependency> -->
<dependency><groupId>org.junit.jupiter</groupId><artifactId>junit-jupiter</artifactId><scope>test</scope></dependency>
</dependencies></project>`
	deps, dev := Dependencies(pom)
	if !reflect.DeepEqual(deps, []string{"com.google.guava:guava"}) || !reflect.DeepEqual(dev, []string{"org.junit.jupiter:junit-jupiter"}) {
		t.Fatal(deps, dev)
	}
	gradle := "dependencies {\n  implementation(\"org.apache.commons:commons-lang3:3.14.0\")\n  // implementation 'a:b:1'\n  testImplementation 'junit:junit:4.13'\n}\n"
	deps, dev = Dependencies(gradle)
	if !reflect.DeepEqual(deps, []string{"org.apache.commons:commons-lang3"}) || !reflect.DeepEqual(dev, []string{"junit:junit"}) {
		t.Fatal(deps, dev)
	}
}

// A Spring Boot pom names its parent's artifact first: the project's own name is the one after it.
func TestThePomNameIsTheProjectsNotItsParents(t *testing.T) {
	for pom, want := range map[string]string{
		"<project><parent><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-parent</artifactId><version>3.3.4</version></parent><groupId>com.example</groupId><artifactId>notes</artifactId></project>": "notes",
		"<project><!-- <artifactId>old</artifactId> --><artifactId> textkit </artifactId><dependencies><dependency><artifactId>guava</artifactId></dependency></dependencies></project>":                                         "textkit",
		"<project><dependencies><dependency><artifactId>guava</artifactId></dependency></dependencies></project>":                                                                                                                "",
	} {
		got, ok := PomArtifact(pom)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v, want %q", pom, got, ok, want)
		}
	}
}

// The reference's fixture: a Maven module, its package a unit, `now` kept for the clock, and the
// methods that change their arguments or print found.
func TestTheFixtureUnit(t *testing.T) {
	root := filepath.Join("..", "..", "..", "testdata", "fixtures", "java")
	ws, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(ws.Packages) != 1 || ws.Packages[0].Name != "textkit" || ws.Packages[0].SrcRoot != "src/main/java" || !reflect.DeepEqual(ws.Packages[0].DevDeps, []string{"org.junit.jupiter:junit-jupiter"}) {
		t.Fatalf("%+v", ws.Packages)
	}
	ux, err := Plugin{}.Exports(root, "src/main/java/com/example/text/")
	if err != nil {
		t.Fatal(err)
	}
	if len(ux.Exports) != 13 || len(ux.Kept) != 1 || ux.Kept[0].Name != "now" {
		t.Fatalf("%+v %+v", ux.Exports, ux.Kept)
	}
	for _, e := range ux.Exports {
		switch e.Name {
		case "exclaimAll", "sortAndSum":
			if len(e.Mutates) != 1 {
				t.Errorf("%s: %+v", e.Name, e)
			}
		case "shout":
			if !e.Prints {
				t.Errorf("%+v", e)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(root, "pom.xml")); err != nil || (Plugin{}).Detect(root) != 1_000_000 {
		t.Fatal("a pom.xml with .java sources is Java")
	}
}

func TestStandardErrorAndTheEnvironmentKeepAMethod(t *testing.T) {
	src := "package a;\npublic class P {\n" +
		"public static int warn(String s) { System.err.println(s); return 1; }\n" +
		"public static int home(String s) { return System.getenv(\"HOME\").length(); }\n" +
		"public static int say(String s) { System.out.println(s); return 1; }\n" +
		"public static int doc(String s) { /* System.err.println(s) */ return 1; }\n}\n"
	fns := FileExports("a/P.java", []byte(src))
	if b := byName(t, fns, "warn").Blocker; b != "prints (`System.err`): the recording only compares return values, not output" {
		t.Error(b)
	}
	if b := byName(t, fns, "home").Blocker; !strings.HasPrefix(b, "reads the environment (`System.getenv`)") {
		t.Error(b)
	}
	if f := byName(t, fns, "say"); f.Blocker != "" || !f.Prints {
		t.Errorf("%+v", f)
	}
	if f := byName(t, fns, "doc"); f.Blocker != "" || f.Prints {
		t.Errorf("%+v", f)
	}
}

// rust-anything src/lang/java.rs `a_set_or_map_factory_and_an_unordered_collector_are_found`.
func TestASetOrMapFactoryAndAnUnorderedCollectorAreFound(t *testing.T) {
	for _, call := range []string{
		`Set.of("a")`, "Set.copyOf(xs)", `Map.of("a", 1)`, `Map.ofEntries(Map.entry("a", 1))`, "Map.copyOf(m)",
		`java.util.Set.of("a")`, `java.util.Map.of("a", 1)`, "xs.stream().collect(Collectors.toSet())",
		"xs.stream().collect(Collectors.toMap(x -> x, x -> 1))", "xs.stream().collect(Collectors.groupingBy(String::length))",
		"xs.stream().collect(java.util.stream.Collectors.toSet())", "xs.stream().collect(Collectors.toMap(x -> x, x -> 1, (a, b) -> a))",
		"xs.stream().collect(Collectors.groupingBy(String::length, java.util.HashMap::new, Collectors.toList()))",
	} {
		src := "package a;\npublic class A {\n  Object f(java.util.List<String> xs, java.util.Map<String, Integer> m) { return " + call + "; }\n}\n"
		if facts := scan(src); len(facts.Risks[risks.UnorderedIteration]) == 0 {
			t.Errorf("%s: %v", call, facts.Risks)
		}
	}
	for _, call := range []string{
		`List.of("a")`, "xs.stream().collect(Collectors.toList())", `Optional.of("a")`, `xs.of("a")`,
		"xs.stream().collect(Collectors.groupingBy(String::length, java.util.TreeMap::new, Collectors.toList()))",
		"xs.stream().collect(Collectors.toMap(x -> x, x -> 1, (a, b) -> a, java.util.LinkedHashMap::new))",
	} {
		src := "package a;\npublic class A {\n  Object f(java.util.List<String> xs) { return " + call + "; }\n}\n"
		if facts := scan(src); len(facts.Risks[risks.UnorderedIteration]) != 0 {
			t.Errorf("%s: %v", call, facts.Risks)
		}
	}
}

// rust-anything src/lang/effects.rs: ThreadLocalRandom, SecureRandom and java.util.Random (#1363),
// shuffles, the default locale and the clock, in a method and in the file scan.
func TestJavaRandomnessLocaleAndClockAreListed(t *testing.T) {
	cases := []struct {
		code string
		risk risks.Risk
	}{
		{"class When { static String language() { return Locale.getDefault().getLanguage(); } }", risks.SharedState},
		{"class Deck { static void f(java.util.List<String> xs) { Collections.shuffle(xs); } }", risks.ClockAndRandom},
		{`class Deck { static java.util.List<String> f() { java.util.List<String> xs = new java.util.ArrayList<>(java.util.List.of("a", "b")); java.util.Collections.shuffle(xs); return xs; } }`, risks.ClockAndRandom},
		{"class Dice { static int f() { return ThreadLocalRandom.current().nextInt(1, 7); } }", risks.ClockAndRandom},
		{"class Dice { static int f() { return new SecureRandom().nextInt(6) + 1; } }", risks.ClockAndRandom},
		{"class Dice { static int f() { return new java.util.Random().nextInt(6) + 1; } }", risks.ClockAndRandom},
		{"class Dice { static int f() { return java.util.concurrent.ThreadLocalRandom.current().nextInt(1, 7); } }", risks.ClockAndRandom},
		{"class Dice { static int f() { return new java.security.SecureRandom().nextInt(6) + 1; } }", risks.ClockAndRandom},
		{`class X { static String f() { return System.getenv("A"); } }`, risks.SharedState},
		{"class X { static long f() { return System.currentTimeMillis (); } }", risks.ClockAndRandom},
	}
	for _, c := range cases {
		if facts := scan(c.code); len(facts.Risks[c.risk]) == 0 {
			t.Errorf("%s: %v", c.code, facts.Risks)
		}
	}
	for _, body := range []string{"return ThreadLocalRandom.current().nextInt(1, 7);", "return new SecureRandom().nextInt(6);",
		"return new java.util.Random().nextInt(6);", "LongSupplier s = () -> System.currentTimeMillis();\n    return s.getAsLong();",
		"return System.nanoTime ();"} {
		if r := reason(nil, body); !strings.Contains(r, "reads the clock or randomness") {
			t.Errorf("%s: %q", body, r)
		}
	}
	if r := reason(nil, "return new MyRandom(3).next();"); r != "" {
		t.Errorf("a longer name: %q", r)
	}
}
