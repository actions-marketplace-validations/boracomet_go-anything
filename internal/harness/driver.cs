namespace GoAnything.Driver
{
    using global::System;
    using global::System.Collections.Generic;
    using global::System.IO;
    using global::System.Reflection;
    using global::System.Text.Json;

    // go-anything's C# driver: calls the original's public static methods, or the wrapper's under
    // `<namespace>.Go`, by reflection, and writes what each call did, one JSON line per call, to
    // file descriptor 3 (docs/wire.md, "The drivers"). It is rust-anything's DRIVER_CS with the
    // comparison moved to Go. It is compiled with the original project's sources (and the
    // wrapper, for the port) by `dotnet build`.
    //
    //   dotnet GoAnythingDriver.dll original|port|bench <targets.json> <inputs.json> <lib> <lib path|-> <min ms>
    public static class Program
    {
        private sealed class Result
        {
            public JsonElement? Ok;
            public string? Error;
            public string? ErrorType;
            public string Output = "";
            // The arguments after the call when it changed them, and after it either way.
            public string? ArgsAfter;
            public string Now = "[]";
        }

        private static bool IsUndefined(JsonElement e) =>
            e.ValueKind == JsonValueKind.Object && e.TryGetProperty("$undefined", out _);

        // Replace nested `{"$undefined": true}` markers (e.g. inside `List<int?>`) with JSON null
        // so System.Text.Json deserializes left-out items as null instead of failing (#1733).
        private static JsonElement NormalizeUndefined(JsonElement e)
        {
            if (IsUndefined(e))
            {
                using var doc = JsonDocument.Parse("null");
                return doc.RootElement.Clone();
            }
            if (e.ValueKind == JsonValueKind.Array)
            {
                var changed = false;
                var items = new List<JsonElement>();
                foreach (var item in e.EnumerateArray())
                {
                    var norm = NormalizeUndefined(item);
                    if (norm.ValueKind != item.ValueKind || item.GetRawText() != norm.GetRawText())
                        changed = true;
                    items.Add(norm);
                }
                if (!changed) return e;
                return JsonSerializer.SerializeToElement(items);
            }
            if (e.ValueKind == JsonValueKind.Object)
            {
                var changed = false;
                var map = new Dictionary<string, JsonElement>();
                foreach (var prop in e.EnumerateObject())
                {
                    var norm = NormalizeUndefined(prop.Value);
                    if (norm.ValueKind != prop.Value.ValueKind || prop.Value.GetRawText() != norm.GetRawText())
                        changed = true;
                    map[prop.Name] = norm;
                }
                if (!changed) return e;
                return JsonSerializer.SerializeToElement(map);
            }
            return e;
        }

        private static object? Missing(ParameterInfo p)
        {
            if (p.HasDefaultValue && p.DefaultValue != null && p.DefaultValue != DBNull.Value)
            {
                return p.DefaultValue;
            }
            return p.ParameterType.IsValueType && Nullable.GetUnderlyingType(p.ParameterType) == null
                ? Activator.CreateInstance(p.ParameterType)
                : null;
        }

        // The arguments converted to the parameter types, or null when one does not convert.
        private static object?[]? Arguments(MethodInfo m, JsonElement args)
        {
            var ps = m.GetParameters();
            var given = new List<JsonElement>();
            if (args.ValueKind == JsonValueKind.Array)
            {
                foreach (var a in args.EnumerateArray())
                {
                    given.Add(a);
                }
            }
            if (given.Count > ps.Length)
            {
                return null;
            }
            var out_ = new object?[ps.Length];
            for (var i = 0; i < ps.Length; i++)
            {
                if (i >= given.Count || IsUndefined(given[i]))
                {
                    out_[i] = Missing(ps[i]);
                    continue;
                }
                try
                {
                    out_[i] = NormalizeUndefined(given[i]).Deserialize(ps[i].ParameterType, DriverCodec.Options);
                }
                catch (Exception)
                {
                    return null;
                }
            }
            return out_;
        }

        private static Result Call(MethodInfo m, object?[] args)
        {
            var result = new Result();
            var before = DriverCodec.Serialize(args);
            var old = Console.Out;
            var sw = new StringWriter { NewLine = "\n" };
            Console.SetOut(sw);
            try
            {
                var r = m.Invoke(null, BindingFlags.DoNotWrapExceptions, null, args, null);
                result.Ok = m.ReturnType == typeof(void)
                    ? JsonSerializer.SerializeToElement<object?>(null, DriverCodec.Options)
                    : JsonSerializer.SerializeToElement(r, m.ReturnType, DriverCodec.Options);
            }
            catch (Exception e)
            {
                result.Error = e.Message;
                result.ErrorType = e.GetType().FullName;
            }
            finally
            {
                Console.Out.Flush();
                Console.SetOut(old);
            }
            result.Output = sw.ToString();
            try
            {
                result.Now = DriverCodec.Serialize(args);
            }
            catch (Exception)
            {
                result.Now = before;
            }
            if (result.Now != before)
            {
                result.ArgsAfter = result.Now;
            }
            return result;
        }

        private static JsonWriterOptions WriterOptions => new JsonWriterOptions
        {
            Encoder = DriverCodec.Options.Encoder,
            SkipValidation = true,
        };

        private static Stream? output;

        private static void Emit(Action<Utf8JsonWriter> write)
        {
            var buffer = new MemoryStream();
            using (var w = new Utf8JsonWriter(buffer, WriterOptions))
            {
                w.WriteStartObject();
                write(w);
                w.WriteEndObject();
            }
            buffer.WriteByte((byte)'\n');
            buffer.Position = 0;
            buffer.CopyTo(output!);
            output!.Flush();
        }

        private static MethodInfo? Method(JsonElement targets, string fn, string side)
        {
            if (!targets.TryGetProperty(fn, out var t))
            {
                return null;
            }
            var typeName = t.GetProperty(side).GetString()!;
            var type = typeof(Program).Assembly.GetType(typeName);
            return type?.GetMethod(t.GetProperty("method").GetString()!, BindingFlags.Public | BindingFlags.Static);
        }

        public static int Main(string[] argv)
        {
            var mode = argv[0];
            var libName = argv[3];
            var libPath = argv[4];
            if (libPath != "-")
            {
                global::System.Runtime.InteropServices.NativeLibrary.SetDllImportResolver(
                    typeof(Program).Assembly,
                    (name, asm, path) => name == libName
                        ? global::System.Runtime.InteropServices.NativeLibrary.Load(libPath)
                        : IntPtr.Zero);
            }
            using var targetsDoc = JsonDocument.Parse(File.ReadAllText(argv[1]), DriverCodec.DocumentOptions);
            var targets = targetsDoc.RootElement;
            using var inputsDoc = JsonDocument.Parse(File.ReadAllText(argv[2]), DriverCodec.DocumentOptions);
            var cases = inputsDoc.RootElement.GetProperty("cases");
            var minMs = long.Parse(argv[5]);
            output = new FileStream(new global::Microsoft.Win32.SafeHandles.SafeFileHandle((IntPtr)3, false), FileAccess.Write);
            if (mode == "bench")
            {
                Bench(targets, cases, minMs);
                return 0;
            }
            var side = mode == "port" ? "port" : "original";
            var index = 0;
            foreach (var c in cases.EnumerateArray())
            {
                var i = index++;
                Emit(w => w.WriteNumber("start", i));
                var fn = c.TryGetProperty("fn", out var f) ? f.GetString() ?? "" : "";
                var m = Method(targets, fn, side);
                if (m == null)
                {
                    Emit(w =>
                    {
                        w.WriteNumber("i", i);
                        w.WriteBoolean("missing", true);
                    });
                    continue;
                }
                var converted = Arguments(m, c.TryGetProperty("args", out var a) ? a : default);
                if (converted == null)
                {
                    // The arguments do not fit the parameter types: no C# caller can make this call,
                    // and the port refuses it the same way.
                    Emit(w =>
                    {
                        w.WriteNumber("i", i);
                        w.WriteString("error", "the arguments do not convert to the parameter types of `" + fn + "`");
                        w.WriteString("error_type", "GoAnything.InputError");
                    });
                    continue;
                }
                var r = Call(m, converted);
                Emit(w =>
                {
                    w.WriteNumber("i", i);
                    if (r.ErrorType != null)
                    {
                        w.WriteString("error", r.Error ?? "");
                        w.WriteString("error_type", r.ErrorType);
                    }
                    else
                    {
                        w.WritePropertyName("ok");
                        r.Ok!.Value.WriteTo(w);
                    }
                    if (r.ArgsAfter != null)
                    {
                        w.WritePropertyName("args_after");
                        w.WriteRawValue(r.ArgsAfter, true);
                    }
                    if (r.Output.Length > 0)
                    {
                        w.WriteString("stdout", r.Output);
                    }
                    w.WriteStartObject("now");
                    w.WritePropertyName("args_after");
                    w.WriteRawValue(r.Now, true);
                    w.WriteEndObject();
                });
            }
            return 0;
        }

        // Times whole passes over each function's recorded arguments (converted once: only the calls
        // are timed) on the original and on the port, until minMs has passed on each; errors count
        // as calls. Writes {"rows": [{"fn", "cases", "original_ns", "go_ns", "speedup"}]}.
        private static void Bench(JsonElement targets, JsonElement cases, long minMs)
        {
            var order = new List<string>();
            var groups = new Dictionary<string, List<JsonElement>>();
            foreach (var c in cases.EnumerateArray())
            {
                var fn = c.TryGetProperty("fn", out var f) ? f.GetString() ?? "" : "";
                if (!groups.ContainsKey(fn))
                {
                    groups[fn] = new List<JsonElement>();
                    order.Add(fn);
                }
                groups[fn].Add(c.TryGetProperty("args", out var a) ? a : default);
            }
            var old = Console.Out;
            Console.SetOut(TextWriter.Null);
            double Time(MethodInfo m, List<object?[]> prepared)
            {
                void Once()
                {
                    foreach (var args in prepared)
                    {
                        try
                        {
                            m.Invoke(null, BindingFlags.DoNotWrapExceptions, null, (object?[])args.Clone(), null);
                        }
                        catch (Exception)
                        {
                        }
                    }
                }
                Once();
                var passes = 0;
                var watch = global::System.Diagnostics.Stopwatch.StartNew();
                while (true)
                {
                    Once();
                    passes++;
                    if (watch.ElapsedMilliseconds >= minMs)
                    {
                        break;
                    }
                }
                return watch.Elapsed.TotalMilliseconds * 1e6 / (passes * (double)prepared.Count);
            }
            var rows = new List<(string fn, int cases, double original, double port)>();
            foreach (var fn in order)
            {
                var original = Method(targets, fn, "original");
                var port = Method(targets, fn, "port");
                if (original == null || port == null)
                {
                    continue;
                }
                var forOriginal = new List<object?[]>();
                var forPort = new List<object?[]>();
                foreach (var args in groups[fn])
                {
                    var a = Arguments(original, args);
                    var b = Arguments(port, args);
                    if (a != null && b != null)
                    {
                        forOriginal.Add(a);
                        forPort.Add(b);
                    }
                }
                if (forOriginal.Count == 0)
                {
                    continue;
                }
                rows.Add((fn, forOriginal.Count, Time(original, forOriginal), Time(port, forPort)));
            }
            Console.SetOut(old);
            Emit(w =>
            {
                w.WriteStartArray("rows");
                foreach (var (fn, count, o, p) in rows)
                {
                    w.WriteStartObject();
                    w.WriteString("fn", fn);
                    w.WriteNumber("cases", count);
                    w.WriteNumber("original_ns", o);
                    w.WriteNumber("go_ns", p);
                    w.WriteNumber("speedup", o / p);
                    w.WriteEndObject();
                }
                w.WriteEndArray();
            });
        }
    }
}
