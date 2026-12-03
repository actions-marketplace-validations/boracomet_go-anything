package python

import "testing"

func TestTheTablesHaveTheReferencesSize(t *testing.T) {
	if n := len(stdlibModules); n < 280 || n > 320 {
		t.Errorf("stdlib has %d names", n)
	}
	if n := inertCount(); n < 150 || n > 250 {
		t.Errorf("the known-inert list has %d names", n)
	}
}

func TestAPackageNothingClassifiesIsUnknown(t *testing.T) {
	others := [][]string{{"fire", "docopt"}, {"dotenv"}, {"tornado"}, {"flask", "django"}}
	for name, want := range map[string]bool{
		"mystery":  true,
		"otherpkg": true,
		"":         false, // a relative import has no head module
		"os":       false, // standard library
		"argparse": false,
		"click":    false, // handled by the detector
		"typer":    false,
		"pydantic": false,
		"requests": false, // known inert
		"numpy":    false,
		"fire":     false, // another list the detector handles
		"flask":    false,
		"tornado":  false,
	} {
		if got := isUnknown(name, others...); got != want {
			t.Errorf("isUnknown(%q) = %v, want %v", name, got, want)
		}
	}
	// Without the extra lists, the same names are unknown.
	if !isUnknown("fire") || !isUnknown("flask") {
		t.Error("fire and flask are not inert: they are reported unless another list handles them")
	}
}

func TestIsStdlibIsTheHeadModuleOfPython313(t *testing.T) {
	for _, m := range []string{"os", "sys", "json", "argparse", "tomllib", "zoneinfo", "_thread", "__future__"} {
		if !isStdlib(m) {
			t.Errorf("%s is standard", m)
		}
	}
	for _, m := range []string{"requests", "numpy", "flask", "mystery", ""} {
		if isStdlib(m) {
			t.Errorf("%s is not standard", m)
		}
	}
}

// A package that reads the environment, declares a command or a route, or opens a server is never
// known inert: it would turn a site into a silence.
func TestNothingThatReadsTheEnvironmentOrServesIsInert(t *testing.T) {
	for _, m := range []string{"dotenv", "environs", "decouple", "dynaconf", "flask", "django", "fastapi", "starlette",
		"aiohttp", "tornado", "bottle", "falcon", "sanic", "click", "typer", "argparse", "psycopg2", "pymongo",
		"paramiko", "pandas", "pyarrow", "platformdirs", "babel", "tzlocal", "nltk", "sklearn", "zmq", "trio",
		"anyio", "matplotlib", "docutils"} {
		if knownInert[m] {
			t.Errorf("%s must not be in the known-inert list", m)
		}
	}
}
