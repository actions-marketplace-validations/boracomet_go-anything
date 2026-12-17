package codegen

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/java"
	"github.com/boracomet/go-anything/internal/syntax"
)

func init() { Wrappers.Register(core.LangJava, javaWrapper{}) }

// javaWrapper is Java's Wrapper: under `java/` in the port module, one class per class of the
// unit with ported methods, with the original's package, name and `public static` signatures
// (`throws` included), each calling the Go library through the FFM API (`java.lang.foreign`,
// final since Java 22) in `goanything/Native<Lib>.java`. Compile them in place of the original
// classes. rust-anything's `codegen_java.rs`, which loads its Rust library through JNI: a Go
// c-shared library exports plain C symbols, which FFM calls with no C glue of its own.
type javaWrapper struct{}

func (javaWrapper) Files(m *core.Manifest, root string, _ bool) (map[string][]byte, error) {
	return JavaWrapperFiles(m, root)
}

// A Java null crosses back as null (Optional.empty); numbers are ints and doubles as Java writes
// them; there is no binary wire for Java yet.
func (javaWrapper) NoneIsNull() bool           { return true }
func (javaWrapper) WireBytes() bool            { return false }
func (javaWrapper) FloatNumbers() bool         { return false }
func (javaWrapper) BatchCheckEncoders() string { return "" }
func (javaWrapper) NothingType() string        { return "void" }
func (javaWrapper) BytesType() string          { return "" }

//go:embed java_json.java.txt
var javaJSON string

//go:embed java_error.java.txt
var javaError string

//go:embed java_panic.java.txt
var javaPanic string

// JavaSupport are the classes of package `goanything` every Java wrapper and the driver use:
// the JSON codec, the error rebuilding and GoPanic, by file name.
func JavaSupport() map[string]string {
	return map[string]string{
		"GoAnythingJson.java":  javaJSON,
		"GoAnythingError.java": javaError,
		"GoPanic.java":         javaPanic,
	}
}

// JavaDir is the wrapper's folder in the port module.
const JavaDir = "java"

// JavaNative is the class that loads the library: `NativeTextkitGo` in package `goanything`.
func JavaNative(m *core.Manifest) string {
	var b strings.Builder
	b.WriteString("Native")
	for _, part := range strings.FieldsFunc(LibName(m), func(r rune) bool { return r == '_' || r == '-' || r == '.' }) {
		b.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}
	return b.String()
}

// JavaDecls are the declarations of the manifest's exports in the original, by export name.
func JavaDecls(m *core.Manifest, root string) (map[string]java.Decl, error) {
	out := map[string]java.Decl{}
	byFile := map[string][]java.Decl{}
	for _, e := range m.Exports {
		decls, ok := byFile[e.File]
		if !ok {
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(e.File)))
			if err != nil {
				return nil, fmt.Errorf("the Java wrapper is written from the original's declarations: %w", err)
			}
			decls = java.Decls(data)
			byFile[e.File] = decls
		}
		found := false
		for _, d := range decls {
			if d.Name == e.Name && d.Line == e.Line {
				out[e.Name] = d
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("`%s` is not declared at %s:%d any more: run `%s bridge --force` again", e.Name, e.File, e.Line, core.Name)
		}
	}
	return out, nil
}

// JavaTargets maps each export to the class and method the driver calls: `["com.x.Strings",
// "slugify"]`.
func JavaTargets(m *core.Manifest, root string) (map[string][2]string, error) {
	decls, err := JavaDecls(m, root)
	if err != nil {
		return nil, err
	}
	out := map[string][2]string{}
	for name, d := range decls {
		out[name] = [2]string{d.Class, d.Name}
	}
	return out, nil
}

// boxed is a Java type usable as a type argument: `int` is `Integer`.
func boxed(t string) string {
	switch strings.TrimSpace(t) {
	case "int":
		return "Integer"
	case "long":
		return "Long"
	case "short":
		return "Short"
	case "byte":
		return "Byte"
	case "double":
		return "Double"
	case "float":
		return "Float"
	case "boolean":
		return "Boolean"
	case "char":
		return "Character"
	}
	return strings.TrimSpace(t)
}

// javaNullable reports whether a Java type is a reference, which may be null: not a primitive.
func javaNullable(t string) bool {
	switch strings.TrimSpace(t) {
	case "int", "long", "short", "byte", "double", "float", "boolean", "char":
		return false
	}
	return true
}

func packageOf(class string) string {
	if i := strings.LastIndex(class, "."); i >= 0 {
		return class[:i]
	}
	return ""
}

// javaImports are the original file's import declarations, as written: the wrapper's
// signatures use the original's types by the names the original imported them under.
func javaImports(source []byte) []string {
	tree, err := syntax.Parse(syntax.Java, source)
	if err != nil {
		return nil
	}
	defer tree.Close()
	var out []string
	for _, n := range syntax.NamedChildren(tree.Root()) {
		if n.Kind() == "import_declaration" {
			out = append(out, strings.Join(strings.Fields(syntax.Text(n, source)), " "))
		}
	}
	return out
}

func javaStr(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// JavaWrapperFiles are the wrapper's files by path relative to the port module.
func JavaWrapperFiles(m *core.Manifest, root string) (map[string][]byte, error) {
	funcs, err := Plan(m)
	if err != nil {
		return nil, err
	}
	decls, err := JavaDecls(m, root)
	if err != nil {
		return nil, err
	}
	native := JavaNative(m)
	type class struct {
		name    string
		file    string
		methods []string
	}
	var order []string
	classes := map[string]*class{}
	packages := map[string]bool{}
	for _, f := range funcs {
		e := f.Export
		d := decls[e.Name]
		packages[packageOf(d.Class)] = true
		c, ok := classes[d.Class]
		if !ok {
			c = &class{name: d.Class, file: e.File}
			classes[d.Class] = c
			order = append(order, d.Class)
		}
		params := make([]string, len(d.Params))
		args := make([]string, len(d.Params))
		for i, p := range d.Params {
			params[i] = d.Types[i] + " " + p
			args[i] = p
		}
		answer := "__goAnything"
		var body strings.Builder
		callArgs := ""
		if len(args) > 0 {
			callArgs = ", " + strings.Join(args, ", ")
		}
		// A null where the port takes a value is Java's NullPointerException, thrown before Go
		// runs; an Optional stays optional.
		for i, p := range d.Params {
			if javaNullable(d.Types[i]) && !strings.HasSuffix(f.Params[i].TSType, "| undefined") {
				fmt.Fprintf(&body, "        java.util.Objects.requireNonNull(%s, %s);\n", p, javaStr(p))
			}
		}
		fmt.Fprintf(&body, "        java.util.Map<String, Object> %s = goanything.%s.call(%s%s);\n", answer, native, javaStr(e.Name), callArgs)
		for i, p := range f.Params {
			if p.Mutated {
				fmt.Fprintf(&body, "        goanything.GoAnythingJson.writeBack(%s, goanything.%s.after(%s, %s, new goanything.GoAnythingJson.TypeRef<%s>() {}.type()));\n",
					d.Params[i], native, answer, javaStr(p.Name), boxed(d.Types[i]))
			}
		}
		if d.Return == "void" {
			fmt.Fprintf(&body, "        goanything.%s.finish(%s, void.class);\n", native, answer)
		} else {
			fmt.Fprintf(&body, "        return (%[1]s) goanything.%[2]s.finish(%[3]s, new goanything.GoAnythingJson.TypeRef<%[1]s>() {}.type());\n", boxed(d.Return), native, answer)
		}
		throws := ""
		if d.Throws != "" {
			throws = " " + d.Throws
		}
		simple := d.Class[strings.LastIndex(d.Class, ".")+1:]
		c.methods = append(c.methods, fmt.Sprintf("    /** The Go port of `%s.%s` (`%s:%d`). */\n    @SuppressWarnings(\"unchecked\")\n    public static %s %s(%s)%s {\n%s    }\n",
			simple, d.Name, e.File, e.Line, d.Return, d.Name, strings.Join(params, ", "), throws, body.String()))
	}
	files := map[string][]byte{}
	for _, name := range order {
		c := classes[name]
		pkg, simple := packageOf(name), name[strings.LastIndex(name, ".")+1:]
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(c.file)))
		if err != nil {
			return nil, err
		}
		var out strings.Builder
		out.WriteString("// Generated by go-anything: the Go port of `" + name + "`. Regenerate with `go-anything refresh`.\n")
		if pkg != "" {
			fmt.Fprintf(&out, "package %s;\n", pkg)
		}
		if imports := javaImports(data); len(imports) > 0 {
			out.WriteString("\n" + strings.Join(imports, "\n") + "\n")
		}
		fmt.Fprintf(&out, "\n/** The Go port of `%s`, generated by go-anything: the same static methods. */\npublic final class %s {\n    private %s() {}\n\n%s}\n",
			simple, simple, simple, strings.Join(c.methods, "\n"))
		path := JavaDir + "/" + simple + ".java"
		if pkg != "" {
			path = JavaDir + "/" + strings.ReplaceAll(pkg, ".", "/") + "/" + simple + ".java"
		}
		files[path] = []byte(out.String())
	}
	var pkgs []string
	for p := range packages {
		pkgs = append(pkgs, javaStr(p))
	}
	sort.Strings(pkgs)
	files[JavaDir+"/goanything/"+native+".java"] = []byte(javaNativeSource(m, native, pkgs))
	for name, text := range JavaSupport() {
		files[JavaDir+"/goanything/"+name] = []byte(text)
	}
	return files, nil
}

// javaNativeSource is the class that loads the Go library with FFM and calls its JSON entry
// point (docs/wire.md, "The C ABI").
func javaNativeSource(m *core.Manifest, native string, packages []string) string {
	lib := LibName(m)
	return fmt.Sprintf(`// Generated by go-anything: calls the Go port of `+"`%[1]s`"+` through the FFM API.
package goanything;

import java.io.File;
import java.lang.foreign.Arena;
import java.lang.foreign.FunctionDescriptor;
import java.lang.foreign.Linker;
import java.lang.foreign.MemorySegment;
import java.lang.foreign.SymbolLookup;
import java.lang.foreign.ValueLayout;
import java.lang.invoke.MethodHandle;
import java.lang.reflect.Type;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.util.Arrays;
import java.util.List;
import java.util.Map;

/**
 * Loads the Go library {@code %[2]s} (built by {@code go-anything build} into the port module's
 * {@code build/}) with the FFM API and calls {@code GoAnythingCall}. The library is found
 * through the system property {@code go-anything.lib.%[2]s} (its path), else the environment
 * variable {@code GO_ANYTHING_LIB_%[3]s}, else in {@code java.library.path}. Run with
 * {@code --enable-native-access=ALL-UNNAMED}, or Java warns on standard error.
 */
public final class %[4]s {
    private %[4]s() {}

    private static final String LIB = "%[2]s";
    private static final String[] PACKAGES = {%[5]s};
    // Android's runtime (ART) has no FFM API: there the library is a JNI library (built by
    // `+"`go-anything build --profile android`"+`), loaded with System.load or System.loadLibrary. The
    // two ways live in nested classes, so ART never loads the FFM one.
    private static final boolean ANDROID = "The Android Project".equals(System.getProperty("java.vendor"));

    /** The JNI entry point the Android library exports ({@code go-anything build --profile android}). */
    static final class Jni {
        private Jni() {}

        private static boolean loaded;

        static synchronized void load() {
            if (loaded) {
                return;
            }
            String property = System.getProperty("go-anything.lib." + LIB);
            if (property != null && !property.isEmpty()) {
                System.load(property);
            } else {
                System.loadLibrary(LIB);
            }
            loaded = true;
        }

        static native byte[] call(byte[] request);
    }

    /** The library loaded with the FFM API, on a desktop JVM. */
    static final class Ffm {
        private Ffm() {}

        private static volatile MethodHandle call;
        private static MethodHandle free;

        private static Path locate() {
            String property = System.getProperty("go-anything.lib." + LIB);
            if (property != null && !property.isEmpty()) {
                return Paths.get(property);
            }
            String env = System.getenv("GO_ANYTHING_LIB_%[3]s");
            if (env != null && !env.isEmpty()) {
                return Paths.get(env);
            }
            String file = System.mapLibraryName(LIB);
            for (String dir : System.getProperty("java.library.path", "").split(File.pathSeparator)) {
                if (!dir.isEmpty() && Files.isRegularFile(Paths.get(dir, file))) {
                    return Paths.get(dir, file);
                }
            }
            throw new UnsatisfiedLinkError("go-anything: no " + file + ": set -Dgo-anything.lib." + LIB
                + "=<port module>/build/" + file + " (run `+"`go-anything build`"+` first)");
        }

        private static synchronized void load() {
            if (call != null) {
                return;
            }
            SymbolLookup lookup = SymbolLookup.libraryLookup(locate(), Arena.global());
            Linker linker = Linker.nativeLinker();
            free = linker.downcallHandle(lookup.find("GoAnythingFree").orElseThrow(),
                FunctionDescriptor.ofVoid(ValueLayout.ADDRESS));
            call = linker.downcallHandle(lookup.find("GoAnythingCall").orElseThrow(),
                FunctionDescriptor.of(ValueLayout.ADDRESS, ValueLayout.ADDRESS, ValueLayout.JAVA_LONG, ValueLayout.ADDRESS));
        }

        static byte[] call(byte[] request, String name) {
            if (call == null) {
                load();
            }
            try (Arena arena = Arena.ofConfined()) {
                MemorySegment in = arena.allocate(request.length + 1);
                MemorySegment.copy(request, 0, in, ValueLayout.JAVA_BYTE, 0, request.length);
                MemorySegment length = arena.allocate(ValueLayout.JAVA_LONG);
                MemorySegment out = (MemorySegment) call.invokeExact(in, (long) request.length, length);
                if (out.equals(MemorySegment.NULL)) {
                    throw new GoPanic("go-anything: no answer from `+"`\" + name + \"`"+`");
                }
                long n = length.get(ValueLayout.JAVA_LONG, 0);
                byte[] bytes = out.reinterpret(n).toArray(ValueLayout.JAVA_BYTE);
                free.invokeExact(out);
                return bytes;
            } catch (GoPanic e) {
                throw e;
            } catch (Throwable e) {
                throw new GoPanic("go-anything: calling the Go library failed: " + e);
            }
        }
    }

    /** Sends one request and returns the answer: {@code ok}, {@code error} or {@code panic}, {@code args_after}, {@code stdout}. */
    @SuppressWarnings("unchecked")
    public static Map<String, Object> call(String name, Object... args) {
        byte[] request = ("{\"fn\":" + GoAnythingJson.write(name) + ",\"args\":"
            + GoAnythingJson.write(Arrays.asList(args)) + "}").getBytes(StandardCharsets.UTF_8);
        byte[] bytes;
        if (ANDROID) {
            Jni.load();
            bytes = Jni.call(request);
            if (bytes == null) {
                throw new GoPanic("go-anything: no answer from `+"`\" + name + \"`"+`");
            }
        } else {
            bytes = Ffm.call(request, name);
        }
        return (Map<String, Object>) GoAnythingJson.parse(new String(bytes, StandardCharsets.UTF_8));
    }

    /** The value a changed argument has after the call, converted to its declared type. */
    @SuppressWarnings("unchecked")
    public static Object after(Map<String, Object> answer, String param, Type type) {
        Object after = answer.get("args_after");
        if (!(after instanceof Map) || !((Map<String, Object>) after).containsKey(param)) {
            return null;
        }
        return GoAnythingJson.convert(((Map<String, Object>) after).get(param), type);
    }

    /**
     * What a call gave back: what it printed goes to {@code System.out}, then its error is thrown
     * (a checked exception too, which the wrapper's method declares) or its result returned.
     */
    public static Object finish(Map<String, Object> answer, Type type) {
        Object stdout = answer.get("stdout");
        if (stdout instanceof String && !((String) stdout).isEmpty()) {
            System.out.print((String) stdout);
        }
        if (answer.containsKey("panic")) {
            throw new GoPanic("Go panic: " + answer.get("panic"));
        }
        if (answer.containsKey("error")) {
            throw GoAnythingError.sneaky(GoAnythingError.from(String.valueOf(answer.get("error")), PACKAGES, %[4]s.class.getClassLoader()));
        }
        if (type == void.class) {
            return null;
        }
        return GoAnythingJson.convert(answer.get("ok"), type);
    }
}
`, m.Unit, lib, strings.ToUpper(lib), native, strings.Join(packages, ", "))
}

// JavaShadowClass is the shadow class's simple name, in package `goanything`, for the module
// name's stem (`textkit` of `textkit-go`): `ShadowTextkit`.
func JavaShadowClass(stem string) string {
	return "Shadow" + strings.TrimPrefix(JavaNative(&core.Manifest{ModuleName: stem}), "Native")
}

// JavaShadowSource is the shadow class (rust-anything's `codegen_java::shadows`): the same
// static methods as the ported ones, each running the original and the Go port, returning the
// original's answer (or throwing its exception) and counting the calls where the port answered
// something else. `-Dgo-anything.mode=old` (or GO_ANYTHING_MODE) runs the original only, `new`
// the port only. Compile it with the original classes, not the wrapper classes, and with
// java/goanything/. It compares results and exception classes, not what a call prints.
func JavaShadowSource(m *core.Manifest, root, killSwitch, modeEnv string) (string, error) {
	funcs, err := Plan(m)
	if err != nil {
		return "", err
	}
	decls, err := JavaDecls(m, root)
	if err != nil {
		return "", err
	}
	native, class := JavaNative(m), JavaShadowClass(strings.TrimSuffix(m.ModuleName, core.ModuleSuffix))
	// The original's imports, and its packages: the signatures use the original's types by the
	// names its files import them under, and its own classes by their simple names.
	importSet := map[string]bool{}
	for _, e := range m.Exports {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(e.File)))
		if err != nil {
			return "", err
		}
		for _, imp := range javaImports(data) {
			importSet[imp] = true
		}
		if pkg := packageOf(decls[e.Name].Class); pkg != "" {
			importSet["import "+pkg+".*;"] = true
		}
	}
	var imports []string
	for imp := range importSet {
		imports = append(imports, imp)
	}
	sort.Strings(imports)
	var methods strings.Builder
	for _, f := range funcs {
		d := decls[f.Export.Name]
		params := make([]string, len(d.Params))
		for i, p := range d.Params {
			params[i] = d.Types[i] + " " + p
		}
		args := strings.Join(d.Params, ", ")
		callArgs := ""
		if args != "" {
			callArgs = ", " + args
		}
		throws := ""
		if d.Throws != "" {
			throws = " " + d.Throws
		}
		void := d.Return == "void"
		typ := "void.class"
		if !void {
			typ = fmt.Sprintf("new GoAnythingJson.TypeRef<%s>() {}.type()", boxed(d.Return))
		}
		fmt.Fprintf(&methods, "\n    /** `%s.%s`, shadowed by its Go port. */\n    @SuppressWarnings(\"unchecked\")\n    public static %s %s(%s)%s {\n", d.Class, d.Name, d.Return, d.Name, strings.Join(params, ", "), throws)
		// The method's own locals carry a prefix and its fields their class, so a source parameter
		// named `type`, `port`, `result`, `thrown`, `t` or `MODE` cannot hide them.
		fmt.Fprintf(&methods, "        java.lang.reflect.Type __goType = %s;\n", typ)
		fmt.Fprintf(&methods, "        if (%s.MODE.equals(\"new\")) {\n            %s%s.finish(%s.call(%s%s), __goType);\n", class, map[bool]string{true: "", false: "return (" + boxed(d.Return) + ") "}[void], native, native, javaStr(d.Name), callArgs)
		if void {
			methods.WriteString("            return;\n")
		}
		methods.WriteString("        }\n")
		fmt.Fprintf(&methods, "        java.util.Map<String, Object> __goPort = %s.MODE.equals(\"shadow\") ? %s.call(%s%s) : null;\n", class, native, javaStr(d.Name), callArgs)
		methods.WriteString("        Object __goResult = null;\n        Throwable __goThrown = null;\n        try {\n")
		if void {
			fmt.Fprintf(&methods, "            %s.%s(%s);\n", d.Class, d.Name, args)
		} else {
			fmt.Fprintf(&methods, "            __goResult = %s.%s(%s);\n", d.Class, d.Name, args)
		}
		methods.WriteString("        } catch (Throwable __goT) {\n            __goThrown = __goT;\n        }\n")
		fmt.Fprintf(&methods, "        if (__goPort != null) {\n            compare(%s, __goResult, __goThrown, __goPort, __goType);\n        }\n", javaStr(d.Name))
		methods.WriteString("        if (__goThrown != null) {\n            throw GoAnythingError.sneaky(__goThrown);\n        }\n")
		if !void {
			fmt.Fprintf(&methods, "        return (%s) __goResult;\n", boxed(d.Return))
		}
		methods.WriteString("    }\n")
	}
	return fmt.Sprintf(`// Generated by go-anything: runs `+"`%[1]s`"+` and its Go port side by side.
package goanything;

import java.util.concurrent.atomic.AtomicLong;
%[6]s
/**
 * The ported static methods of `+"`%[1]s`"+`, each running the original and the Go port: call
 * these in place of the original's methods. -Dgo-anything.mode=old (or the environment variable
 * %[3]s=old) runs the original only; shadow (the default) returns the original's answer and
 * compares the port's with it; new runs the port only. %[4]s=original also runs the original
 * only. Counts are in CALLS and MISMATCHES; the first 10 mismatches go to standard error.
 */
public final class %[2]s {
    private %[2]s() {}

    static final String MODE = mode();
    public static final AtomicLong CALLS = new AtomicLong();
    public static final AtomicLong MISMATCHES = new AtomicLong();

    private static String mode() {
        if ("original".equals(System.getenv("%[4]s"))) {
            return "old";
        }
        String mode = System.getProperty("go-anything.mode", System.getenv("%[3]s"));
        return mode == null || mode.isEmpty() ? "shadow" : mode;
    }

    private static void compare(String name, Object result, Throwable thrown, java.util.Map<String, Object> port, java.lang.reflect.Type type) {
        CALLS.incrementAndGet();
        String expected = thrown != null ? "throws " + thrown.getClass().getSimpleName() : GoAnythingJson.write(result);
        String actual;
        if (port.containsKey("panic")) {
            actual = "Go panic: " + port.get("panic");
        } else if (port.containsKey("error")) {
            String error = String.valueOf(port.get("error"));
            int colon = error.indexOf(": ");
            String cls = colon > 0 ? error.substring(0, colon) : error;
            actual = "throws " + cls.substring(cls.lastIndexOf('.') + 1);
        } else {
            try {
                actual = type == void.class ? "null" : GoAnythingJson.write(GoAnythingJson.convert(port.get("ok"), type));
            } catch (RuntimeException e) {
                actual = "an answer that does not convert: " + e.getMessage();
            }
        }
        if (!expected.equals(actual) && MISMATCHES.incrementAndGet() <= 10) {
            System.err.println("[go-anything] mismatch in " + name + ": expected " + expected + ", got " + actual);
        }
    }
%[5]s}
`, m.Unit, class, modeEnv, killSwitch, methods.String(), strings.Join(imports, "\n")+"\n"), nil
}

// JNIClass is the class whose static native `call(byte[])` the Android library implements
// (`build --profile android`), in JNI's spelling (slashes, `$` for a nested class): Java's
// `goanything/<Native>$Jni`, Kotlin's `goanything/<lib>/GAJni`. Empty for other languages.
func JNIClass(m *core.Manifest) string {
	switch m.Language {
	case core.LangJava:
		return "goanything/" + JavaNative(m) + "$Jni"
	case core.LangKotlin:
		return "goanything/" + LibName(m) + "/GAJni"
	}
	return ""
}

// JNISymbol is the C name of the JNI function for `method` of class (JNIClass's spelling), as the
// JNI specification mangles it: `_` is `_1`, `$` and other non-ASCII-alphanumerics `_0xxxx`, and
// each `/` a `_`.
func JNISymbol(class, method string) string {
	var b strings.Builder
	b.WriteString("Java_")
	mangle := func(s string) {
		for _, r := range s {
			switch {
			case r == '/':
				b.WriteByte('_')
			case r == '_':
				b.WriteString("_1")
			case r == ';':
				b.WriteString("_2")
			case r == '[':
				b.WriteString("_3")
			case r < 0x80 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'):
				b.WriteRune(r)
			default:
				fmt.Fprintf(&b, "_0%04x", r)
			}
		}
	}
	mangle(class)
	b.WriteByte('_')
	mangle(method)
	return b.String()
}

// JNIGlue is the C file the Android build adds to the port module (`goanything_jni_android.c`,
// compiled for GOOS=android only): the JNI function JNIClass declares, handing the request to
// GoAnythingCall and the answer back as a byte[].
func JNIGlue(m *core.Manifest) string {
	return `// Code generated by ` + core.Name + ` build --profile android. DO NOT EDIT.
// The JNI entry point of the Android library: ` + strings.ReplaceAll(JNIClass(m), "/", ".") + `.call(byte[]) answers
// through ` + core.ABICall + ` (docs/wire.md). Built for GOOS=android only (the file name says so).
#include <jni.h>
#include <stddef.h>
#include "_cgo_export.h"

JNIEXPORT jbyteArray JNICALL ` + JNISymbol(JNIClass(m), "call") + `(JNIEnv *env, jclass cls, jbyteArray request) {
  (void)cls;
  jsize n = (*env)->GetArrayLength(env, request);
  jbyte *in = (*env)->GetByteArrayElements(env, request, NULL);
  if (in == NULL) {
    return NULL;
  }
  size_t outLen = 0;
  char *out = ` + core.ABICall + `((char *)in, (size_t)n, &outLen);
  (*env)->ReleaseByteArrayElements(env, request, in, JNI_ABORT);
  if (out == NULL) {
    return NULL;
  }
  jbyteArray answer = (*env)->NewByteArray(env, (jsize)outLen);
  if (answer != NULL) {
    (*env)->SetByteArrayRegion(env, answer, 0, (jsize)outLen, (const jbyte *)out);
  }
  ` + core.ABIFree + `(out);
  return answer;
}
`
}
