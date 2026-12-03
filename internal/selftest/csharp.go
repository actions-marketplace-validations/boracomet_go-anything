package selftest

import "github.com/boracomet/go-anything/internal/core"

// C# has no built-in original in rust-anything (its selftest runs TS/JS and Python): this one is
// go-anything's, as PHP's, Ruby's and Swift's are. Its errors are written as C# records them: the
// exception's full type name in error_type, its message in error; `x / 2` of a double writes 50
// for 50.0.
func init() {
	registerOriginal(spec{
		lang: core.LangCSharp, dir: "csharp", unit: "src/Unit.cs", source: csharpOriginal,
		scoreGo: "int64", scoreTS: "int", errPrefix: "System.ArgumentException: ", wrongPrefix: "System.InvalidOperationException: ",
		project: "Selftest.Unit.csproj", projectText: csharpProject,
		runtime: "dotnet", classInErrorType: true,
		toolchainMissing: func() string {
			if !onPath("dotnet") {
				return "dotnet missing (C#)"
			}
			return ""
		},
	})
}

const csharpProject = `<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <TargetFramework>net8.0</TargetFramework>
    <Nullable>disable</Nullable>
  </PropertyGroup>
</Project>
`

const csharpOriginal = `using System;

namespace Selftest
{
    public static class Unit
    {
        public static string shout(string text)
        {
            if (text.Length == 0)
            {
                throw new ArgumentException("text must not be empty");
            }
            return text + "!";
        }

        public static string grade(int score)
        {
            if (score < 0)
            {
                throw new ArgumentException("score must not be negative");
            }
            if (score >= 90)
            {
                return "excellent result";
            }
            if (score >= 60)
            {
                return "passing result";
            }
            return "failing result";
        }

        public static double half(double x)
        {
            return x / 2;
        }
    }
}
`
