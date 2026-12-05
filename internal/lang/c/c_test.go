package c

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

// Ports of the tests of rust-anything's lang/c.rs, for what this plugin carries.

func kinds(p Proto) []Kind {
	var out []Kind
	for _, q := range p.Params {
		out = append(out, q.Kind)
	}
	return out
}

func sameKinds(a, b []Kind) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestAVolatileByteBufferIsStillABuffer(t *testing.T) {
	if base, isConst, ok := pointee("volatile unsigned char *"); !ok || base != "unsigned char" || isConst {
		t.Errorf("%q %v %v", base, isConst, ok)
	}
	if base, isConst, ok := pointee("const volatile char *"); !ok || base != "char" || !isConst {
		t.Errorf("%q %v %v", base, isConst, ok)
	}
	if resolveType("volatile unsigned char *", nil) != "unsigned char*" {
		t.Error(resolveType("volatile unsigned char *", nil))
	}
	a, _ := ScalarOf("volatile unsigned long")
	b, _ := ScalarOf("unsigned long")
	if a != b {
		t.Error("volatile changes nothing")
	}
}

func TestSpecifiersMayComeInAnyOrderAndIntIsImplied(t *testing.T) {
	for spelled, want := range map[string]string{
		"long unsigned int": "unsigned long", "unsigned long int": "unsigned long", "signed long int": "long",
		"int unsigned": "unsigned int", "short unsigned int": "unsigned short", "const unsigned long int": "unsigned long",
		"signed": "int", "signed char": "signed char",
	} {
		if got := Spelled(spelled); got != want {
			t.Errorf("%q is %q, want %q", spelled, got, want)
		}
	}
	if s, ok := ScalarOf("uintptr_t"); !ok || s.Dialect != "int" || s.Signed {
		t.Errorf("uintptr_t %+v", s)
	}
}

func TestReadsDropInCandidates(t *testing.T) {
	src := "#include \"text.h\"\n#include <string.h>\n" +
		"int word_count(const char *text) { return 0; }\n" +
		"static int helper(int x) { return x; }\n" +
		"unsigned long checksum(const char *data, size_t len) { return 0; }\n" +
		"char *dup(const char *s) { return strdup(s); }\n" +
		"void fill(char *out, int n) {}\n" +
		"double mean(const double *xs, int n) { return 0; }\n" +
		"int sum(int count, ...) { return 0; }\n" +
		"int main(void) { return 0; }\n"
	found := Prototypes("", "text.c", []byte(src))
	var names []string
	for _, p := range found {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "word_count,checksum,dup,fill,mean,sum" {
		t.Fatalf("%v", names)
	}
	if found[0].Blocker != "" || found[0].Params[0].Kind != Str {
		t.Errorf("word_count %+v", found[0])
	}
	// The reference reads (const char *data, size_t len) as a string and its length, kept in C.
	if !strings.Contains(found[1].Blocker, "separate parameters") {
		t.Errorf("checksum %q", found[1].Blocker)
	}
	if !strings.Contains(found[2].Blocker, "returns a pointer") {
		t.Errorf("dup %q", found[2].Blocker)
	}
	if found[3].Blocker != "" || !sameKinds(kinds(found[3]), []Kind{Buffer, Len}) {
		t.Errorf("fill %+v", found[3])
	}
	if !strings.Contains(found[4].Blocker, "pointer") || !strings.Contains(found[5].Blocker, "variadic") {
		t.Errorf("mean %q, sum %q", found[4].Blocker, found[5].Blocker)
	}
}

func TestAnArrayPointerAndAStringWithALengthStayInC(t *testing.T) {
	found := Prototypes("", "a.c", []byte("int sum_arr(int *xs, int n) { return xs[0] + n; }\n"+
		"void double_all(int *xs, int n) { xs[0] *= 2; }\n"+
		"int count_a(const char *s, size_t len) { return (int)len; }\n"+
		"void swap(int *a, int *b) { int t = *a; *a = *b; *b = t; }\n"))
	for _, p := range found[:3] {
		if !strings.Contains(p.Blocker, "separate parameters") {
			t.Errorf("%s: %q", p.Name, p.Blocker)
		}
	}
	if found[3].Blocker != "" || !sameKinds(kinds(found[3]), []Kind{Out, Out}) {
		t.Errorf("swap %+v", found[3])
	}
}

func TestPairsPointersWithLengthsAndResolvesTypedefs(t *testing.T) {
	root := t.TempDir()
	header := "typedef uint32_t Checksum;\ntypedef Checksum Alias;\ntypedef enum { ROUND_DOWN, ROUND_UP } Rounding;\ntypedef struct Ctx Ctx;\n"
	if err := os.WriteFile(filepath.Join(root, "t.h"), []byte(header), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "#include \"t.h\"\n" +
		"Checksum update(Checksum sum, const uint8_t *buf, size_t len) { return sum; }\n" +
		"int decode(uint8_t *out, const char *in, int out_size) { return 0; }\n" +
		"int reduce(int *num, int *den, int64_t n, int64_t d, enum Mode m, Rounding r) { return 0; }\n" +
		"char *copy(const char *s) { return strdup(s); }\n" +
		"void sum16(uint8_t *dst, const uint8_t *src, size_t len) {}\n" +
		"int init(Ctx *ctx) { return 0; }\n"
	found := Prototypes(root, "u.c", []byte(src))
	if found[0].Blocker != "" || found[0].Ret != "uint32_t" || !sameKinds(kinds(found[0]), []Kind{Scalar, Bytes, Len}) {
		t.Errorf("update %+v", found[0])
	}
	if !sameKinds(kinds(found[1]), []Kind{Buffer, Str, Len}) {
		t.Errorf("decode %+v", found[1])
	}
	if found[2].Blocker != "" || !sameKinds(kinds(found[2]), []Kind{Out, Out, Scalar, Scalar, Scalar, Scalar}) {
		t.Errorf("reduce %+v", found[2])
	}
	if !strings.Contains(found[3].Blocker, "who frees it") {
		t.Errorf("copy %q", found[3].Blocker)
	}
	if !strings.Contains(found[4].Blocker, "size is not a parameter") {
		t.Errorf("sum16 %q", found[4].Blocker)
	}
	if found[5].Blocker == "" {
		t.Error("init takes a pointer to a context")
	}
}

func TestExportsLeaveLengthsOutAndMarkWhatTheFunctionWrites(t *testing.T) {
	found := Prototypes("", "h.c", []byte("int hex_encode(char *out, int out_size, const uint8_t *in, int in_size) { return 0; }\n"))
	e := Export(found[0])
	var params []string
	for _, p := range e.Params {
		params = append(params, p.Name+":"+p.TSType)
	}
	if strings.Join(params, ",") != "out:pybytes,in:pybytes" || strings.Join(e.Mutates, ",") != "out" || e.Returns != "int" {
		t.Errorf("%+v", e)
	}
	printer := Prototypes("", "p.c", []byte("#include <stdio.h>\nint hello(int n) { printf(\"%d\", n); return n; }\n"))
	if !strings.Contains(printer[0].Blocker, "C records its `out` and `buffer` arguments, not printed text") {
		t.Errorf("a function that prints: %q", printer[0].Blocker)
	}
}

func TestScansCRisks(t *testing.T) {
	facts := Plugin{}.Scan("f.c", "#include \"a.h\"\n#include <stdlib.h>\nint f(int *p) { int *q = malloc(4); for (;;) {} return *p / 2; }\n")
	if len(facts.Risks[risks.Pointers]) == 0 || len(facts.Risks[risks.DivisionSemantics]) == 0 {
		t.Errorf("%v", facts.Risks)
	}
	var specs []string
	for _, i := range facts.Imports {
		specs = append(specs, i.Specifier)
	}
	if strings.Join(specs, ",") != "a.h,<stdlib.h>" {
		t.Errorf("%v", specs)
	}
	if CodeLines("int a; // x\n/* c\n   d */\n\n  /* e */ int b;\nint c; /* f */\n") != 3 {
		t.Error(CodeLines("int a; // x\n/* c\n   d */\n\n  /* e */ int b;\nint c; /* f */\n"))
	}
}

func TestEveryWayOfPrintingKeepsTheFunctionInC(t *testing.T) {
	calls := []string{"putc('a', stdout)", "fputc('a', stdout)", "putchar('a')", "puts(\"a\")", "fputs(\"a\", stdout)",
		"dprintf(1, \"a\")", "vprintf(\"a\", ap)", "vfprintf(stdout, \"a\", ap)", "fwrite(\"a\", 1, 1, stdout)", "printf(\"a\")", "putc ('a', stdout)"}
	for _, call := range calls {
		found := Prototypes("", "p.c", []byte("int f(int n) { va_list ap; "+call+"; return n; }\n"))
		if !strings.Contains(found[0].Blocker, "prints to standard output") {
			t.Errorf("%s: %q", call, found[0].Blocker)
		}
	}
	// A member call through a pointer is the struct's function, not the C library's.
	found := Prototypes("", "p.c", []byte("int f(int n) { ops->putc(n); obj.puts(n); return n; }\n"))
	if found[0].Blocker != "" {
		t.Errorf("member calls: %q", found[0].Blocker)
	}
}

func TestReadingTheEnvironmentKeepsTheFunctionInC(t *testing.T) {
	for _, call := range []string{"getenv(\"HOME\")", "secure_getenv(\"HOME\")", "gethostname(buf, 8)", "getpid()", "getlogin()", "getenv (\"HOME\")", "getpid ()"} {
		found := Prototypes("", "e.c", []byte("int f(int n) { char buf[8]; (void)"+call+"; return n; }\n"))
		if !strings.Contains(found[0].Blocker, "reads the environment") {
			t.Errorf("%s: %q", call, found[0].Blocker)
		}
	}
	found := Prototypes("", "e.c", []byte("int f(int n) { int getenv_count = n; return getenv_count; }\n"))
	if found[0].Blocker != "" {
		t.Errorf("a variable named like it: %q", found[0].Blocker)
	}
}

// rust-anything src/lang/effects.rs: C's finer clocks (#1437), random and the rand48 family
// (#1389) read the clock or randomness; a member call through a pointer does not.
func TestAFunctionThatTakesNothingAndReadsTheClockStaysInC(t *testing.T) {
	codes := []string{
		"long now_ns(void) {\n    struct timespec ts;\n    clock_gettime(CLOCK_MONOTONIC, &ts);\n    return ts.tv_sec;\n}\n",
		"long now_us(void) {\n    struct timeval tv;\n    gettimeofday(&tv, 0);\n    return tv.tv_sec;\n}\n",
		"long now_c11(void) {\n    struct timespec ts;\n    timespec_get(&ts, TIME_UTC);\n    return ts.tv_sec;\n}\n",
		"int pick(void) {\n    return (int)arc4random_uniform(6) + 1;\n}\n",
		"int roll(void) {\n    return (int)(random() % 6) + 1;\n}\n",
		"double unit(void) {\n    return drand48();\n}\n",
		"long stamp(void) {\n    return (long)time (0);\n}\n",
	}
	for _, code := range codes {
		found := Prototypes("", "clock.c", []byte(code))
		if len(found) != 1 || !strings.Contains(found[0].Blocker, "reads the clock or randomness") {
			t.Errorf("%s: %+v", code, found)
		}
		if facts := (Plugin{}).Scan("clock.c", code); len(facts.Risks[risks.ClockAndRandom]) == 0 {
			t.Errorf("%s: the scan lists %v", code, facts.Risks)
		}
	}
	// With an argument, the answer varies with the input; a member through a pointer is not the global.
	code := "long elapsed(const struct clock_ops *ops, long start) {\n    return ops->time(0) - start;\n}\n"
	if facts := (Plugin{}).Scan("sched.c", code); len(facts.Risks[risks.ClockAndRandom]) != 0 {
		t.Errorf("ops->time: %v", facts.Risks)
	}
	if found := Prototypes("", "s.c", []byte("long later(long n) {\n    return time(0) + n;\n}\n")); strings.Contains(found[0].Blocker, "clock") {
		t.Errorf("with a parameter: %q", found[0].Blocker)
	}
	if facts := (Plugin{}).Scan("e.c", "int f(int x) {\n    return getenv(\"HOME\") ? x : 0;\n}\n"); len(facts.Risks[risks.SharedState]) == 0 {
		t.Errorf("getenv: %v", facts.Risks)
	}
}
