package harness

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/csharp"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Drivers.Register(core.LangCSharp, csharpDriver{}) }

//go:embed driver.cs
var driverCS string

// csharpDriver runs a generated console project, compiled by `dotnet build` with the sources of
// the unit's project: it calls the original's static methods by reflection to record, and the
// P/Invoke wrapper's over the Go library to diff (rust-anything's harness_csharp.rs). The
// compiled driver is kept in the work folder and built again only when its inputs change.
type csharpDriver struct{}

// Script is the driver's source, which Command compiles; the file written is a copy to read.
func (csharpDriver) Script() (string, []byte) {
	return "driver-csharp.cs", []byte(CSharpDriverSource())
}

// CSharpDriverSource is the driver's C#: the value codec and the program.
func CSharpDriverSource() string {
	return "#nullable enable\n\nnamespace GoAnything.Driver\n{\n" + codegen.CSharpCodec("DriverCodec") + "}\n\n" + driverCS
}

func (csharpDriver) Command(r Run) (string, []string) {
	dll, err := csharpCompile(r)
	if err != nil {
		return "sh", []string{"-c", `printf '%s\n' "$1" >&2; exit 1`, "sh", err.Error()}
	}
	work := filepath.Join(r.ModuleDir, WorkDir)
	root, _ := r.Manifest.OriginalRoot(r.ModuleDir)
	targets := filepath.Join(work, "csharp-targets.json")
	if t, err := codegen.CSharpTargets(r.Manifest, root); err == nil {
		if data, err := json.Marshal(t); err == nil {
			_ = writeAtomic(targets, data)
		}
	}
	lib := "-"
	if r.Mode != "original" {
		lib = build.Library(r.ModuleDir, r.Manifest)
	}
	minMs := r.MinMs
	if minMs == "" {
		minMs = "0"
	}
	return "dotnet", []string{dll, r.Mode, targets, r.Inputs, codegen.LibName(r.Manifest), lib, minMs}
}

// Env keeps the .NET tools quiet and from leaving build servers behind.
func (csharpDriver) Env() []string { return csharpQuiet }

var csharpQuiet = []string{
	"DOTNET_CLI_TELEMETRY_OPTOUT=1", "DOTNET_NOLOGO=1", "DOTNET_SKIP_FIRST_TIME_EXPERIENCE=1",
	"MSBUILDDISABLENODEREUSE=1", "DOTNET_CLI_USE_MSBUILD_SERVER=0",
}

// ErrorsAgree: the same exception type (its full name, `+` for a nested type), and with
// --messages the same text. A Go panic never agrees.
func (csharpDriver) ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool {
	eClass, aClass := mismatch.ErrorClass(expected), mismatch.ErrorClass(actual)
	if strings.HasSuffix(aClass, "+GoPanicException") || eClass != aClass {
		return false
	}
	eText, _ := expected.Get("error")
	aText, _ := actual.Get("error")
	return !o.Messages || eText.Str() == aText.Str()
}

// csharpSources are the non-test sources of the projects holding the unit's exports, and the
// first such project's file text ("" when the files have no project).
func csharpSources(m *core.Manifest, root string) ([]string, string, error) {
	ws, err := csharp.Discover(root)
	if err != nil {
		return nil, "", err
	}
	var packages []int
	in := map[int]bool{}
	files := map[string]bool{}
	for _, e := range m.Exports {
		files[e.File] = true
	}
	for _, k := range m.Kept {
		files[k.File] = true
	}
	var unitFiles []string
	for f := range files {
		unitFiles = append(unitFiles, f)
	}
	sort.Strings(unitFiles)
	for _, f := range unitFiles {
		for _, s := range ws.Files {
			if s.Path == f && !in[s.Package] {
				in[s.Package] = true
				packages = append(packages, s.Package)
			}
		}
	}
	var out []string
	for _, s := range ws.Files {
		if s.Kind == lang.Source && in[s.Package] {
			out = append(out, filepath.Join(root, filepath.FromSlash(s.Path)))
		}
	}
	sort.Strings(out)
	project := ""
	if len(packages) > 0 {
		dir := filepath.Join(root, filepath.FromSlash(ws.Packages[packages[0]].Dir))
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".csproj") {
				data, _ := os.ReadFile(filepath.Join(dir, e.Name()))
				project = string(data)
				break
			}
		}
	}
	return out, project, nil
}

var (
	frameworkOnce sync.Once
	frameworkName string
	frameworkErr  error
)

// csharpFramework is `net<major>.0` of the installed SDK.
func csharpFramework() (string, error) {
	frameworkOnce.Do(func() {
		cmd := exec.Command("dotnet", "--version")
		cmd.Env = append(os.Environ(), csharpQuiet...)
		out, err := cmd.Output()
		major, _, _ := strings.Cut(strings.TrimSpace(string(out)), ".")
		if err != nil || major == "" {
			frameworkErr = fmt.Errorf("`dotnet --version` did not answer: the .NET SDK is needed to record and diff C# (https://dotnet.microsoft.com/download)")
			return
		}
		frameworkName = "net" + major + ".0"
	})
	return frameworkName, frameworkErr
}

// CSharpPackageReferences are the project's unconditional `<PackageReference>` tags, without
// build-only tooling: references under a `Condition` target other frameworks than the driver's.
func CSharpPackageReferences(project string) []string {
	text := csharp.WithoutXMLComments(project)
	var out []string
	groups := strings.Split(text, "<ItemGroup")
	for _, group := range groups[1:] {
		head, _, _ := strings.Cut(group, ">")
		if strings.Contains(head, "Condition") {
			continue
		}
		body, _, _ := strings.Cut(group, "</ItemGroup>")
		tags := strings.Split(body, "<PackageReference")
		for _, tag := range tags[1:] {
			selfClose := strings.Index(tag, "/>")
			closeTag := strings.Index(tag, "</PackageReference>")
			end := -1
			switch {
			case selfClose >= 0 && (closeTag < 0 || selfClose < closeTag):
				end = selfClose + 2
			case closeTag >= 0:
				end = closeTag + len("</PackageReference>")
			}
			if end < 0 {
				continue
			}
			tag = tag[:end]
			open, _, _ := strings.Cut(tag, ">")
			name := ""
			if _, rest, ok := strings.Cut(open, `Include="`); ok {
				name, _, _ = strings.Cut(rest, `"`)
			}
			if strings.Contains(open, "Condition") || csharp.IsBuildOnly(name) {
				continue
			}
			out = append(out, "<PackageReference"+tag)
		}
	}
	return out
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// CSharpProject is the driver's project: the owning project's sources, its package references
// and its nullable and implicit-using settings.
func CSharpProject(framework string, sources []string, project string) string {
	setting := func(name, fallback string) string {
		if v := csharpElement(csharp.WithoutXMLComments(project), name); v != "" {
			return v
		}
		return fallback
	}
	var items strings.Builder
	for _, s := range sources {
		fmt.Fprintf(&items, "    <Compile Include=\"%s\" />\n", xmlEscape(s))
	}
	for _, tag := range CSharpPackageReferences(project) {
		fmt.Fprintf(&items, "    %s\n", tag)
	}
	nullable := "disable"
	switch v := strings.ToLower(setting("Nullable", "disable")); v {
	case "enable", "warnings", "annotations":
		nullable = v
	}
	implicit := "disable"
	if v := strings.ToLower(setting("ImplicitUsings", "disable")); v == "enable" || v == "true" {
		implicit = "enable"
	}
	return "<Project Sdk=\"Microsoft.NET.Sdk\">\n  <PropertyGroup>\n" +
		"    <OutputType>Exe</OutputType>\n" +
		"    <TargetFramework>" + xmlEscape(framework) + "</TargetFramework>\n" +
		"    <AssemblyName>GoAnythingDriver</AssemblyName>\n" +
		"    <RootNamespace>GoAnything.Driver</RootNamespace>\n" +
		"    <StartupObject>GoAnything.Driver.Program</StartupObject>\n" +
		"    <EnableDefaultCompileItems>false</EnableDefaultCompileItems>\n" +
		"    <Nullable>" + nullable + "</Nullable>\n" +
		"    <ImplicitUsings>" + implicit + "</ImplicitUsings>\n" +
		"    <LangVersion>latest</LangVersion>\n" +
		"    <AllowUnsafeBlocks>true</AllowUnsafeBlocks>\n" +
		"    <WarningLevel>0</WarningLevel>\n" +
		"    <TreatWarningsAsErrors>false</TreatWarningsAsErrors>\n" +
		"    <RollForward>Major</RollForward>\n" +
		"    <SatelliteResourceLanguages>en</SatelliteResourceLanguages>\n" +
		"    <UseSharedCompilation>false</UseSharedCompilation>\n" +
		"  </PropertyGroup>\n  <ItemGroup>\n" + items.String() +
		"    <Compile Include=\"Driver.cs\" />\n  </ItemGroup>\n</Project>\n"
}

func csharpElement(text, tag string) string {
	_, after, ok := strings.Cut(text, "<"+tag+">")
	if !ok {
		return ""
	}
	v, _, _ := strings.Cut(after, "</"+tag+">")
	return strings.TrimSpace(v)
}

// csharpCompile builds the driver for r's side and returns its assembly. The original's side
// compiles the project's sources; the port's (and bench, which times both in one process) adds
// the wrapper. A build is reused while the driver, the project and every source are as they were.
func csharpCompile(r Run) (string, error) {
	m := r.Manifest
	root, err := m.OriginalRoot(r.ModuleDir)
	if err != nil {
		return "", err
	}
	sources, project, err := csharpSources(m, root)
	if err != nil {
		return "", err
	}
	if len(sources) == 0 {
		return "", fmt.Errorf("no C# sources to compile for `%s`", m.Unit)
	}
	variant := "original"
	if r.Mode != "original" {
		variant = "port"
		wrapper := filepath.Join(r.ModuleDir, codegen.CSharpWrapperPath(m))
		if _, err := os.Stat(wrapper); err != nil {
			return "", fmt.Errorf("the C# wrapper is missing (run `%s refresh`): %w", core.Name, err)
		}
		sources = append(sources, wrapper)
	}
	framework, err := csharpFramework()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(r.ModuleDir, WorkDir, "csharp-"+variant)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	driver := CSharpDriverSource()
	proj := CSharpProject(framework, sources, project)
	h := sha256.New()
	h.Write([]byte(driver))
	h.Write([]byte{0})
	h.Write([]byte(proj))
	for _, f := range sources {
		data, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "\x00%s\x00", f)
		h.Write(data)
	}
	key := hex.EncodeToString(h.Sum(nil))
	out := filepath.Join(dir, "bin")
	dll := filepath.Join(out, "GoAnythingDriver.dll")
	keyFile := filepath.Join(dir, "driver.key")
	if old, err := os.ReadFile(keyFile); err == nil && string(old) == key {
		if _, err := os.Stat(dll); err == nil {
			return dll, nil
		}
	}
	_ = os.Remove(keyFile)
	if err := os.WriteFile(filepath.Join(dir, "Driver.cs"), []byte(driver), 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "Driver.csproj"), []byte(proj), 0o644); err != nil {
		return "", err
	}
	cmd := exec.Command("dotnet", "build", filepath.Join(dir, "Driver.csproj"), "-c", "Release", "--nologo",
		"-v", "q", "-clp:ErrorsOnly", "-nodeReuse:false", "-p:UseSharedCompilation=false", "-o", out)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), csharpQuiet...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		what := "dotnet build (driver with the original)"
		if variant == "port" {
			what = "dotnet build (driver with the Go wrapper)"
		}
		return "", fmt.Errorf("%s failed (%v):\n%s", what, err, lastLines(string(output), 30))
	}
	return dll, os.WriteFile(keyFile, []byte(key), 0o644)
}
