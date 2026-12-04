package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Ports of rust-anything's tests/error_resolution.rs: the error text a port returns
// ("Class: message") becomes an exception of that class in the C# and PHP wrappers when such a
// throwable class exists and takes the message, and a fallback carrying the whole text otherwise.
// Each runs the generated codec in the real runtime.

func peNeed(t *testing.T, tool string) {
	t.Helper()
	if _, err := exec.LookPath(tool); err != nil {
		t.Skipf("skipped: %s was not found", tool)
	}
	if testing.Short() {
		t.Skip("runs " + tool + ": not in -short")
	}
}

func TestParityCSharpErrorResolutionMatchesQualifiedAndNestedExceptionsAndFallsBack(t *testing.T) {
	peNeed(t, "dotnet")
	root := t.TempDir()
	version, err := exec.Command("dotnet", "--version").Output()
	if err != nil {
		t.Skipf("dotnet does not run: %v", err)
	}
	framework := "net" + strings.SplitN(strings.TrimSpace(string(version)), ".", 2)[0] + ".0"
	files := map[string]string{
		"Codec.cs": "#nullable enable\nnamespace GoAnything\n{\n" + CSharpCodec("CheckCodec") + "}\n",
		"CheckErrors.csproj": "<Project Sdk=\"Microsoft.NET.Sdk\">\n  <PropertyGroup>\n    <OutputType>Exe</OutputType>\n" +
			"    <TargetFramework>" + framework + "</TargetFramework>\n    <StartupObject>GoAnything.CheckErrors</StartupObject>\n" +
			"    <EnableDefaultCompileItems>false</EnableDefaultCompileItems>\n    <Nullable>enable</Nullable>\n" +
			"    <LangVersion>latest</LangVersion>\n  </PropertyGroup>\n  <ItemGroup>\n    <Compile Include=\"Codec.cs\" />\n" +
			"    <Compile Include=\"CheckErrors.cs\" />\n  </ItemGroup>\n</Project>\n",
		"CheckErrors.cs": `#nullable enable
namespace Acme.Errors
{
    public sealed class ParseException : global::System.Exception
    {
        public ParseException(string message) : base(message) { }
    }
}

namespace Acme.Geo
{
    public static class Geometry
    {
        public sealed class ParseException : global::System.Exception
        {
            public ParseException(string message) : base(message) { }
        }
    }

    public sealed class NotAnException
    {
        public NotAnException(string message) { }
    }

    public sealed class MultiArgException : global::System.Exception
    {
        public MultiArgException(string a, string b) : base(a) { }
    }
}

namespace GoAnything
{
    public static class CheckErrors
    {
        public static void Main()
        {
            var cases = new (string Input, string ExpectedType, string ExpectedMessage)[]
            {
                ("System.ArgumentException: bad", "System.ArgumentException", "bad"),
                ("Acme.Errors.ParseException: bad", "Acme.Errors.ParseException", "bad"),
                ("Acme.Geo.Geometry+ParseException: not a digit", "Acme.Geo.Geometry+ParseException", "not a digit"),
                ("ArgumentException: bad", "System.InvalidOperationException", "ArgumentException: bad"),
                ("Acme.Geo.NotAnException: bad", "System.InvalidOperationException", "Acme.Geo.NotAnException: bad"),
                ("Acme.Geo.MultiArgException: bad", "System.InvalidOperationException", "Acme.Geo.MultiArgException: bad"),
                ("Acme.Geo.MissingException: bad", "System.InvalidOperationException", "Acme.Geo.MissingException: bad"),
                ("Acme.Geo.Geometry+: bad", "System.InvalidOperationException", "Acme.Geo.Geometry+: bad"),
                ("Acme.Geo..Bad: bad", "System.InvalidOperationException", "Acme.Geo..Bad: bad"),
                ("plain error", "System.InvalidOperationException", "plain error"),
            };
            foreach (var (input, expectedType, expectedMessage) in cases)
            {
                var err = CheckCodec.Error(input);
                var actualType = err.GetType().FullName;
                if (actualType != expectedType || err.Message != expectedMessage)
                {
                    throw new global::System.Exception(
                        $"mismatch for {input}: got {actualType} ({err.Message}), expected {expectedType} ({expectedMessage})");
                }
            }
        }
    }
}
`,
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("dotnet", "run", "--project", "CheckErrors.csproj", "--nologo")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_NOLOGO=1", "DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestParityPHPErrorResolutionMatchesNamespacedThrowablesAndFallsBack(t *testing.T) {
	peNeed(t, "php")
	root := t.TempDir()
	check := `<?php

namespace Acme\Numbers {
    final class ParseException extends \RuntimeException {}
    final class NotThrowable {}
    final class TwoArgException extends \RuntimeException
    {
        public function __construct(string $a, string $b)
        {
            parent::__construct($a);
        }
    }
}

` + PHPCodec() + `

namespace {
    use GoAnything\Codec;

    $cases = [
        ["InvalidArgumentException: bad", "InvalidArgumentException", "bad"],
        ["\\InvalidArgumentException: bad", "InvalidArgumentException", "bad"],
        ["Acme\\Numbers\\ParseException: bad", "Acme\\Numbers\\ParseException", "bad"],
        ["\\Acme\\Numbers\\ParseException: line1\nline2", "Acme\\Numbers\\ParseException", "line1\nline2"],
        ["ParseException: bad", "RuntimeException", "ParseException: bad"],
        ["Acme\\Numbers\\MissingException: bad", "RuntimeException", "Acme\\Numbers\\MissingException: bad"],
        ["Acme\\Numbers\\NotThrowable: bad", "RuntimeException", "Acme\\Numbers\\NotThrowable: bad"],
        ["Acme\\Numbers\\TwoArgException: bad", "RuntimeException", "Acme\\Numbers\\TwoArgException: bad"],
        ["Acme\\\\Numbers\\ParseException: bad", "RuntimeException", "Acme\\\\Numbers\\ParseException: bad"],
        ["bad name: msg", "RuntimeException", "bad name: msg"],
        ["plain error", "RuntimeException", "plain error"],
    ];

    foreach ($cases as [$input, $expectedType, $expectedMsg]) {
        $err = Codec::error($input);
        $actualType = \get_class($err);
        $actualMsg = $err->getMessage();
        if ($actualType !== $expectedType || $actualMsg !== $expectedMsg) {
            \fwrite(\STDERR, "mismatch for " . \var_export($input, true) . ": got $actualType (" . \var_export($actualMsg, true) . "), expected $expectedType (" . \var_export($expectedMsg, true) . ")\n");
            exit(1);
        }
    }
}
`
	path := filepath.Join(root, "check_errors.php")
	if err := os.WriteFile(path, []byte(check), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("php", path).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
