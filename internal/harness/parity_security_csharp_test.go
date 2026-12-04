package harness_test

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/harness"
)

// Port of rust-anything's tests/security_regressions.rs
// csharp_project_allowlists_nullable_and_implicit_usings: the driver's project copies only the
// allowed values of the owning project's Nullable and ImplicitUsings, escapes the framework, and
// lets no element of the owning project (a <Target>) into the generated one.
func TestParityCSharpProjectAllowlistsNullableAndImplicitUsings(t *testing.T) {
	raw := "<Project><PropertyGroup>" +
		"<Nullable>enable</PropertyGroup><Target Name=\"X\" /><PropertyGroup></Nullable>" +
		"<ImplicitUsings>bad<Tag/></ImplicitUsings>" +
		"</PropertyGroup></Project>"
	xml := harness.CSharpProject("net8.0<bad>", nil, raw)
	for _, want := range []string{"<Nullable>disable</Nullable>", "<ImplicitUsings>disable</ImplicitUsings>",
		"<TargetFramework>net8.0&lt;bad&gt;</TargetFramework>"} {
		if !strings.Contains(xml, want) {
			t.Errorf("no %s in:\n%s", want, xml)
		}
	}
	if strings.Contains(xml, "<Target ") {
		t.Errorf("the owning project's <Target> reached the driver's project:\n%s", xml)
	}
}
