package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// rust-anything's tests/java_replay.rs `java_error_lookup_matches_across_json_typed_and_wire_paths`
// on GoAnythingError: packaged, nested and JDK exceptions with a (String) constructor resolve,
// simple names through the unit's own packages too; the others are a RuntimeException of the
// whole text (since upstream 5.3.1 a class without a (String) constructor is built with the recorded
// message too, and java.time.format, java.util.regex, java.text and java.nio.file resolve). One
// difference: a checked exception (java.io.IOException) resolves here, since the wrapper's methods declare what the original's declare.
func TestJavaErrorLookup(t *testing.T) {
	for _, tool := range []string{"javac", "java"} {
		if _, err := exec.LookPath(tool); err != nil || testing.Short() {
			t.Skip("needs a JDK")
		}
	}
	// macOS ships a `javac` that only asks for a JDK to be installed.
	if err := exec.Command("javac", "-version").Run(); err != nil {
		t.Skipf("javac does not run: %v", err)
	}
	root := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("goanything/GoAnythingError.java", javaError)
	write("com/example/TestException.java", "package com.example;\npublic final class TestException extends RuntimeException {\n    public TestException(String message) { super(message); }\n}\n")
	write("com/example/Outer.java", "package com.example;\npublic final class Outer {\n    public static final class InnerException extends RuntimeException {\n        public InnerException(String message) { super(message); }\n    }\n}\n")
	write("com/example/NoMsgException.java", "package com.example;\npublic final class NoMsgException extends RuntimeException {\n    public NoMsgException() { super(\"fixed\"); }\n}\n")
	write("com/example/FieldError.java", "package com.example;\npublic final class FieldError extends RuntimeException {\n    public FieldError(String field, String msg) { super(field + \": \" + msg); }\n}\n")
	write("CheckErrors.java", `import goanything.GoAnythingError;

public class CheckErrors {
    static final String[] PACKAGES = {"com.example"};

    static void check(String type, String msg, Class<?> expected) {
        Throwable t = GoAnythingError.from(type + ": " + msg, PACKAGES, CheckErrors.class.getClassLoader());
        String want = expected == RuntimeException.class ? type + ": " + msg : msg;
        if (t.getClass() != expected || !want.equals(t.getMessage())) {
            throw new AssertionError(type + ": " + t.getClass() + " " + t.getMessage());
        }
    }

    public static void main(String[] args) {
        check("com.example.TestException", "bad", com.example.TestException.class);
        check("TestException", "by its simple name", com.example.TestException.class);
        check("com.example.Outer$InnerException", "nested", com.example.Outer.InnerException.class);
        check("IllegalArgumentException", "bad", IllegalArgumentException.class);
        check("NoSuchElementException", "missing", java.util.NoSuchElementException.class);
        check("DateTimeException", "empty year", java.time.DateTimeException.class);
        check("java.time.DateTimeException", "empty year", java.time.DateTimeException.class);
        check("RejectedExecutionException", "busy", java.util.concurrent.RejectedExecutionException.class);
        check("java.io.IOException", "checked", java.io.IOException.class);
        check("java.lang.String", "not an exception", RuntimeException.class);
        check("com.example.NoMsgException", "no string ctor", com.example.NoMsgException.class);
        check("com.example.FieldError", "bad field", com.example.FieldError.class);
        check("UncheckedIOException", "disk", java.io.UncheckedIOException.class);
        check("DateTimeParseException", "Text 'x' could not be parsed", java.time.format.DateTimeParseException.class);
        check("ParseException", "Unparseable date", java.text.ParseException.class);
        check("NoSuchFileException", "gone", java.nio.file.NoSuchFileException.class);
        check("NoSuchException", "oops", RuntimeException.class);
        check("bad name", "msg", RuntimeException.class);
        check("com.example..Bad", "msg", RuntimeException.class);
        for (String raw : new String[] {"plain error", "IllegalArgumentException:bad", "bad input: 42"}) {
            Throwable plain = GoAnythingError.from(raw, PACKAGES, CheckErrors.class.getClassLoader());
            if (plain.getClass() != RuntimeException.class || !raw.equals(plain.getMessage())) {
                throw new AssertionError("unexpected plain error for " + raw + ": " + plain);
            }
        }
        System.out.println("ok");
    }
}
`)
	var sources []string
	for _, rel := range []string{"goanything/GoAnythingError.java", "com/example/TestException.java", "com/example/Outer.java", "com/example/NoMsgException.java", "com/example/FieldError.java", "CheckErrors.java"} {
		sources = append(sources, filepath.Join(root, filepath.FromSlash(rel)))
	}
	if out, err := exec.Command("javac", append([]string{"-d", filepath.Join(root, "classes")}, sources...)...).CombinedOutput(); err != nil {
		t.Fatalf("javac: %v\n%s", err, out)
	}
	if out, err := exec.Command("java", "-cp", filepath.Join(root, "classes"), "CheckErrors").CombinedOutput(); err != nil || string(out) != "ok\n" {
		t.Fatalf("%v\n%s", err, out)
	}
}
