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

    /** Sends one request and returns the answer: {@code ok}, {@code error} or {@code panic}, {@code args_after}, {@code stdout}. */
    @SuppressWarnings("unchecked")
    public static Map<String, Object> call(String name, Object... args) {
        if (call == null) {
            load();
        }
        byte[] request = ("{\"fn\":" + GoAnythingJson.write(name) + ",\"args\":"
            + GoAnythingJson.write(Arrays.asList(args)) + "}").getBytes(StandardCharsets.UTF_8);
        String text;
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
            text = new String(bytes, StandardCharsets.UTF_8);
        } catch (GoPanic e) {
            throw e;
        } catch (Throwable e) {
            throw new GoPanic("go-anything: calling the Go library failed: " + e);
        }
        return (Map<String, Object>) GoAnythingJson.parse(text);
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
