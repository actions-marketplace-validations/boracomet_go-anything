package java

import (
	"strings"

	"github.com/boracomet/go-anything/internal/lang"
)

// ToTS is a Java type in the TS-like dialect (return position), or why the bridge cannot carry
// it (rust-anything's `java_to_ts`).
func ToTS(t string) (string, string) { return toTS(t, false) }

// ToTSParam is a Java parameter type in the dialect: covariant `? extends T` wildcards read as
// `T`.
func ToTSParam(t string) (string, string) { return toTS(t, true) }

func stripKW(s, kw string) (string, bool) {
	rest, ok := strings.CutPrefix(s, kw)
	if !ok || rest == "" || !(rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n') {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

func listOf(inner string) string {
	if strings.Contains(inner, " ") {
		return "(" + inner + ")[]"
	}
	return inner + "[]"
}

// jdkSet reports whether a set type is the JDK's: unqualified, or under `java.util`.
// `com.acme.Set` is the project's own class.
func jdkSet(qualified string) bool {
	i := strings.LastIndex(qualified, ".")
	return i < 0 || qualified[:i] == "java.util"
}

// SplitTop splits a type argument list at its top-level commas.
func SplitTop(text string) []string {
	var out []string
	depth := 0
	var cur strings.Builder
	for _, c := range text {
		switch c {
		case '<':
			depth++
		case '>':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(cur.String()))
				cur.Reset()
				continue
			}
		}
		cur.WriteRune(c)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func toTS(t string, inParam bool) (string, string) {
	t = strings.TrimSpace(t)
	if rest, ok := strings.CutPrefix(t, "?"); ok {
		rest = strings.TrimSpace(rest)
		if rest == "" {
			return "", "takes or returns `Object`: values of any type"
		}
		if bound, ok := stripKW(rest, "extends"); inParam && ok && bound != "" && !strings.Contains(bound, "&") {
			return toTS(bound, true)
		}
		return "", "uses a wildcard `" + t + "`"
	}
	if inner, ok := strings.CutSuffix(t, "[]"); ok {
		ts, why := toTS(inner, inParam)
		if why != "" {
			return "", why
		}
		return ts + "[]", ""
	}
	head, argText := t, ""
	if i := strings.Index(t, "<"); i >= 0 && strings.HasSuffix(t, ">") {
		head, argText = t[:i], t[i+1:len(t)-1]
	}
	args := SplitTop(argText)
	qualified := strings.TrimSpace(head)
	head = qualified[strings.LastIndex(qualified, ".")+1:]
	isJDK := !strings.Contains(qualified, ".") || strings.HasPrefix(qualified, "java.")
	arg := func(i int) (string, string) {
		if i >= len(args) {
			return "", "raw `" + head + "`"
		}
		return toTS(args[i], inParam)
	}
	if !isJDK {
		return "", lang.UsesClass(qualified)
	}
	switch head {
	case "String", "CharSequence":
		return "string", ""
	case "int", "long", "short", "byte", "Integer", "Long", "Short", "Byte":
		return "int", ""
	case "double", "float", "Double", "Float":
		return "number", ""
	case "boolean", "Boolean":
		return "boolean", ""
	case "void", "Void":
		return "void", ""
	case "List", "ArrayList", "Collection", "Iterable", "LinkedList":
		inner, why := arg(0)
		if why != "" {
			return "", why
		}
		return listOf(inner), ""
	case "SortedSet", "NavigableSet", "TreeSet", "LinkedHashSet":
		if !jdkSet(qualified) {
			break
		}
		inner, why := arg(0)
		if why != "" {
			return "", why
		}
		return listOf(inner), ""
	case "Map", "LinkedHashMap", "TreeMap", "HashMap":
		k, why := arg(0)
		if why != "" {
			return "", why
		}
		if k != "string" {
			return "", "`" + t + "`: JSON object keys are strings"
		}
		v, why := arg(1)
		if why != "" {
			return "", why
		}
		return "Record<string, " + v + ">", ""
	case "Optional":
		inner, why := arg(0)
		if why != "" {
			return "", why
		}
		return inner + " | undefined", ""
	case "OptionalInt", "OptionalLong":
		return "int | undefined", ""
	case "OptionalDouble":
		return "number | undefined", ""
	case "char", "Character":
		return "", "uses `char`, a UTF-16 code unit"
	case "Object":
		return "", "takes or returns `Object`: values of any type"
	case "Set", "HashSet":
		if jdkSet(qualified) {
			return "", "uses `" + head + "`, an unordered collection"
		}
	case "BigDecimal", "BigInteger":
		if qualified == head || qualified == "java.math."+head {
			return "", "uses `" + head + "`, an immutable JDK value: add a `public static` seam taking and returning its `toString()` text"
		}
	case "Function", "BiFunction", "Supplier", "Consumer", "BiConsumer", "Predicate", "BiPredicate",
		"UnaryOperator", "BinaryOperator", "Runnable", "Callable", "Comparator":
		return "", "takes or returns a function"
	case "Stream", "Iterator", "IntStream":
		return "", "uses `" + head + "`, a lazy sequence"
	}
	return "", lang.UsesClass(head)
}
