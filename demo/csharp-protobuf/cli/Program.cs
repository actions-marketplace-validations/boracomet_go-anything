// A caller of CodedOutputStream's size methods: reads one call per line ({"fn", "args"}) and
// prints one answer per line. The alias is the only line that picks a side, as the wrapper's
// header says (`using Slug = Acme.Text.Go.Slug;`).
#if GO_PORT
using Sizes = Google.Protobuf.Go.CodedOutputStream;
#else
using Sizes = Google.Protobuf.CodedOutputStream;
#endif
using System;
using System.Globalization;
using System.Text;
using System.Text.Json;

static class Program
{
    static double Number(JsonElement e)
    {
        if (e.ValueKind == JsonValueKind.Object)
        {
            return e.GetProperty("$num").GetString() switch
            {
                "NaN" => double.NaN,
                "Infinity" => double.PositiveInfinity,
                "-Infinity" => double.NegativeInfinity,
                _ => -0.0,
            };
        }
        return e.GetDouble();
    }

    static string? Text(JsonElement e)
    {
        if (e.ValueKind == JsonValueKind.Null)
        {
            return null;
        }
        if (e.ValueKind == JsonValueKind.Object)
        {
            var units = new StringBuilder();
            foreach (var u in e.GetProperty("$utf16").EnumerateArray())
            {
                units.Append((char)u.GetUInt16());
            }
            return units.ToString();
        }
        return e.GetString();
    }

    static int Call(string fn, JsonElement a) => fn switch
    {
        "ComputeDoubleSize" => Sizes.ComputeDoubleSize(Number(a)),
        "ComputeFloatSize" => Sizes.ComputeFloatSize((float)Number(a)),
        "ComputeInt64Size" => Sizes.ComputeInt64Size(a.GetInt64()),
        "ComputeInt32Size" => Sizes.ComputeInt32Size(a.GetInt32()),
        "ComputeFixed32Size" => Sizes.ComputeFixed32Size(a.GetUInt32()),
        "ComputeBoolSize" => Sizes.ComputeBoolSize(a.GetBoolean()),
        "ComputeStringSize" => Sizes.ComputeStringSize(Text(a)!),
        "ComputeUInt32Size" => Sizes.ComputeUInt32Size(a.GetUInt32()),
        "ComputeEnumSize" => Sizes.ComputeEnumSize(a.GetInt32()),
        "ComputeSFixed32Size" => Sizes.ComputeSFixed32Size(a.GetInt32()),
        "ComputeSFixed64Size" => Sizes.ComputeSFixed64Size(a.GetInt64()),
        "ComputeSInt32Size" => Sizes.ComputeSInt32Size(a.GetInt32()),
        "ComputeSInt64Size" => Sizes.ComputeSInt64Size(a.GetInt64()),
        "ComputeLengthSize" => Sizes.ComputeLengthSize(a.GetInt32()),
        "ComputeRawVarint32Size" => Sizes.ComputeRawVarint32Size(a.GetUInt32()),
        "ComputeTagSize" => Sizes.ComputeTagSize(a.GetInt32()),
        _ => throw new ArgumentException("no method " + fn),
    };

    static void Main()
    {
        string? line;
        while ((line = Console.ReadLine()) != null)
        {
            using var call = JsonDocument.Parse(line);
            var fn = call.RootElement.GetProperty("fn").GetString()!;
            var arg = call.RootElement.GetProperty("args")[0];
            string answer;
            try
            {
                answer = Call(fn, arg).ToString(CultureInfo.InvariantCulture);
            }
            catch (Exception e)
            {
                answer = e.GetType().FullName + ": " + e.Message;
            }
            Console.WriteLine(fn + " " + arg.GetRawText() + " = " + answer);
        }
    }
}
