package kotlin

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

func TestParityBKotlinTypesEffectsAndCallbacks(t *testing.T) {
	if facts := Scan("fun increment(xs: List<Int>) = xs.map { it + 1 }"); len(facts.Risks[risks.Callbacks]) == 0 {
		t.Errorf("implicit `it` lambda should be Callbacks")
	}
	for _, tc := range []struct{ name, src, want string }{
		{"plus_assign", "fun f(xs: MutableList<Int>): Int { xs += 1; return xs.size }", "xs"},
		{"removeall", "fun f(xs: MutableList<Int>): Int { xs.removeAll { it > 1 }; return xs.size }", "xs"},
	} {
		fns, _ := Read("A.kt", []byte(tc.src))
		if len(fns) != 1 || len(fns[0].Mutates) != 1 || fns[0].Mutates[0] != tc.want {
			t.Errorf("%s: %+v", tc.name, fns)
		}
	}
	// qualified types
	for _, ty := range []string{"com.acme.String", "com.acme.List<String>", "com.acme.Map<String, Int>", "java.lang.Int", "com.acme.Long", "com . acme . String", "com.acme.List<kotlin.String>", "kotlin.collections.List<com.acme.String>", "com.acme.String?", "kotlin.Array<com.acme.String>", "java.util.Map<java.lang.String, com.acme.Int>", "`com`.acme.String", "java.util.MutableList<String>", "com.acme.Iterable<String>", "java.util.Iterable<String>"} {
		tt, err := ParseType(ty, true)
		if err == nil || !lang.IsUsesClass(err.Error()) {
			t.Errorf("%s should be a project class: %v %v", ty, tt, err)
		}
	}
	for ty, want := range map[string]string{"kotlin.String": "string", "kotlin.collections.List<kotlin.String>": "string[]", "java.util.ArrayList<String>": "string[]",
		"kotlin.collections.Map<String, Int>": "Record<string, int>", "kotlin.String?": "string | undefined", "java.lang.Long": "int", "java.lang.Boolean": "boolean",
		"`kotlin`.String": "string", "`kotlin`.`collections`.List<String>": "string[]", "kotlin . String?": "string | undefined",
		"kotlin.collections.Map< kotlin . String , kotlin . Int >": "Record<string, int>", "kotlin.collections.MutableList<String>": "string[]", "java.lang.Iterable<String>": "string[]"} {
		tt, err := ParseType(ty, true)
		if err != nil {
			t.Errorf("%s: %v", ty, err)
		} else if tt.TS() != want {
			t.Errorf("%s: %v want %s", ty, tt.TS(), want)
		}
	}
	// qualified names in signatures, with comments
	fns, _ := Read("src/demo/Names.kt", []byte("fun projectName(): com.acme.String? = null\nfun kotlinName(): kotlin.String? = null\nfun lineNote(x: java// note\n.lang.String): kotlin/* a /* nested */ note */.String = x\nfun listNote(x: kotlin.collections/* note */.List<String>): Int = 0\nfun project(x: com// note\n.acme.String): Int = 0\nfun blockProject(x: com/* note */.acme.String): Int = 0\nfun hiddenProject(x: com.acme/* kotlin */.String): Int = 0\n"))
	by := map[string]lang.Fn{}
	for _, f := range fns {
		by[f.Name] = f
	}
	if !strings.Contains(by["projectName"].Blocker, "uses the class `String`") {
		t.Errorf("projectName: %+v", by["projectName"])
	}
	for _, n := range []string{"kotlinName", "lineNote", "listNote"} {
		if by[n].Blocker != "" {
			t.Errorf("%s: %+v", n, by[n])
		}
	}
	for _, n := range []string{"project", "blockProject", "hiddenProject"} {
		if !strings.Contains(by[n].Blocker, "uses the class `String`") {
			t.Errorf("%s: %+v", n, by[n])
		}
	}
	// effects
	for _, tc := range []struct{ name, code, want string }{
		{"locale", "fun f(x: Int): String = Locale.getDefault().toString()", "Locale"},
		{"tz", "fun f(x: Int): String = TimeZone.getDefault().id", "TimeZone"},
		{"zone", "fun f(x: Int): String = ZoneId.systemDefault().id", "ZoneId"},
		{"charset", "fun f(x: Int): String = Charset.defaultCharset().name()", "Charset"},
		{"date", "fun f(): Long = Date().time", "clock"},
		{"tmpfile", "fun f(x: Int): Any = createTempFile(\"a\", \"b\")", "environment"},
		{"tlr", "fun f(): Int = ThreadLocalRandom.current().nextInt()", "random"},
		{"secure", "fun f(): Any = SecureRandom()", "random"},
		{"mtn", "fun f(x: Int): Long = measureNanoTime { x + 1 }", "clock"},
		{"mark", "fun f(x: Int): Long = TimeSource.Monotonic.markNow().elapsedNow().inWholeMilliseconds + x", "clock"},
		{"tmp", "fun f(x: Int): Any = createTempFile(\"a\", \"b\")", "environment"},
		{"tmpdir", "fun f(x: Int): Any = createTempDir()", "environment"},
		{"abs", "fun f(p: java.nio.file.Path): Any = p.absolutePathString()", "environment"},
		{"absolute", "fun f(p: java.nio.file.Path): Any = p.absolute()", "environment"},
		{"runtime", "fun f(x: Int): Int = Runtime.getRuntime().availableProcessors() + x", "environment"},
		{"year", "fun f(x: Int): Int = Year.now().value + x", "clock"},
		{"sys", "fun f(x: Int): String = java.lang.System.getenv(\"A\") ?: \"\"", "environment"},
		{"arrays_sort", "fun f(a: IntArray): Int { java.util.Arrays.sort(a); return a.size }", ""},
		{"kotlin_rand", "fun f(): Int = kotlin.random.Random.nextInt()", "random"},
		{"err_ref", "fun f(e: Exception): Int { e.printStackTrace(); return 0 }", "prints"},
		{"tr_ref", "fun f(xs: List<Throwable>): Int { xs.forEach(Throwable::printStackTrace); return 0 }", "prints"},
		{"print_writer", "fun f(e: Exception): Int { val sw = java.io.StringWriter(); e.printStackTrace(java.io.PrintWriter(sw)); return 0 }", "NOPRINT"},
	} {
		params := []string{"x", "p", "a"}
		if strings.HasPrefix(tc.code, "fun f()") {
			params = nil // a clock or a random read stays only when the function takes nothing
		}
		r := functionReason(params, tc.code)
		if tc.want == "NOPRINT" {
			if strings.Contains(r, "prints") {
				t.Errorf("%s: %q", tc.name, r)
			}
			continue
		}
		if tc.want == "" {
			if r != "" {
				t.Errorf("%s: %q", tc.name, r)
			}
			continue
		}
		if !strings.Contains(strings.ToLower(r), strings.ToLower(tc.want)) {
			t.Errorf("%s: got %q want %q", tc.name, r, tc.want)
		}
	}
	// analyze flags
	for _, tc := range []struct {
		name, src string
		risk      risks.Risk
	}{
		{"clock_utc", "fun f(): Long = Clock.systemUTC().millis()", risks.ClockAndRandom},
		{"locale", "fun f(): Any = Locale.getDefault()", risks.SharedState},
		{"tz", "fun f(): Any = TimeZone.getDefault()", risks.SharedState},
		{"zone", "fun f(): Any = ZoneId.systemDefault()", risks.SharedState},
		{"charset", "fun f(): Any = Charset.defaultCharset()", risks.SharedState},
		{"date", "fun f(): Any = Date()", risks.ClockAndRandom},
		{"tlr", "fun f(): Any = ThreadLocalRandom.current()", risks.ClockAndRandom},
	} {
		if facts := Scan(tc.src + "\n"); len(facts.Risks[tc.risk]) == 0 {
			t.Errorf("%s: scan %+v", tc.name, facts.Risks)
		}
	}
	// Set.of etc do not exist in Kotlin; ArrayList/HashMap types bridge
	for _, ty := range []string{"ArrayList<Int>", "HashMap<String, Int>"} {
		if _, err := ParseType(ty, true); err != nil {
			t.Errorf("%s: %v", ty, err)
		}
	}
	for _, ty := range []string{"HashSet<String>", "MutableSet<String>"} {
		if _, err := ParseType(ty, true); err == nil {
			t.Errorf("%s should stay", ty)
		}
	}
}

func TestParityBKotlinCallerOfUnsignedFunctionIsBridged(t *testing.T) {
	fns, _ := Read("A.kt", []byte("fun low(x: UInt): Int = (x and 255u).toInt()\nfun caller(x: Int): Int = low(x.toUInt())\n"))
	by := map[string]lang.Fn{}
	for _, f := range fns {
		by[f.Name] = f
	}
	if !strings.Contains(by["low"].Blocker, "an unsigned type the Java wire cannot carry") || strings.Contains(by["low"].Blocker, "the class") {
		t.Errorf("low: %q", by["low"].Blocker)
	}
	if by["caller"].Blocker != "" {
		t.Errorf("caller of an unsigned function: %q", by["caller"].Blocker)
	}
}
