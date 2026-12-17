package java

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

func TestParityBJavaRisksGradleAndBlockers(t *testing.T) {
	// scan risks: hash order, clock/random, shared state.
	for _, tc := range []struct {
		name, src string
		risk      risks.Risk
		want      bool
	}{
		{"set_of", "class A { Object f(){ return Set.of(1,2); } }", risks.UnorderedIteration, true},
		{"map_of", "class A { Object f(){ return java.util.Map.of(1,2); } }", risks.UnorderedIteration, true},
		{"set_copyof", "class A { Object f(java.util.List<Integer> x){ return Set.copyOf(x); } }", risks.UnorderedIteration, true},
		{"toset", "class A { Object f(java.util.List<Integer> x){ return x.stream().collect(Collectors.toSet()); } }", risks.UnorderedIteration, true},
		{"groupingBy", "class A { Object f(java.util.List<Integer> x){ return x.stream().collect(java.util.stream.Collectors.groupingBy(i->i)); } }", risks.UnorderedIteration, true},
		{"tomap", "class A { Object f(java.util.List<Integer> x){ return x.stream().collect(Collectors.toMap(i->i,i->i)); } }", risks.UnorderedIteration, true},
		{"list_of", "class A { Object f(){ return List.of(1,2); } }", risks.UnorderedIteration, false},
		{"tolist", "class A { Object f(java.util.List<Integer> x){ return x.stream().collect(Collectors.toList()); } }", risks.UnorderedIteration, false},
		{"tomap_linked", "class A { Object f(java.util.List<Integer> x){ return x.stream().collect(Collectors.toMap(i->i,i->i,(a,b)->a,LinkedHashMap::new)); } }", risks.UnorderedIteration, false},
		{"clock_utc", "class A { long f(){ return Clock.systemUTC().millis(); } }", risks.ClockAndRandom, true},
		{"clock_pkg", "class A { long f(){ return java.time.Clock.systemDefaultZone().millis(); } }", risks.ClockAndRandom, true},
		{"clock_sys_zone", "class A { long f(java.time.ZoneId z){ return Clock.system(z).millis(); } }", risks.ClockAndRandom, true},
		{"tlr", "class A { int f(){ return ThreadLocalRandom.current().nextInt(); } }", risks.ClockAndRandom, true},
		{"tlr_pkg", "class A { int f(){ return java.util.concurrent.ThreadLocalRandom.current().nextInt(); } }", risks.ClockAndRandom, true},
		{"secure", "class A { Object f(){ return new SecureRandom(); } }", risks.ClockAndRandom, true},
		{"secure_pkg", "class A { Object f(){ return new java.security.SecureRandom(); } }", risks.ClockAndRandom, true},
		{"fullrandom", "class A { Object f(){ return new java.util.Random(4); } }", risks.ClockAndRandom, true},
		{"newdate", "class A { Object f(){ return new Date(); } }", risks.ClockAndRandom, true},
		{"newdate_pkg", "class A { Object f(){ return new java.util.Date(); } }", risks.ClockAndRandom, true},
		{"locale", "class A { Object f(){ return Locale.getDefault(); } }", risks.SharedState, true},
		{"tz", "class A { Object f(){ return TimeZone.getDefault(); } }", risks.SharedState, true},
		{"zone", "class A { Object f(){ return ZoneId.systemDefault(); } }", risks.SharedState, true},
		{"charset", "class A { Object f(){ return Charset.defaultCharset(); } }", risks.SharedState, true},
		{"getenv_pkg", "class A { Object f(){ return java.lang.System.getenv(); } }", risks.SharedState, true},
		{"tempfile", "class A { Object f() throws Exception { return Files.createTempDirectory(\"x\"); } }", risks.SharedState, true},
		{"canon", "class A { Object f(java.io.File x) throws Exception { return x.getCanonicalPath(); } }", risks.SharedState, true},
		{"compile_plain", "class A { void f(String x){ compile(x); } }", risks.DynamicRegex, false},
		{"compile_pattern", "class A { void f(String x){ Pattern.compile(x); } }", risks.DynamicRegex, true},
		{"compile_static", "import static java.util.regex.Pattern.compile;\nclass A { void f(String x){ compile(x); } }", risks.DynamicRegex, true},
		{"compile_other", "class A { void f(String x){ Other.compile(x); } }", risks.DynamicRegex, false},
	} {
		facts := scan(tc.src)
		if got := len(facts.Risks[tc.risk]) > 0; got != tc.want {
			t.Errorf("%s: risk %v got %v want %v (%+v)", tc.name, tc.risk, got, tc.want, facts.Risks)
		}
	}
	// gradle
	d, dev := Dependencies("dependencies { constraints { implementation(\"a:b:1\") { because(\"}\") } } api(\"a:c:1\")\ntestImplementation(name=\"d\",group=\"a\",version=\"1\") }")
	if strings.Join(d, ",") != "a:c" || strings.Join(dev, ",") != "a:d" {
		t.Errorf("gradle: %v %v", d, dev)
	}
	// blockers
	for _, tc := range []struct{ name, src, want string }{
		{"year", "public class A { public static int f(int x){ return YearMonth.now().getYear()+x; } }", "clock"},
		{"offsettime", "public class A { public static int f(int x){ return OffsetTime.now().getHour()+x; } }", "clock"},
		{"monthday", "public class A { public static int f(int x){ return MonthDay.now().getDayOfMonth()+x; } }", "clock"},
		{"bigdec", "public class A { public static java.math.BigDecimal f(java.math.BigDecimal x){ return x; } }", "immutable JDK value"},
		{"hashmap_ok", "public class A { public static java.util.ArrayList<Integer> f(java.util.ArrayList<Integer> x){ return x; } }", ""},
		{"optional_pkg", "public class A { public static int f(java.util.Optional<Integer> x){ return x.orElse(1); } }", ""},
		{"static_field", "public class A { public static int n; public static int f(int x){ n += x; return n; } }", "n"},
	} {
		fns := FileExports("A.java", []byte(tc.src))
		if len(fns) != 1 {
			t.Errorf("%s: %d fns", tc.name, len(fns))
			continue
		}
		if tc.want == "" && fns[0].Blocker != "" || !strings.Contains(fns[0].Blocker, tc.want) {
			t.Errorf("%s: blocker %q want %q", tc.name, fns[0].Blocker, tc.want)
		}
	}
}

func TestParityBJavaQualifiedTypes(t *testing.T) {
	for _, ty := range []string{"com.acme.String", "com.acme.List<String>", "com.acme.Map<String, Integer>", "com.acme.Optional<Integer>", "com.acme.ArrayList<String>", "com.acme.Integer", "com.acme.BigDecimal"} {
		if ts, why := ToTS(ty); why == "" {
			t.Errorf("%s mapped to %q", ty, ts)
		}
	}
	for ty, want := range map[string]string{"java.lang.String": "string", "java.util.List<java.lang.String>": "string[]", "java.util.Map<String, java.lang.Integer>": "Record<string, int>",
		"java.util.Optional<Integer>": "int | undefined", "java.util.ArrayList<String>": "string[]", "java.util.HashMap<String, Integer>": "Record<string, int>"} {
		if ts, why := ToTS(ty); why != "" || ts != want {
			t.Errorf("%s: %q %q want %q", ty, ts, why, want)
		}
	}
}

func TestParityBJavaMutatingCollectionCalls(t *testing.T) {
	src := `import java.util.*;
public class M {
    public static int a(Map<String, Integer> m, String k) { m.computeIfAbsent(k, x -> 1); return m.size(); }
    public static int b(List<Integer> xs) { xs.replaceAll(x -> x + 1); return xs.size(); }
    public static int c(List<Integer> xs) { xs.removeIf(x -> x > 1); return xs.size(); }
    public static int d(Map<String, Integer> m) { m.merge("a", 1, Integer::sum); return m.size(); }
    public static int e(List<Integer> xs) { return xs.size(); }
}
`
	for _, f := range FileExports("M.java", []byte(src)) {
		want := f.Name != "e"
		if got := len(f.Mutates) == 1; got != want {
			t.Errorf("%s: mutates %v", f.Name, f.Mutates)
		}
	}
}
