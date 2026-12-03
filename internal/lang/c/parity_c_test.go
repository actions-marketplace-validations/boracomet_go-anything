package c

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/risks"
)

// Ports of rust-anything's lang/c.rs tests that the older tests in c_test.go carry only in part.

// pairs_pointers_with_lengths_and_resolves_typedefs (lang/c.rs:1293): a typedef of a typedef
// resolves to its scalar, an enum typedef is an int, and a file under an architecture's folder
// is that target's code. The reference's `ptr:N` return (encode, find) is kept in C here, by
// design (docs/languages.md, "Kept in C: a returned pointer").
func TestParityPairsPointersWithLengthsAndResolvesTypedefChains(t *testing.T) {
	root := t.TempDir()
	header := "typedef uint32_t Checksum;\ntypedef Checksum Alias;\n" +
		"typedef enum { ROUND_DOWN, ROUND_UP } Rounding;\ntypedef struct Ctx Ctx;\n"
	if err := os.WriteFile(filepath.Join(root, "t.h"), []byte(header), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "#include \"t.h\"\n" +
		"Alias update(Alias sum, const uint8_t *buf, size_t len) { return sum; }\n" +
		"int decode(uint8_t *out, const char *in, int out_size) { return 0; }\n" +
		"char *encode(char *out, int out_size, const uint8_t *in, int in_size) { return out; }\n" +
		"int reduce(int *num, int *den, int64_t n, int64_t d, enum Mode m, Rounding r) { return 0; }\n" +
		"char *find(const char *hay, const char *needle) { return (char *)hay; }\n" +
		"char *copy(const char *s) { return strdup(s); }\n" +
		"void sum16(uint8_t *dst, const uint8_t *src, size_t len) {}\n" +
		"int init(Ctx *ctx) { return 0; }\n"
	found := Prototypes(root, "u.c", []byte(src))
	if len(found) != 8 {
		t.Fatalf("%d prototypes", len(found))
	}
	if found[0].Blocker != "" || found[0].Ret != "uint32_t" || !sameKinds(kinds(found[0]), []Kind{Scalar, Bytes, Len}) {
		t.Errorf("update (typedef of a typedef): %+v", found[0])
	}
	if !sameKinds(kinds(found[1]), []Kind{Buffer, Str, Len}) {
		t.Errorf("decode %+v", found[1])
	}
	for _, i := range []int{2, 4} {
		if !strings.Contains(found[i].Blocker, "returns a pointer") {
			t.Errorf("%s: %q", found[i].Name, found[i].Blocker)
		}
	}
	if found[3].Blocker != "" || !sameKinds(kinds(found[3]), []Kind{Out, Out, Scalar, Scalar, Scalar, Scalar}) {
		t.Errorf("reduce %+v", found[3])
	}
	if !strings.Contains(found[5].Blocker, "who frees it") || !strings.Contains(found[6].Blocker, "size is not a parameter") || found[7].Blocker == "" {
		t.Errorf("copy %q, sum16 %q, init %q", found[5].Blocker, found[6].Blocker, found[7].Blocker)
	}
	if !InArchDir("libavutil/x86/cpu.c") || InArchDir("libavutil/crc.c") || InArchDir("x86.c") {
		t.Error("InArchDir")
	}
	if facts := (Plugin{}).Scan("libavutil/x86/cpu.c", "int f(void) { return 1; }\n"); len(facts.Risks[risks.PlatformSpecific]) == 0 {
		t.Errorf("a file under x86/ is platform-specific: %v", facts.Risks)
	}
	if facts := (Plugin{}).Scan("libavutil/crc.c", "int f(void) { return 1; }\n"); len(facts.Risks[risks.PlatformSpecific]) != 0 {
		t.Errorf("crc.c is not: %v", facts.Risks)
	}
}

// counts_the_implementations_ported_functions_call (lang/c.rs:1391).
func TestParityCountsTheImplementationsPortedFunctionsCall(t *testing.T) {
	root := t.TempDir()
	for p, text := range map[string]string{
		"lib/crc.h":   "unsigned crc(const unsigned char *b, unsigned long n);\n",
		"lib/crc.c":   "unsigned crc(const unsigned char *b, unsigned long n) { return n; }\n",
		"lib/print.h": "void print(const char *s);\n",
		"lib/print.c": "void print(const char *s) {}\n",
		"lib/wrap.c": "#include \"lib/crc.h\"\n#include \"print.h\"\n" +
			"unsigned one(const unsigned char *b, unsigned long n) { return crc(b, n); }\n" +
			"void kept(const char *s) { print(s); }\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, p), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := CalledImplementations(root, "lib/wrap.c", []string{"one"}); !reflect.DeepEqual(got, []string{"lib/crc.c"}) {
		t.Errorf("one: %v", got)
	}
	if got := CalledImplementations(root, "lib/wrap.c", []string{"one", "kept"}); len(got) != 2 {
		t.Errorf("one and kept: %v", got)
	}
}
