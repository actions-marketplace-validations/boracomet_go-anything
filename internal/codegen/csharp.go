package codegen

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang/csharp"
)

func init() { Wrappers.Register(core.LangCSharp, csharpWrapper{}) }

// csharpWrapper is C#'s Wrapper: cs/<Name>.cs, the original's classes and `public static`
// methods under `<namespace>.Go`, each calling the Go library through P/Invoke with the JSON wire
// (rust-anything's codegen_csharp.rs, whose classes are under `<namespace>.Rust`). Compile it
// into the app and call the `.Go` classes in place of the originals, or alias them with `using`.
type csharpWrapper struct{}

func (csharpWrapper) Files(m *core.Manifest, root string, _ bool) (map[string][]byte, error) {
	code, err := CSharpWrapper(m, root)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{CSharpWrapperPath(m): []byte(code)}, nil
}

// A C# value reaches the wire as JSON: null is null, numbers as System.Text.Json writes them,
// bytes and paths have no wire marker.
func (csharpWrapper) NoneIsNull() bool           { return true }
func (csharpWrapper) WireBytes() bool            { return false }
func (csharpWrapper) FloatNumbers() bool         { return false }
func (csharpWrapper) BatchCheckEncoders() string { return "" }
func (csharpWrapper) NothingType() string        { return "void" }
func (csharpWrapper) BytesType() string          { return "" }

// csharpCamel is the library name in C# style: `geometry_go` is `GeometryGo`.
func csharpCamel(m *core.Manifest) string {
	var b strings.Builder
	up := true
	for _, c := range LibName(m) {
		switch {
		case c == '_' || c == '-':
			up = true
		case up:
			b.WriteString(strings.ToUpper(string(c)))
			up = false
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// CSharpWrapperPath is the wrapper's file, relative to the port module.
func CSharpWrapperPath(m *core.Manifest) string { return filepath.Join("cs", csharpCamel(m)+".cs") }

// CSharpNative is the class in namespace GoAnything that loads the library.
func CSharpNative(m *core.Manifest) string { return csharpCamel(m) + "Native" }

func csharpCodecClass(m *core.Manifest) string { return csharpCamel(m) + "Codec" }

// CSharpPortNamespace is the namespace of the wrapper classes for an original namespace.
func CSharpPortNamespace(ns string) string {
	if ns == "" {
		return "Go"
	}
	return ns + ".Go"
}

func csharpKey(file string, line int) string { return fmt.Sprintf("%s:%d", file, line) }

// CSharpDecls reads where and how the manifest's exports are declared, by file and line.
func CSharpDecls(m *core.Manifest, root string) (map[string]csharp.Decl, error) {
	out := map[string]csharp.Decl{}
	read := map[string]bool{}
	for _, e := range m.Exports {
		if read[e.File] {
			continue
		}
		read[e.File] = true
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(e.File)))
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", e.File, err)
		}
		_, decls := csharp.Read(e.File, data, nil)
		for _, d := range decls {
			out[csharpKey(e.File, d.Line)] = d
		}
	}
	return out, nil
}

// csharpDecl is the declaration of an export, or the error that says to bridge again.
func csharpDecl(decls map[string]csharp.Decl, e core.Export) (csharp.Decl, error) {
	d, ok := decls[csharpKey(e.File, e.Line)]
	if !ok || d.Name != e.Name {
		return d, fmt.Errorf("`%s` is not declared at %s:%d any more: run `%s bridge --force` again", e.Name, e.File, e.Line, core.Name)
	}
	return d, nil
}

// CSharpTarget is where the driver finds an export: the original's class, the wrapper's, and
// the method.
type CSharpTarget struct {
	Original string `json:"original"`
	Port     string `json:"port"`
	Method   string `json:"method"`
}

// CSharpTargets maps each export's name to its CSharpTarget.
func CSharpTargets(m *core.Manifest, root string) (map[string]CSharpTarget, error) {
	decls, err := CSharpDecls(m, root)
	if err != nil {
		return nil, err
	}
	out := map[string]CSharpTarget{}
	for _, e := range m.Exports {
		d, err := csharpDecl(decls, e)
		if err != nil {
			return nil, err
		}
		port := CSharpPortNamespace(d.Namespace) + "." + d.Class
		out[e.Name] = CSharpTarget{Original: d.Qualified(), Port: port, Method: d.Name}
	}
	return out, nil
}

// csharpUsings are the `using` directives of the files holding the exports, `global using`s left
// out (the project already has them).
func csharpUsings(m *core.Manifest, root string) []string {
	var files []string
	seen := map[string]bool{}
	for _, e := range m.Exports {
		if !seen[e.File] {
			seen[e.File] = true
			files = append(files, e.File)
		}
	}
	sort.Strings(files)
	var out []string
	have := map[string]bool{}
	for _, f := range files {
		data, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		for _, line := range csharp.UsingDirectives(data) {
			if !strings.HasPrefix(line, "global ") && !have[line] {
				have[line] = true
				out = append(out, line)
			}
		}
	}
	return out
}

// CSharpCodec is the value codec, a static class named class: the wrapper and the driver both
// carry one. NaN, the infinities and -0 cross as {"$num"}, a string holding a lone surrogate as
// {"$utf16"}, a value tuple as an array.
func CSharpCodec(class string) string { return strings.ReplaceAll(csharpCodec, "__CODEC__", class) }

// CSharpWrapper is cs/<Name>.cs.
func CSharpWrapper(m *core.Manifest, root string) (string, error) {
	funcs, err := Plan(m)
	if err != nil {
		return "", err
	}
	decls, err := CSharpDecls(m, root)
	if err != nil {
		return "", err
	}
	native := CSharpNative(m)
	codec := csharpCodecClass(m)
	var out strings.Builder
	fmt.Fprintf(&out, "// The Go port of `%s`, generated by go-anything: the same classes and methods under\n"+
		"// `<namespace>.Go`, each calling the Go library through P/Invoke. Call them in place of\n"+
		"// the originals (or alias them: `using Slug = Acme.Text.Go.Slug;`), with the built library\n"+
		"// (build/lib%s.dylib, .so or .dll) where the app loads native libraries from.\n"+
		"// Regenerate with `go-anything refresh`.\n\n#nullable enable\n\n", m.Unit, LibName(m))
	for _, u := range csharpUsings(m, root) {
		out.WriteString(u + "\n")
	}
	fmt.Fprintf(&out, "\nnamespace GoAnything\n{\n%s\n", CSharpCodec(codec))
	out.WriteString(strings.NewReplacer("__NATIVE__", native, "__CODEC__", codec, "__LIB__", LibName(m)).Replace(csharpNative))
	out.WriteString("}\n")

	type class struct {
		ns, name string
		defs     []string
	}
	var classes []*class
	n := "global::GoAnything." + native
	for _, f := range funcs {
		e := f.Export
		d, err := csharpDecl(decls, e)
		if err != nil {
			return "", err
		}
		var params, args []string
		for _, p := range d.Params {
			s := p.Type + " " + p.Name
			if p.Default != "" {
				s += " = " + p.Default
			}
			params = append(params, s)
			args = append(args, p.Name)
		}
		array := "new object?[] { " + strings.Join(args, ", ") + " }"
		if len(args) == 0 {
			array = "new object?[] { }"
		}
		sig := fmt.Sprintf("public static %s %s(%s)", d.Return, d.Name, strings.Join(params, ", "))
		var def string
		mutated := false
		for _, p := range f.Params {
			mutated = mutated || p.Mutated
		}
		switch {
		case mutated || f.Prints:
			// The answer carries each changed argument, written back into the caller's own
			// collection, and what the call printed, which goes to Console; then the result is
			// returned or the error thrown.
			var body strings.Builder
			// The wrapper's own locals must not take a parameter's name (`answer`, `after_x`).
			taken := map[string]bool{}
			for _, dp := range d.Params {
				taken[dp.Name] = true
			}
			local := func(base string) string {
				for taken[base] {
					base += "_"
				}
				taken[base] = true
				return base
			}
			answer := local("answer")
			fmt.Fprintf(&body, "var %s = %s.Invoke(%s, %s);\n", answer, n, csString(e.Name), array)
			for _, p := range f.Params {
				if !p.Mutated {
					continue
				}
				ty := ""
				for _, dp := range d.Params {
					if dp.Name == p.Name {
						ty = dp.Type
					}
				}
				after := local("after_" + p.Name)
				fmt.Fprintf(&body, "if (%s.After(%s, %s, out var %s))\n{\n    %s.WriteBack(%s, %s.Convert<%s>(%s));\n}\n",
					n, answer, csString(p.Name), after, n, p.Name, n, ty, after)
			}
			if d.Return == "void" {
				fmt.Fprintf(&body, "%s.Finish(%s);", n, answer)
			} else {
				fmt.Fprintf(&body, "return %s.Convert<%s>(%s.Finish(%s));", n, d.Return, n, answer)
			}
			def = sig + "\n{\n" + indent(body.String(), "    ") + "\n}"
		case d.Return == "void":
			def = fmt.Sprintf("%s =>\n    %s.CallVoid(%s, %s);", sig, n, csString(e.Name), array)
		default:
			def = fmt.Sprintf("%s =>\n    %s.Call<%s>(%s, %s);", sig, n, d.Return, csString(e.Name), array)
		}
		ns := CSharpPortNamespace(d.Namespace)
		var c *class
		for _, x := range classes {
			if x.ns == ns && x.name == d.Class {
				c = x
			}
		}
		if c == nil {
			c = &class{ns: ns, name: d.Class}
			classes = append(classes, c)
		}
		c.defs = append(c.defs, def)
	}
	for _, c := range classes {
		fmt.Fprintf(&out, "\nnamespace %s\n{\n    public static class %s\n    {\n", c.ns, c.name)
		for i, def := range c.defs {
			if i > 0 {
				out.WriteByte('\n')
			}
			out.WriteString(indent(def, "        ") + "\n")
		}
		out.WriteString("    }\n}\n")
	}
	return out.String(), nil
}

func indent(text, by string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = by + l
		}
	}
	return strings.Join(lines, "\n")
}

// csString is a C# string literal.
func csString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(s) + `"`
}

const csharpNative = `    internal static class __NATIVE__
    {
        internal const string Library = "__LIB__";

        public sealed class GoPanicException : global::System.Exception
        {
            public GoPanicException(string message) : base("Go panic: " + message) { }
        }

        [global::System.Runtime.InteropServices.DllImport(Library, CallingConvention = global::System.Runtime.InteropServices.CallingConvention.Cdecl)]
        private static extern global::System.IntPtr GoAnythingCall(byte[] request, global::System.UIntPtr len, out global::System.UIntPtr outLen);

        [global::System.Runtime.InteropServices.DllImport(Library, CallingConvention = global::System.Runtime.InteropServices.CallingConvention.Cdecl)]
        private static extern void GoAnythingFree(global::System.IntPtr answer);

        /// <summary>One call of the Go port: {"fn", "args"} in, the whole answer out.</summary>
        internal static global::System.Text.Json.JsonElement Invoke(string name, object?[] args)
        {
            var request = global::System.Text.Encoding.UTF8.GetBytes(
                "{\"fn\":" + global::System.Text.Json.JsonSerializer.Serialize(name) + ",\"args\":" + __CODEC__.Serialize(args) + "}");
            var ptr = GoAnythingCall(request, (global::System.UIntPtr)request.Length, out var size);
            if (ptr == global::System.IntPtr.Zero)
            {
                throw new global::System.InvalidOperationException("go-anything: no answer from ` + "`" + `" + name + "` + "`" + `");
            }
            string text;
            try
            {
                text = global::System.Runtime.InteropServices.Marshal.PtrToStringUTF8(ptr, checked((int)(ulong)size)) ?? "";
            }
            finally
            {
                GoAnythingFree(ptr);
            }
            using var doc = global::System.Text.Json.JsonDocument.Parse(text, __CODEC__.DocumentOptions);
            return doc.RootElement.Clone();
        }

        /// <summary>What a call gave back: what it printed goes to Console, a panic or an error is thrown, else its result.</summary>
        internal static global::System.Text.Json.JsonElement Finish(global::System.Text.Json.JsonElement answer)
        {
            if (answer.TryGetProperty("stdout", out var stdout))
            {
                global::System.Console.Out.Write(stdout.GetString());
            }
            if (answer.TryGetProperty("panic", out var panic))
            {
                throw new GoPanicException(panic.GetString() ?? "");
            }
            if (answer.TryGetProperty("error", out var error))
            {
                throw __CODEC__.Error(error.GetString() ?? "");
            }
            return answer.GetProperty("ok");
        }

        internal static T Call<T>(string name, object?[] args) => Convert<T>(Finish(Invoke(name, args)));

        internal static void CallVoid(string name, object?[] args) => Finish(Invoke(name, args));

        internal static T Convert<T>(global::System.Text.Json.JsonElement e) => __CODEC__.Deserialize<T>(e);

        /// <summary>The value of a parameter after the call, when the call changed it.</summary>
        internal static bool After(global::System.Text.Json.JsonElement answer, string name, out global::System.Text.Json.JsonElement value)
        {
            value = default;
            return answer.TryGetProperty("args_after", out var after) && after.TryGetProperty(name, out value);
        }

        /// <summary>Writes source into the caller's own array, list or dictionary, so the call's change is seen.</summary>
        internal static void WriteBack(object? target, object? source)
        {
            if (target == null || source == null)
            {
                return;
            }
            if (target is global::System.Array t && source is global::System.Array s)
            {
                global::System.Array.Copy(s, t, global::System.Math.Min(s.Length, t.Length));
            }
            else if (target is global::System.Collections.IDictionary td && source is global::System.Collections.IDictionary sd)
            {
                var entries = new global::System.Collections.Generic.List<global::System.Collections.DictionaryEntry>();
                foreach (global::System.Collections.DictionaryEntry e in sd)
                {
                    entries.Add(e);
                }
                td.Clear();
                foreach (var e in entries)
                {
                    td[e.Key] = e.Value;
                }
            }
            else if (target is global::System.Collections.IList tl && source is global::System.Collections.IList sl)
            {
                var items = new global::System.Collections.Generic.List<object?>();
                foreach (var item in sl)
                {
                    items.Add(item);
                }
                tl.Clear();
                foreach (var item in items)
                {
                    tl.Add(item);
                }
            }
            else if (target is global::System.Collections.IEnumerable && source is global::System.Collections.IEnumerable)
            {
                // A set: no index to write at, so it is emptied and filled through its own Add.
                var add = target.GetType().GetMethod("Add");
                var clear = target.GetType().GetMethod("Clear");
                if (add != null && clear != null)
                {
                    clear.Invoke(target, null);
                    foreach (var item in (global::System.Collections.IEnumerable)source)
                    {
                        add.Invoke(target, new[] { item });
                    }
                }
            }
        }
    }
`

const csharpCodec = `    internal static class __CODEC__
    {
        internal static readonly global::System.Text.Json.JsonSerializerOptions Options = Make();

        internal static readonly global::System.Text.Json.JsonDocumentOptions DocumentOptions =
            new global::System.Text.Json.JsonDocumentOptions { MaxDepth = 4096 };

        private static global::System.Text.Json.JsonSerializerOptions Make()
        {
            var o = new global::System.Text.Json.JsonSerializerOptions
            {
                Encoder = global::System.Text.Encodings.Web.JavaScriptEncoder.UnsafeRelaxedJsonEscaping,
                IncludeFields = true,
                MaxDepth = 4096,
            };
            o.Converters.Add(new DoubleConverter());
            o.Converters.Add(new SingleConverter());
            o.Converters.Add(new StringConverter());
            // A value tuple crosses as a JSON array: IncludeFields would otherwise write
            // {"Item1": ...} and the element names would look like data.
            o.Converters.Add(new TupleConverterFactory());
            return o;
        }

        private sealed class TupleConverterFactory : global::System.Text.Json.Serialization.JsonConverterFactory
        {
            public override bool CanConvert(global::System.Type t) =>
                typeof(global::System.Runtime.CompilerServices.ITuple).IsAssignableFrom(t);

            public override global::System.Text.Json.Serialization.JsonConverter CreateConverter(
                global::System.Type t,
                global::System.Text.Json.JsonSerializerOptions o) =>
                (global::System.Text.Json.Serialization.JsonConverter)global::System.Activator.CreateInstance(
                    typeof(TupleConverter<>).MakeGenericType(t), o)!;
        }

        private sealed class TupleConverter<T> : global::System.Text.Json.Serialization.JsonConverter<T>
        {
            public TupleConverter(global::System.Text.Json.JsonSerializerOptions o) { }

            public override T Read(ref global::System.Text.Json.Utf8JsonReader r, global::System.Type t, global::System.Text.Json.JsonSerializerOptions o)
            {
                var types = t.GetGenericArguments();
                if (r.TokenType != global::System.Text.Json.JsonTokenType.StartArray)
                {
                    throw new global::System.Text.Json.JsonException("expected an array of " + types.Length + " values for " + t);
                }
                var values = new object?[types.Length];
                var i = 0;
                while (r.Read() && r.TokenType != global::System.Text.Json.JsonTokenType.EndArray)
                {
                    if (i == types.Length)
                    {
                        throw new global::System.Text.Json.JsonException("more than " + types.Length + " values for " + t);
                    }
                    values[i] = global::System.Text.Json.JsonSerializer.Deserialize(ref r, types[i], o);
                    i++;
                }
                if (i != types.Length)
                {
                    throw new global::System.Text.Json.JsonException(i + " of " + types.Length + " values for " + t);
                }
                return (T)global::System.Activator.CreateInstance(t, values)!;
            }

            public override void Write(global::System.Text.Json.Utf8JsonWriter w, T v, global::System.Text.Json.JsonSerializerOptions o)
            {
                var types = typeof(T).GetGenericArguments();
                w.WriteStartArray();
                var tuple = (global::System.Runtime.CompilerServices.ITuple)v!;
                for (var i = 0; i < tuple.Length; i++)
                {
                    var type = i < types.Length ? types[i] : typeof(object);
                    global::System.Text.Json.JsonSerializer.Serialize(w, tuple[i], type, o);
                }
                w.WriteEndArray();
            }
        }

        private sealed class StringConverter : global::System.Text.Json.Serialization.JsonConverter<string>
        {
            public override bool HandleNull => false;

            public override string? Read(ref global::System.Text.Json.Utf8JsonReader r, global::System.Type t, global::System.Text.Json.JsonSerializerOptions o)
            {
                if (r.TokenType != global::System.Text.Json.JsonTokenType.StartObject)
                {
                    return r.GetString();
                }
                var units = new global::System.Text.StringBuilder();
                var found = false;
                while (r.Read() && r.TokenType != global::System.Text.Json.JsonTokenType.EndObject)
                {
                    var key = r.GetString();
                    r.Read();
                    if (key == "$utf16" && r.TokenType == global::System.Text.Json.JsonTokenType.StartArray)
                    {
                        found = true;
                        while (r.Read() && r.TokenType != global::System.Text.Json.JsonTokenType.EndArray)
                        {
                            units.Append((char)r.GetUInt16());
                        }
                    }
                    else
                    {
                        r.Skip();
                    }
                }
                if (!found)
                {
                    throw new global::System.Text.Json.JsonException("not a string");
                }
                return units.ToString();
            }

            public override void Write(global::System.Text.Json.Utf8JsonWriter w, string v, global::System.Text.Json.JsonSerializerOptions o)
            {
                for (var i = 0; i < v.Length; i++)
                {
                    if (char.IsHighSurrogate(v[i]) && i + 1 < v.Length && char.IsLowSurrogate(v[i + 1]))
                    {
                        i++;
                    }
                    else if (char.IsSurrogate(v[i]))
                    {
                        w.WriteStartObject();
                        w.WriteStartArray("$utf16");
                        foreach (var c in v)
                        {
                            w.WriteNumberValue((int)c);
                        }
                        w.WriteEndArray();
                        w.WriteEndObject();
                        return;
                    }
                }
                w.WriteStringValue(v);
            }
        }

        private static double ReadNumber(ref global::System.Text.Json.Utf8JsonReader r)
        {
            if (r.TokenType != global::System.Text.Json.JsonTokenType.StartObject)
            {
                return r.GetDouble();
            }
            string? v = null;
            while (r.Read() && r.TokenType != global::System.Text.Json.JsonTokenType.EndObject)
            {
                var key = r.GetString();
                r.Read();
                if (key == "$num" && r.TokenType == global::System.Text.Json.JsonTokenType.String)
                {
                    v = r.GetString();
                }
                else
                {
                    r.Skip();
                }
            }
            return v switch
            {
                "NaN" => double.NaN,
                "Infinity" => double.PositiveInfinity,
                "-Infinity" => double.NegativeInfinity,
                "-0" => -0.0,
                _ => throw new global::System.Text.Json.JsonException("not a number"),
            };
        }

        private static void WriteNumber(global::System.Text.Json.Utf8JsonWriter w, double v, global::System.Action plain)
        {
            string? special = double.IsNaN(v) ? "NaN"
                : double.IsPositiveInfinity(v) ? "Infinity"
                : double.IsNegativeInfinity(v) ? "-Infinity"
                : v == 0 && double.IsNegative(v) ? "-0"
                : null;
            if (special == null)
            {
                plain();
                return;
            }
            w.WriteStartObject();
            w.WriteString("$num", special);
            w.WriteEndObject();
        }

        private sealed class DoubleConverter : global::System.Text.Json.Serialization.JsonConverter<double>
        {
            public override double Read(ref global::System.Text.Json.Utf8JsonReader r, global::System.Type t, global::System.Text.Json.JsonSerializerOptions o) => ReadNumber(ref r);

            public override void Write(global::System.Text.Json.Utf8JsonWriter w, double v, global::System.Text.Json.JsonSerializerOptions o) =>
                WriteNumber(w, v, () => w.WriteNumberValue(v));
        }

        private sealed class SingleConverter : global::System.Text.Json.Serialization.JsonConverter<float>
        {
            public override float Read(ref global::System.Text.Json.Utf8JsonReader r, global::System.Type t, global::System.Text.Json.JsonSerializerOptions o) => (float)ReadNumber(ref r);

            public override void Write(global::System.Text.Json.Utf8JsonWriter w, float v, global::System.Text.Json.JsonSerializerOptions o) =>
                WriteNumber(w, v, () => w.WriteNumberValue(v));
        }

        internal static string Serialize(object?[] args) =>
            global::System.Text.Json.JsonSerializer.Serialize(args, Options);

        internal static T Deserialize<T>(global::System.Text.Json.JsonElement e) =>
            global::System.Text.Json.JsonSerializer.Deserialize<T>(e, Options)!;

        /// <summary>
        /// The exception an error text names ("System.ArgumentException: text", with + for a nested
        /// type), carrying the text after the name as its Message; an InvalidOperationException
        /// with the whole text when no exception type of that name can be made.
        /// </summary>
        internal static global::System.Exception Error(string message)
        {
            var i = message.IndexOf(": ", global::System.StringComparison.Ordinal);
            if (i > 0 && global::System.Text.RegularExpressions.Regex.IsMatch(message.Substring(0, i), @"^[A-Za-z_][A-Za-z0-9_]*([.+][A-Za-z_][A-Za-z0-9_]*)*$"))
            {
                var name = message.Substring(0, i);
                var text = message.Substring(i + 2);
                var type = global::System.Type.GetType(name);
                if (type == null)
                {
                    foreach (var a in global::System.AppDomain.CurrentDomain.GetAssemblies())
                    {
                        type = a.GetType(name);
                        if (type != null)
                        {
                            break;
                        }
                    }
                }
                if (type != null && typeof(global::System.Exception).IsAssignableFrom(type))
                {
                    // ArgumentException and its kin read a lone string as the parameter's name:
                    // for them the first constructor whose Message is the text wins. Any other
                    // type is made from the text alone, as rust-anything's codec does.
                    global::System.Exception? first = null;
                    var tries = typeof(global::System.ArgumentException).IsAssignableFrom(type)
                        ? new[] { new object?[] { text }, new object?[] { null, text }, new object?[] { text, null } }
                        : new[] { new object?[] { text } };
                    foreach (var args in tries)
                    {
                        try
                        {
                            if (global::System.Activator.CreateInstance(type, args) is global::System.Exception e)
                            {
                                if (e.Message == text)
                                {
                                    return e;
                                }
                                first ??= e;
                            }
                        }
                        catch (global::System.Exception)
                        {
                        }
                    }
                    if (first != null)
                    {
                        return first;
                    }
                }
            }
            return new global::System.InvalidOperationException(message);
        }
    }
`
