package kotlin

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

func TestParity62KotlinEffectsCommentsGettersAndTypes(t *testing.T) {
	// Nested block comments (#1995): println inside outer comment after inner */ is NOT code.
	commented := "fun pure(x: Int): Int {\n    /* outer /* inner */ System.err.println(x) */\n    return x + 1\n}\n"
	if r := functionReason([]string{"x"}, commented); r != "" {
		t.Fatalf("nested block comment leaked effect: %q", r)
	}

	// Project helper with full package is NOT mistaken for JDK Random/Collections (6.2.0).
	if r := functionReason(nil, "fun f(): Int = com.acme.Random.next()\n"); r != "" {
		t.Fatalf("com.acme.Random falsely matched: %q", r)
	}
	if r := functionReason(nil, "fun f(): Int = com.acme.Collections.shuffle(xs)\n"); r != "" {
		t.Fatalf("com.acme.Collections.shuffle falsely matched: %q", r)
	}

	// Clock reads stay in Kotlin even with parameters (#1592), plus measureTimeMillis (#2154),
	// System.lineSeparator (6.0.0), path absolutePath (6.0.0), printStackTrace (#1778), System.err:: (#1999).
	for _, tc := range []struct {
		name, code, want string
	}{
		{"clock_with_param", "fun f(x: Long): Long = x + System.currentTimeMillis()\n", "clock"},
		{"measure_time", "fun f(x: Int): Long = measureTimeMillis { x + 1 }\n", "clock"},
		{"line_sep", "fun f(s: String): String = s + System.lineSeparator()\n", "environment"},
		{"abs_path", "fun f(p: java.io.File): String = p.absolutePath\n", "environment"},
		{"kotlin_rand", "fun f(): Int = kotlin.random.Random.nextInt()\n", "clock or randomness"},
		{"print_stack", "fun f(e: Exception): Int { e.printStackTrace(); return 0 }\n", "prints"},
		{"err_ref", "fun f(xs: List<String>): Int { xs.forEach(System.err::println); return xs.size }\n", "prints"},
	} {
		params := []string{"x"}
		if tc.name == "kotlin_rand" {
			params = nil
		}
		if r := functionReason(params, tc.code); !strings.Contains(r, tc.want) {
			t.Errorf("%s: got %q, want %q", tc.name, r, tc.want)
		}
	}

	// @JvmOverloads stays in Kotlin (#1956), and transitive getter chain stays in Kotlin (6.0.0).
	src := strings.Join([]string{
		"val b: Long get() = System.currentTimeMillis()",
		"val a: Long get() = b",
		"@JvmOverloads",
		"fun greet(name: String, exclaim: Boolean = false): String = name",
		"fun readGetter(x: Long): Long = a + x",
		"fun shadowParam(a: Long): Long = a + 1",
		"fun mutateMap(m: MutableMap<String, Int>, k: String): Int { m.merge(k, 1, Int::plus); return m.size }",
	}, "\n") + "\n"
	fns, _ := Read("A.kt", []byte(src))
	byName := map[string]lang.Fn{}
	for _, f := range fns {
		byName[f.Name] = f
	}
	if !strings.Contains(byName["greet"].Blocker, "@JvmOverloads") {
		t.Errorf("@JvmOverloads should block greet: %+v", byName["greet"])
	}
	if !strings.Contains(byName["readGetter"].Blocker, "`a`") {
		t.Errorf("transitive getter chain should block readGetter: %+v", byName["readGetter"])
	}
	if byName["shadowParam"].Blocker != "" {
		t.Errorf("parameter named `a` should not count as reading property `a`: %+v", byName["shadowParam"])
	}
	if len(byName["mutateMap"].Mutates) != 1 || byName["mutateMap"].Mutates[0] != "m" {
		t.Errorf("m.merge should mutate m: %+v", byName["mutateMap"])
	}

	// UInt/ULong/UShort/UByte (#2242) and CharArray (#1757) are NOT UsesClass.
	for _, ty := range []string{"UInt", "ULong", "UShort", "UByte"} {
		_, err := ParseType(ty, true)
		if err == nil || lang.IsUsesClass(err.Error()) || !strings.Contains(err.Error(), "unsigned") {
			t.Errorf("%s: got %v", ty, err)
		}
	}
	if _, err := ParseType("CharArray", true); err == nil || lang.IsUsesClass(err.Error()) || !strings.Contains(err.Error(), "UTF-16") {
		t.Errorf("CharArray: got %v", err)
	}

	// HashMap/HashSet scan (#1274): hashMapOf/hashSetOf/HashMap( flagged; LinkedHashMap import NOT flagged.
	if facts := Scan("import java.util.LinkedHashMap\nfun f(): Int = 1\n"); len(facts.Risks[risks.UnorderedIteration]) != 0 {
		t.Errorf("LinkedHashMap import should not flag UnorderedIteration: %+v", facts.Risks)
	}
	for _, call := range []string{"hashMapOf<String, Int>()", "hashSetOf<String>()", "HashMap<String, Int>()", "HashSet<String>()"} {
		if facts := Scan("fun f() { val x = " + call + " }\n"); len(facts.Risks[risks.UnorderedIteration]) == 0 {
			t.Errorf("%s should flag UnorderedIteration", call)
		}
	}
}
