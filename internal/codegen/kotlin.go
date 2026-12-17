package codegen

import (
	_ "embed"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/lang/kotlin"
)

func init() { Wrappers.Register(core.LangKotlin, kotlinWrapper{}) }

// kotlinWrapper is Kotlin's Wrapper. rust-anything writes Java JNI classes for Kotlin (a Kotlin
// static method is callable from Java, `codegen_kotlin.rs`); go-anything's port is a C shared
// library, which the JVM loads with the Foreign Function & Memory API (java.lang.foreign, final
// since Java 22), and the wrapper is Kotlin itself:
//
//   - `kotlin/<path of the original file>`: the original file, unchanged except that the body of
//     each ported function calls the Go library. Its package, `@file:JvmName`, signatures and
//     defaults are the original's, so callers compiled against the original (`$default` methods
//     included) run unchanged on it, and what stays in Kotlin in that file stays as it was.
//   - `kotlin/goanything/<lib>/GoAnything.kt`: the runtime the bodies call (a JSON codec, the
//     conversions of the carried types, the library loaded through FFM).
//
// Compile the wrapper files in place of the original files, and run with
// `--enable-native-access=ALL-UNNAMED -Dgo-anything.lib.<lib>=build/lib<lib>.dylib`.
type kotlinWrapper struct{}

func (kotlinWrapper) Files(m *core.Manifest, root string, _ bool) (map[string][]byte, error) {
	return KotlinWrapperFiles(m, root)
}

// A Kotlin null crosses as JSON null; numbers keep int and float apart; no binary wire.
func (kotlinWrapper) NoneIsNull() bool           { return true }
func (kotlinWrapper) WireBytes() bool            { return false }
func (kotlinWrapper) FloatNumbers() bool         { return false }
func (kotlinWrapper) BatchCheckEncoders() string { return "" }
func (kotlinWrapper) NothingType() string        { return "void" }
func (kotlinWrapper) BytesType() string          { return "" }

//go:embed kotlin_runtime.kt.txt
var kotlinRuntimeText string

// KotlinPackage is the package of the runtime: `goanything.<lib>`, one per port module.
func KotlinPackage(m *core.Manifest) string { return "goanything." + LibName(m) }

// KotlinRuntimePath is the runtime's path in the port module.
func KotlinRuntimePath(m *core.Manifest) string {
	return path.Join("kotlin", "goanything", LibName(m), "GoAnything.kt")
}

// KotlinWrapperPath is the wrapper file that stands for the original file `file` (relative to
// the original's root).
func KotlinWrapperPath(file string) string { return path.Join("kotlin", filepath.ToSlash(file)) }

// KotlinDecls reads each export's declaration from the original's files, by file and line.
func KotlinDecls(m *core.Manifest, root string) (map[string]kotlin.Decl, error) {
	out := map[string]kotlin.Decl{}
	read := map[string]bool{}
	for _, e := range m.Exports {
		if !read[e.File] {
			read[e.File] = true
			data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(e.File)))
			if err != nil {
				return nil, fmt.Errorf("the Kotlin wrapper is written from the original's declarations: %w", err)
			}
			_, decls := kotlin.Read(e.File, data)
			for _, d := range decls {
				out[fmt.Sprintf("%s:%d", e.File, d.Line)] = d
			}
		}
		d, ok := out[fmt.Sprintf("%s:%d", e.File, e.Line)]
		if !ok || d.Name != e.Name {
			return nil, fmt.Errorf("`%s` is not declared at %s:%d any more: run `%s bridge --force` again", e.Name, e.File, e.Line, core.Name)
		}
	}
	return out, nil
}

func kotlinDecl(decls map[string]kotlin.Decl, e core.Export) kotlin.Decl {
	return decls[fmt.Sprintf("%s:%d", e.File, e.Line)]
}

// KotlinRuntime is the runtime's source for the manifest: the error classes a port names are
// looked up in the original's packages first, then in Java's and Kotlin's.
func KotlinRuntime(m *core.Manifest, decls map[string]kotlin.Decl) string {
	prefixes := []string{`""`}
	seen := map[string]bool{}
	var pkgs []string
	for _, d := range decls {
		if d.Package != "" && !seen[d.Package] {
			seen[d.Package] = true
			pkgs = append(pkgs, d.Package)
		}
	}
	sort.Strings(pkgs)
	for _, p := range pkgs {
		prefixes = append(prefixes, kotlinStr(p+"."))
	}
	for _, p := range []string{"java.lang.", "java.util.", "java.io.", "java.time.", "java.util.concurrent.", "java.time.format.", "java.util.regex.", "java.text.", "java.nio.file.", "kotlin.", "kotlin.text."} {
		prefixes = append(prefixes, kotlinStr(p))
	}
	kill := block.KillSwitch(m.ModuleName)
	return strings.NewReplacer("__PACKAGE__", KotlinPackage(m), "__LIB__", LibName(m), "__PREFIXES__", strings.Join(prefixes, ", "),
		"__KILL__", kill, "__MODE__", core.EnvMode).Replace(kotlinRuntimeText)
}

// KotlinWrapperFiles are the wrapper files by path in the port module.
func KotlinWrapperFiles(m *core.Manifest, root string) (map[string][]byte, error) {
	funcs, err := Plan(m)
	if err != nil {
		return nil, err
	}
	decls, err := KotlinDecls(m, root)
	if err != nil {
		return nil, err
	}
	rt := KotlinPackage(m)
	byFile := map[string][]Func{}
	for _, f := range funcs {
		byFile[f.Export.File] = append(byFile[f.Export.File], f)
	}
	files := map[string][]byte{KotlinRuntimePath(m): []byte(KotlinRuntime(m, decls))}
	for file, fs := range byFile {
		text, err := kotlinRewrite(root, file, fs, decls, func(f Func, d kotlin.Decl, _ string) (string, error) {
			return kotlinBody(rt, f, d)
		})
		if err != nil {
			return nil, err
		}
		head := fmt.Sprintf("// The Go port of `%s`, generated by go-anything: the original file, with the\n"+
			"// body of each ported function calling the Go library (through %s).\n"+
			"// Compile it in place of %s. Regenerate with `go-anything refresh`.\n", m.Unit, KotlinRuntimePath(m), file)
		files[KotlinWrapperPath(file)] = append([]byte(head), text...)
	}
	return files, nil
}

// kotlinOriginalBody stands in a generated body for the original body, which is put back after
// the generated lines are indented: re-indenting it could change a multi-line string.
const kotlinOriginalBody = "\x00GO_ANYTHING_ORIGINAL_BODY\x00"

// kotlinRewrite is the original file `file` with the body of each of fs replaced by what body
// returns for it (given the original body's text). The generated lines keep the indentation of
// the line the body starts on (a function of an object).
func kotlinRewrite(root, file string, fs []Func, decls map[string]kotlin.Decl, body func(Func, kotlin.Decl, string) (string, error)) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
	if err != nil {
		return nil, err
	}
	fs = append([]Func(nil), fs...)
	sort.Slice(fs, func(i, j int) bool {
		return kotlinDecl(decls, fs[i].Export).BodyStart > kotlinDecl(decls, fs[j].Export).BodyStart
	})
	text := data
	for _, f := range fs {
		d := kotlinDecl(decls, f.Export)
		original := string(text[d.BodyStart:d.BodyEnd])
		b, err := body(f, d, original)
		if err != nil {
			return nil, err
		}
		lineStart := strings.LastIndexByte(string(text[:d.BodyStart]), '\n') + 1
		indent := ""
		for _, c := range string(text[lineStart:d.BodyStart]) {
			if c != ' ' && c != '\t' {
				break
			}
			indent += string(c)
		}
		b = strings.ReplaceAll(b, "\n", "\n"+indent)
		b = strings.ReplaceAll(b, kotlinOriginalBody, original)
		text = append(append(append([]byte(nil), text[:d.BodyStart]...), b...), text[d.BodyEnd:]...)
	}
	return text, nil
}

// KotlinShadow is the shadow file for a unit whose exports are in one Kotlin file: that file, with
// each ported function's body running the original body (as a local function) and the port, and
// returning the original's answer (GAShadow in the runtime). Functions that print or change their
// arguments run the original only in shadow mode: running both would print or change twice.
func KotlinShadow(m *core.Manifest, root string) (string, error) {
	funcs, err := Plan(m)
	if err != nil {
		return "", err
	}
	decls, err := KotlinDecls(m, root)
	if err != nil {
		return "", err
	}
	file := ""
	for _, f := range funcs {
		if file != "" && f.Export.File != file {
			return "", fmt.Errorf("the Kotlin shadow stands in for one file, and this unit's exports are in %s and %s: bridge each file as its own unit to shadow it", file, f.Export.File)
		}
		file = f.Export.File
	}
	rt := KotlinPackage(m)
	text, err := kotlinRewrite(root, file, funcs, decls, func(f Func, d kotlin.Decl, original string) (string, error) {
		port, err := kotlinBody(rt, f, d)
		if err != nil {
			return "", err
		}
		var params, args []string
		for _, p := range d.Params {
			params = append(params, p.Name+": "+p.Type)
			args = append(args, p.Name)
		}
		effects := "false"
		for _, p := range f.Params {
			if p.Mutated {
				effects = "true"
			}
		}
		if f.Prints {
			effects = "true"
		}
		port = strings.TrimPrefix(port, "= ")
		return fmt.Sprintf("{\n    fun __goOriginal(%s): %s %s\n    return %s.GAShadow.run(%s, %s, { __goOriginal(%s) }) {\n        %s\n    }\n}",
			strings.Join(params, ", "), d.Return, kotlinOriginalBody, rt, kotlinStr(f.Export.Name), effects, strings.Join(args, ", "),
			strings.ReplaceAll(port, "\n", "\n        ")), nil
	})
	if err != nil {
		return "", err
	}
	head := fmt.Sprintf("// Generated by go-anything: runs `%s` and its Go port side by side. Compile it in place of\n"+
		"// %s, with %s. GO_ANYTHING_MODE=old: the original only; shadow (default): the\n"+
		"// original's answer, the port's compared with it; new: the port only. Counts are in\n"+
		"// GAShadow.calls and GAShadow.mismatches; the first 10 mismatches go to standard error.\n", m.Unit, file, KotlinRuntimePath(m))
	// The shadow file has a name of its own, and Kotlin names a file's class after its file: the
	// original's class name is kept with `@file:JvmName`, so callers compiled against it still link.
	if !strings.Contains(string(text), "@file:JvmName") {
		stem := strings.TrimSuffix(path.Base(file), ".kt")
		r := []rune(stem)
		if len(r) > 0 {
			r[0] = unicode.ToUpper(r[0])
		}
		head += fmt.Sprintf("@file:JvmName(%s)\n", kotlinStr(string(r)+"Kt"))
	}
	return head + string(text), nil
}

// kotlinBody is the body that replaces a ported function's: `= run { ... }`, calling the Go
// library, writing changed arguments back into the caller's collections, printing what the port
// printed, then throwing its error or returning its result.
func kotlinBody(rt string, f Func, d kotlin.Decl) (string, error) {
	ret, err := kotlin.ParseType(d.Return, false)
	if err != nil {
		return "", fmt.Errorf("`%s` returns `%s`: %v", f.Export.Name, d.Return, err)
	}
	var args []string
	for _, p := range d.Params {
		args = append(args, p.Name)
	}
	answer := "__goAnswer"
	for _, p := range d.Params {
		for p.Name == answer {
			answer += "_"
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "= run {\n    val %s = %s.GANative.call(%s, listOf<Any?>(%s))\n", answer, rt, kotlinStr(f.Export.Name), strings.Join(args, ", "))
	for i, p := range f.Params {
		if !p.Mutated {
			continue
		}
		t, err := kotlin.ParseType(d.Params[i].Type, true)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "    if (%s.GANative.hasAfter(%s, %s)) %s.gaRefill(%s, %s)\n", rt, answer, kotlinStr(p.Name), rt, p.Name, KotlinDecode(rt, t, fmt.Sprintf("%s.GANative.after(%s, %s)", rt, answer, kotlinStr(p.Name))))
	}
	if ret.Head == "Unit" || ret.Head == "Nothing" {
		fmt.Fprintf(&b, "    %s.GANative.finish(%s) { }\n}", rt, answer)
	} else {
		fmt.Fprintf(&b, "    %s.GANative.finish(%s) { %s }\n}", rt, answer, KotlinDecode(rt, ret, "it"))
	}
	return b.String(), nil
}

// KotlinDecode is the Kotlin expression that converts the JSON value `v` to t, with the runtime's
// functions qualified by rt.
func KotlinDecode(rt string, t kotlin.Type, v string) string {
	if t.Nullable {
		inner := t
		inner.Nullable = false
		return fmt.Sprintf("%s.gaNullable(%s) { %s }", rt, v, KotlinDecode(rt, inner, "it"))
	}
	switch t.Head {
	case "String", "Int", "Long", "Short", "Byte", "Double", "Float", "Boolean", "Unit",
		"IntArray", "LongArray", "DoubleArray", "BooleanArray":
		return fmt.Sprintf("%s.ga%s(%s)", rt, t.Head, v)
	case "Nothing":
		return fmt.Sprintf("%s.gaUnit(%s)", rt, v)
	case "Array":
		return fmt.Sprintf("%s.gaArray<%s>(%s) { %s }", rt, kotlinTypeText(t.Args[0]), v, KotlinDecode(rt, t.Args[0], "it"))
	}
	if t.IsMap() {
		return fmt.Sprintf("%s.gaMap(%s) { %s }", rt, v, KotlinDecode(rt, t.Args[1], "it"))
	}
	return fmt.Sprintf("%s.gaList(%s) { %s }", rt, v, KotlinDecode(rt, t.Args[0], "it"))
}

// kotlinTypeText is t as the driver declares it (an `Array<T>` needs its element type).
func kotlinTypeText(t kotlin.Type) string { return t.String() }

// kotlinStr is a Kotlin string literal.
func kotlinStr(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(s) + `"`
}

// KotlinDriverSource is the driver go-anything compiles with the original's sources (record) or
// with the wrapper (diff): `GoAnythingDriver.kt`, in the root package so it can call a function
// of any package. It reads the inputs file ({"sources", "cases"}), runs each case, and writes to
// file descriptor 3 `{"start": i}` and one JSON line per case (docs/wire.md, "The drivers").
// `bench` times the original here and the port in a child process: both declare the same
// classes, which one JVM cannot hold side by side.
func KotlinDriverSource(m *core.Manifest, root string) (string, error) {
	decls, err := KotlinDecls(m, root)
	if err != nil {
		return "", err
	}
	rt := KotlinPackage(m)
	var arms strings.Builder
	for _, e := range m.Exports {
		d := kotlinDecl(decls, e)
		required := 0
		for i, p := range d.Params {
			if p.Default == "" {
				required = i + 1
			}
		}
		fmt.Fprintf(&arms, "        %s -> {\n", kotlinStr(e.Name))
		fmt.Fprintf(&arms, "            if (a.size < %d || a.size > %d) throw %s.GABadInput(\"`%s` takes %d to %d arguments\")\n", required, len(d.Params), rt, e.Name, required, len(d.Params))
		var held []string
		for i, p := range d.Params {
			t, err := kotlin.ParseType(p.Type, true)
			if err != nil {
				return "", fmt.Errorf("`%s`: parameter `%s`: %v", e.Name, p.Name, err)
			}
			v := fmt.Sprintf("gaArg(a, %d)", i)
			dec := KotlinDecode(rt, t, v)
			if i < required {
				fmt.Fprintf(&arms, "            val p%d: %s = %s\n", i, t.String(), dec)
			} else {
				fmt.Fprintf(&arms, "            val p%d: %s? = if (a.size > %d) %s else null\n", i, t.String(), i, dec)
			}
			held = append(held, fmt.Sprintf("p%d", i))
		}
		fmt.Fprintf(&arms, "            GACall(listOf<Any?>(%s).subList(0, a.size)) {\n", strings.Join(held, ", "))
		fmt.Fprintf(&arms, "                when (a.size) {\n")
		for k := required; k <= len(d.Params); k++ {
			var call []string
			for i := 0; i < k; i++ {
				if i < required {
					call = append(call, fmt.Sprintf("p%d", i))
				} else {
					call = append(call, fmt.Sprintf("p%d!!", i))
					// A nullable parameter with a default keeps the null it was given.
					if t, _ := kotlin.ParseType(d.Params[i].Type, true); t.Nullable {
						call[len(call)-1] = fmt.Sprintf("p%d", i)
					}
				}
			}
			fmt.Fprintf(&arms, "                    %d -> %s(%s)\n", k, d.Path, strings.Join(call, ", "))
		}
		fmt.Fprintf(&arms, "                    else -> throw %s.GABadInput(\"arguments\")\n                }\n            }\n        }\n", rt)
	}
	return strings.NewReplacer("__RT__", rt, "__UNIT__", m.Unit, "__ARMS__", arms.String()).Replace(kotlinDriverText), nil
}

const kotlinDriverText = `// The go-anything driver for ` + "`__UNIT__`" + `, generated: runs recorded cases on the original
// or on the port's wrapper (whichever was compiled with it) and writes what each did.
@file:JvmName("GoAnythingDriver")
@file:Suppress("UNCHECKED_CAST", "UNUSED_VARIABLE", "UNNECESSARY_NOT_NULL_ASSERTION", "USELESS_CAST")

import java.io.ByteArrayOutputStream
import java.io.FileOutputStream
import java.io.OutputStreamWriter
import java.io.PrintStream
import java.nio.charset.StandardCharsets
import java.nio.file.Files
import java.nio.file.Paths

private class GACall(val args: List<Any?>, val run: () -> Any?)

private fun gaArg(a: List<Any?>, i: Int): Any? {
    val v = a[i]
    if (v is Map<*, *> && v.size == 1 && v.containsKey("\$undefined")) throw __RT__.GABadInput("a skipped argument")
    return v
}

private fun gaCase(name: String, a: List<Any?>): GACall? = when (name) {
__ARMS__        else -> null
}

// The arguments of a case without the trailing ` + "`$undefined`" + `s (an argument left out).
private fun gaArgs(c: Map<String, Any?>): MutableList<Any?> {
    val a = ArrayList((c["args"] as? List<Any?>) ?: emptyList())
    while (a.isNotEmpty()) {
        val last = a[a.size - 1]
        if (last is Map<*, *> && last.size == 1 && last.containsKey("\$undefined")) a.removeAt(a.size - 1) else break
    }
    return a
}

private fun gaRun(name: String, c: Map<String, Any?>): LinkedHashMap<String, Any?> {
    val result = LinkedHashMap<String, Any?>()
    val call = try {
        gaCase(name, gaArgs(c))
    } catch (e: __RT__.GABadInput) {
        result["error"] = "TypeError: the arguments do not convert to the parameter types of ` + "`$name`" + `: ${e.message}"
        result["error_type"] = "TypeError"
        return result
    }
    if (call == null) {
        result["missing"] = true
        return result
    }
    val before = __RT__.GAJson.write(call.args)
    val buffer = ByteArrayOutputStream()
    val saved = System.out
    System.setOut(PrintStream(buffer, true, StandardCharsets.UTF_8))
    try {
        result["ok"] = __RT__.GAJson.parse(__RT__.GAJson.write(call.run()))
    } catch (e: StackOverflowError) {
        result["error"] = "stack overflow"
        result["error_type"] = "StackOverflowError"
    } catch (e: Throwable) {
        result["error"] = e.message.toString()
        result["error_type"] = e.javaClass.simpleName
    } finally {
        System.out.flush()
        System.setOut(saved)
    }
    val after = __RT__.GAJson.write(call.args)
    if (after != before) result["args_after"] = __RT__.GAJson.parse(after)
    val printed = buffer.toString(StandardCharsets.UTF_8)
    if (printed.isNotEmpty()) result["stdout"] = printed
    result["now"] = linkedMapOf("args_after" to __RT__.GAJson.parse(after))
    return result
}

// Times whole passes over each function's recorded arguments until minMs milliseconds have
// passed; errors count as calls. Nanoseconds per call, by function.
private fun gaTime(cases: List<Map<String, Any?>>, minMs: Long): LinkedHashMap<String, Pair<Int, Double>> {
    val groups = LinkedHashMap<String, MutableList<GACall>>()
    for (c in cases) {
        val name = c["fn"] as? String ?: continue
        val call = try { gaCase(name, gaArgs(c)) } catch (e: Throwable) { null } ?: continue
        groups.getOrPut(name) { ArrayList() }.add(call)
    }
    val out = LinkedHashMap<String, Pair<Int, Double>>()
    val saved = System.out
    System.setOut(PrintStream(java.io.OutputStream.nullOutputStream()))
    try {
        for ((name, calls) in groups) {
            val once = { for (k in calls) try { k.run() } catch (e: Throwable) {} }
            once()
            var passes = 0
            val start = System.nanoTime()
            while (true) {
                once()
                passes++
                val elapsed = System.nanoTime() - start
                if (elapsed / 1_000_000 >= minMs) {
                    out[name] = Pair(calls.size, elapsed.toDouble() / (passes * calls.size))
                    break
                }
            }
        }
    } finally {
        System.setOut(saved)
    }
    return out
}

fun main(argv: Array<String>) {
    val inputs = __RT__.GAJson.parse(String(Files.readAllBytes(Paths.get(argv[0])), StandardCharsets.UTF_8)) as Map<String, Any?>
    val mode = argv[1]
    val cases = (inputs["cases"] as? List<Any?> ?: emptyList()).map { it as Map<String, Any?> }
    if (mode == "bench-port") {
        val t = gaTime(cases, argv[2].toLong())
        val m = LinkedHashMap<String, Any?>()
        for ((k, v) in t) m[k] = linkedMapOf("cases" to v.first, "ns" to v.second)
        print(__RT__.GAJson.write(m))
        System.out.flush()
        return
    }
    val out = OutputStreamWriter(FileOutputStream("/dev/fd/3"), StandardCharsets.UTF_8)
    fun emit(line: Map<String, Any?>) {
        out.write(__RT__.GAJson.write(line))
        out.write("\n")
        out.flush()
    }
    if (mode == "bench") {
        val minMs = argv[2].toLong()
        val original = gaTime(cases, minMs)
        // argv[3..]: the command that runs this driver compiled with the port.
        val child = ProcessBuilder(argv.drop(3) + listOf(argv[0], "bench-port", argv[2]))
            .redirectError(ProcessBuilder.Redirect.INHERIT).start()
        val answer = String(child.inputStream.readAllBytes(), StandardCharsets.UTF_8)
        if (child.waitFor() != 0) {
            System.err.println("go-anything: the java process that times the port failed")
            kotlin.system.exitProcess(2)
        }
        val port = __RT__.GAJson.parse(answer) as Map<String, Any?>
        val rows = ArrayList<Any?>()
        for ((name, o) in original) {
            val p = port[name] as? Map<String, Any?> ?: continue
            val goNs = __RT__.gaDouble(p["ns"])
            rows.add(linkedMapOf("fn" to name, "cases" to o.first, "original_ns" to o.second, "go_ns" to goNs, "speedup" to o.second / goNs))
        }
        emit(linkedMapOf("rows" to rows))
        return
    }
    for ((index, c) in cases.withIndex()) {
        emit(linkedMapOf("start" to index))
        val name = c["fn"] as? String
        val result = if (name == null) linkedMapOf<String, Any?>("missing" to true) else gaRun(name, c)
        result["i"] = index
        emit(result)
    }
}
`
