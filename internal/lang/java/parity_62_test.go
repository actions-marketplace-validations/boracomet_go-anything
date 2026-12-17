package java

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

func TestParity62JavaQualifiedProjectVsJDKAndEffects(t *testing.T) {
	// Project classes with full package are NOT mistaken for JDK clock/random/env helpers (6.2.0, #2293).
	pure := strings.Join([]string{
		"public class Demo {",
		"    public static int customRand() { return com.acme.Random.next(); }",
		"    public static int customShuffle(java.util.List<Integer> xs) { com.acme.Collections.shuffle(xs); return xs.size(); }",
		"    public static String customSys(String k) { return com.acme.System.getenv(k); }",
		"}",
	}, "\n") + "\n"
	fns := FileExports("Demo.java", []byte(pure))
	for _, fn := range fns {
		if fn.Blocker != "" {
			t.Errorf("%s should not be blocked for com.acme helper, got %q", fn.Name, fn.Blocker)
		}
	}
	if facts := scan(pure); len(facts.Risks[risks.ClockAndRandom]) > 0 || len(facts.Risks[risks.SharedState]) > 0 {
		t.Errorf("com.acme helpers should not trigger JDK risks, got %+v", facts.Risks)
	}

	// Standard JVM calls written with full package ARE detected (#2293, #1966, #1815, #1647, 6.0.0).
	effectful := []struct {
		name string
		src  string
		want string
	}{
		{"full_getenv", "public class A { public static String f(String k) { return java.lang.System.getenv(k); } }", "environment"},
		{"line_sep", "public class A { public static String f(String s) { return s + System.lineSeparator(); } }", "environment"},
		{"runtime", "public class A { public static int f(int x) { return Runtime.getRuntime().availableProcessors() + x; } }", "environment"},
		{"proc_handle", "public class A { public static long f(long x) { return ProcessHandle.current().pid() + x; } }", "environment"},
		{"temp_file", "public class A { public static String f(String p) throws Exception { return File.createTempFile(p, \".tmp\").getName(); } }", "environment"},
		{"to_abs", "public class A { public static String f(String p) { return java.nio.file.Paths.get(p).toAbsolutePath().toString(); } }", "environment"},
		{"year_now", "public class A { public static int f(int x) { return Year.now().getValue() + x; } }", "clock"},
		{"clock_sys", "public class A { public static long f(int x) { return Clock.systemDefaultZone().millis() + x; } }", "clock"},
		{"print_stack", "public class A { public static int f(int x) { try { return x; } catch (Exception e) { e.printStackTrace(); return 0; } } }", "prints"},
		{"err_ref", "public class A { public static int f(java.util.List<String> xs) { xs.forEach(System.err::println); return xs.size(); } }", "prints"},
	}
	for _, tc := range effectful {
		fns := FileExports("A.java", []byte(tc.src))
		if len(fns) != 1 || !strings.Contains(fns[0].Blocker, tc.want) {
			t.Errorf("%s: got %+v, want blocker containing %q", tc.name, fns, tc.want)
		}
	}

	// System.out::println is recognized as captured stdout (#1998), and map.merge/replaceAll mutate (6.2.0).
	obsSrc := strings.Join([]string{
		"public class Obs {",
		"    public static int show(java.util.List<String> xs) { xs.forEach(System.out::println); return xs.size(); }",
		"    public static int bump(java.util.Map<String, Integer> m, String k) { m.merge(k, 1, Integer::sum); return m.size(); }",
		"    public static int sortSpaced(java.util.List<Integer> xs) { java.util.Collections.sort (xs); return xs.size(); }",
		"}",
	}, "\n") + "\n"
	obsFns := FileExports("Obs.java", []byte(obsSrc))
	byName := map[string]lang.Fn{}
	for _, f := range obsFns {
		byName[f.Name] = f
	}
	if !byName["show"].Prints || byName["show"].Blocker != "" {
		t.Errorf("System.out::println should set Prints=true and no blocker: %+v", byName["show"])
	}
	if len(byName["bump"].Mutates) != 1 || byName["bump"].Mutates[0] != "m" {
		t.Errorf("m.merge should mutate m: %+v", byName["bump"])
	}
	if len(byName["sortSpaced"].Mutates) != 1 || byName["sortSpaced"].Mutates[0] != "xs" {
		t.Errorf("java.util.Collections.sort (xs) should mutate xs: %+v", byName["sortSpaced"])
	}
}

func TestParity62JavaStaticInitTypesAndPom(t *testing.T) {
	// Blank static final initialized in static { ... } from clock/env stays in Java (6.0.0).
	src := strings.Join([]string{
		"public class Env {",
		"    private static final String HOME;",
		"    static { HOME = System.getenv(\"HOME\"); }",
		"    public static String home(String suffix) { return HOME + suffix; }",
		"}",
	}, "\n") + "\n"
	fns := FileExports("Env.java", []byte(src))
	if len(fns) != 1 || !strings.Contains(fns[0].Blocker, "HOME") {
		t.Fatalf("blank static final from static block should block method: %+v", fns)
	}

	// Qualified project type vs JDK type (6.2.0).
	if _, why := ToTS("com.acme.String"); !strings.Contains(why, "com.acme.String") {
		t.Fatalf("com.acme.String should not map to string, got %q", why)
	}
	// UnaryOperator/BiConsumer/BiPredicate (#2243).
	for _, fnTy := range []string{"UnaryOperator<String>", "BinaryOperator<Integer>", "BiConsumer<String, Integer>", "BiPredicate<String, Integer>"} {
		if _, why := ToTS(fnTy); why != "takes or returns a function" {
			t.Errorf("%s: got %q", fnTy, why)
		}
	}
	// BigDecimal reason does not propagate to callers (#1677).
	if _, why := ToTS("BigDecimal"); lang.IsUsesClass(why) || !strings.Contains(why, "immutable JDK value") {
		t.Fatalf("BigDecimal reason should not be UsesClass, got %q", why)
	}

	// pom.xml BOM (#1968) and excludes dependencyManagement / build plugins (#1959).
	pom := "\ufeff<project>" +
		"<parent><groupId>org.p</groupId><artifactId>parent-app</artifactId></parent>" +
		"<artifactId>my-app</artifactId>" +
		"<dependencyManagement><dependencies><dependency><groupId>g</groupId><artifactId>managed</artifactId></dependency></dependencies></dependencyManagement>" +
		"<build><plugins><plugin><dependencies><dependency><groupId>g</groupId><artifactId>plugdep</artifactId></dependency></dependencies></plugin></plugins></build>" +
		"<dependencies><dependency><groupId>g</groupId><artifactId>real</artifactId></dependency></dependencies>" +
		"</project>"
	if art, ok := PomArtifact(pom); !ok || art != "my-app" {
		t.Fatalf("PomArtifact: got %q, %v", art, ok)
	}
	deps, _ := Dependencies(pom)
	if len(deps) != 1 || deps[0] != "g:real" {
		t.Fatalf("Dependencies should only include project deps, got %v", deps)
	}
}
