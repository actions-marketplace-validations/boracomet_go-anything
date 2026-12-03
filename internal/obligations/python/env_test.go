package python

// The environment tests of rust-anything's `python/tests.rs`: `os.environ`, `os.getenv`, the
// pydantic settings classes.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

func TestEnvironmentReadsAreFoundThroughEveryImportForm(t *testing.T) {
	source := `import os
import os as o
from os import environ, getenv as ge
from os import environ as env
a = os.environ["A"]
b = os.environ.get("B", "x")
c = os.getenv("C")
d = os.environ.setdefault("D", "1")
e = "E" in os.environ
f = o.getenv("F")
g = environ["G"]
h = ge("H")
i = env.get("I")
j = "J" not in os.environ
k = os.environ.pop("K", None)
`
	eq(t, "found", found(source, obligations.Env), []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K"})
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
}

func TestAnEnvironmentReadKeepsItsDefaultAsDetail(t *testing.T) {
	source := "import os\nport = int(os.environ.get(\"PORT\", \"8080\"))\nx = os.getenv(\"X\")\n"
	if d, ok := detail(source, obligations.Env, "PORT"); !ok || d != `default "8080"` {
		t.Errorf("PORT: %q %v", d, ok)
	}
	if d, ok := detail(source, obligations.Env, "X"); ok {
		t.Errorf("X has the detail %q", d)
	}
}

func TestEnvironmentNamesInStringsCommentsAndOtherObjectsAreNotReads(t *testing.T) {
	source := `import os
# os.getenv("COMMENTED")
"""os.environ['DOC']"""
text = 'os.getenv("QUOTED")'
config = {}
v = config.get("NOT_ENV")
w = settings.getenv("ALSO_NOT")
def environ(): pass
y = environ()
`
	eq(t, "found", found(source, obligations.Env), none())
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
}

func TestAnUnrelatedGetenvWithoutTheOsImportIsNotARead(t *testing.T) {
	eq(t, "bare", found("x = getenv(\"A\")\n", obligations.Env), none())
	eq(t, "other module", found("import foo\nx = foo.environ[\"A\"]\n", obligations.Env), none())
}

func TestEnvironmentWritesAreNotObligations(t *testing.T) {
	source := `import os
os.environ["W1"] = "1"
os.environ["W2"] += "x"
del os.environ["W3"]
del os.environ["W4"], os.environ["W5"]
os.environ.update({"W6": "1"})
os.environ.clear()
os.environ = {}
`
	eq(t, "found", found(source, obligations.Env), none())
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
}

func TestANonLiteralEnvironmentKeyIsUnresolved(t *testing.T) {
	source := "import os\nk = 'A'\na = os.environ[k]\nb = os.getenv(k)\nc = os.environ.get(k)\nd = k in os.environ\ne = os.getenv(f\"X_{k}\")\n"
	eq(t, "found", found(source, obligations.Env), none())
	if n := len(unresolved(source, obligations.Env)); n != 5 {
		t.Errorf("%d sites: %v", n, run(source).Unresolved)
	}
}

func TestReadingTheWholeEnvironmentIsUnresolved(t *testing.T) {
	for _, expression := range []string{
		"dict(os.environ)", "list(os.environ)", "os.environ.items()", "os.environ.keys()",
		"os.environ.copy()", "{**os.environ}", "os.environ", "map(os.environ.get, names)",
	} {
		source := "import os\nx = " + expression + "\n"
		if n := len(unresolved(source, obligations.Env)); n != 1 {
			t.Errorf("%s: %d sites %v", expression, n, run(source).Unresolved)
		}
	}
	if n := len(unresolved("import os\nfor k in os.environ:\n    print(k)\n", obligations.Env)); n != 1 {
		t.Errorf("loop: %d", n)
	}
	if n := len(unresolved("from os import environ\nx = dict(environ)\n", obligations.Env)); n != 1 {
		t.Errorf("from import: %d", n)
	}
}

func TestForwardingTheEnvironmentToASubprocessIsNotARead(t *testing.T) {
	for _, call := range []string{
		"subprocess.run(cmd, env=os.environ)",
		"subprocess.run(cmd, env=os.environ.copy())",
		`subprocess.run(cmd, env={**os.environ, "X": "1"})`,
		`subprocess.run(cmd, env=dict(os.environ, X="1"))`,
	} {
		eq(t, call, unresolved("import os, subprocess\n"+call+"\n", obligations.Env), none())
	}
	// Copied into a variable first, it is a read of the whole mapping.
	if n := len(unresolved("import os\nenv = os.environ.copy()\nenv[\"X\"] = \"1\"\n", obligations.Env)); n != 1 {
		t.Errorf("copied: %d", n)
	}
	// A keyword other than `env` is not forwarding.
	if n := len(unresolved("import os\nf(environment=os.environ)\n", obligations.Env)); n != 1 {
		t.Errorf("other keyword: %d", n)
	}
}

func TestEveryWayToReadEnvironmentNamesNotKnownGivesAnUnresolvedSite(t *testing.T) {
	for _, expression := range []string{
		"os.environ[name]", "os.getenv(name)", "os.environ.items()", "os.environ.keys()",
		"os.environ.values()", "[k for k in os.environ]", "dict(os.environ)", "dict(**os.environ)",
		"f(**os.environ)", "{**os.environ}", "f(os.environ)", "os.environ.copy()", "map(os.getenv, names)",
	} {
		source := "import os\nx = " + expression + "\n"
		if n := len(unresolved(source, obligations.Env)); n != 1 {
			t.Errorf("%s: %d sites %v", expression, n, run(source).Unresolved)
		}
		eq(t, expression, found(source, obligations.Env), none())
	}
}

func TestTheSameEnvironmentReadsCountThroughNamesImportedFromOs(t *testing.T) {
	for _, expression := range []string{
		"environ[name]", "getenv(name)", "environ.items()", "environ.keys()", "[k for k in environ]",
		"dict(environ)", "dict(**environ)", "{**environ}", "f(environ)", "environ.copy()", "map(getenv, names)",
	} {
		source := "from os import environ, getenv\nx = " + expression + "\n"
		if n := len(unresolved(source, obligations.Env)); n != 1 {
			t.Errorf("%s: %d sites %v", expression, n, run(source).Unresolved)
		}
	}
	aliased := "from os import environ as e, getenv as g\nx = e[k]\ny = g(k)\nfor n in e:\n    pass\n"
	if n := len(unresolved(aliased, obligations.Env)); n != 3 {
		t.Errorf("aliased: %d", n)
	}
}

func TestTheEnvironmentGivenToSomethingOtherThanAProcessIsReadWhole(t *testing.T) {
	eq(t, "forwarded", unresolved("import os, subprocess\nsubprocess.run(['ls'], env=os.environ)\n", obligations.Env), none())
	for _, source := range []string{
		"import os\nimport lib\nlib.configure(env=os.environ)\n",
		"import os\nimport lib\nlib.configure(os.environ)\n",
		"import os\nsnapshot = dict(os.environ)\n",
		"import os\nsnapshot = os.environ.copy()\n",
		"import os\nimport lib\nlib.start(**os.environ)\n",
	} {
		eq(t, source, unresolved(source, obligations.Env), []string{"the whole environment is read, not named variables"})
	}
}

func TestTheEnvironmentGivenToALoaderOrAnAttributeIsASite(t *testing.T) {
	for _, source := range []string{
		"import os\nfrom conf import load\nload(env=os.environ)\n",
		"import os\nclass C:\n    def __init__(self):\n        self.env = os.environ\n    def port(self):\n        return self.env['PORT']\n",
		"import os\nfrom conf import Config\ncfg = Config(os.environ)\n",
	} {
		eq(t, source, unresolved(source, obligations.Env), []string{"the whole environment is read, not named variables"})
	}
}

func TestWSGIKeysAreNotEnvironmentVariables(t *testing.T) {
	source := `from os import environ

def app(environ, start_response):
    return environ['PATH_INFO'], environ.get('HTTP_HOST')
`
	eq(t, "found", found(source, obligations.Env), none())
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
}

func TestEnvironmentWithBytesKeys(t *testing.T) {
	source := "import os\na = os.environb[b\"RAW\"]\nb = os.getenvb(b\"RAW2\")\n"
	eq(t, "found", found(source, obligations.Env), []string{"RAW", "RAW2"})
}

// ---- pydantic settings ---------------------------------------------------------------------------

func TestPydanticSettingsClassesGiveTheirFields(t *testing.T) {
	source := `from pydantic_settings import BaseSettings
import pydantic

class Settings(BaseSettings):
    port: int = 80

class Legacy(pydantic.BaseSettings):
    host: str = 'x'

class Derived(Settings):
    extra: int = 1

class Plain(object):
    port: int = 1
`
	// The fields of the classes that inherit from `BaseSettings`, even indirectly.
	eq(t, "found", found(source, obligations.Env), []string{"EXTRA", "HOST", "PORT"})
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
}

func TestPydanticSettingsFieldsAreEnvironmentVariables(t *testing.T) {
	source := `from pydantic import Field
from pydantic_settings import BaseSettings, SettingsConfigDict

class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_prefix='APP_')
    database_url: str
    port: int = 8080
    token: str = Field('x', alias='API_TOKEN')
    either: str = Field(validation_alias=AliasChoices('E1', 'E2'))
    _private: int = 1
    kind: ClassVar[str] = 'x'

class Child(Settings):
    extra: int = 1
`
	eq(t, "found", found(source, obligations.Env), []string{"API_TOKEN", "APP_DATABASE_URL", "APP_EXTRA", "APP_PORT", "E1", "E2"})
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
	if d, _ := detail(source, obligations.Env, "APP_PORT"); d != "default 8080" {
		t.Errorf("APP_PORT detail %q", d)
	}
}

func TestPydanticSettingsPrefixFormsAndUnresolvedCases(t *testing.T) {
	legacy := `import pydantic

class Settings(pydantic.BaseSettings):
    host: str = 'x'

    class Config:
        env_prefix = 'SVC_'
`
	eq(t, "legacy", found(legacy, obligations.Env), []string{"SVC_HOST"})
	dict := `from pydantic_settings import BaseSettings

class Settings(BaseSettings):
    model_config = {'env_prefix': 'D_'}
    host: str
`
	eq(t, "dict", found(dict, obligations.Env), []string{"D_HOST"})
	dynamic := `from pydantic_settings import BaseSettings, SettingsConfigDict

class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_prefix=PREFIX)
    host: str
`
	eq(t, "dynamic found", found(dynamic, obligations.Env), none())
	eq(t, "dynamic unresolved", unresolved(dynamic, obligations.Env), []string{
		"settings env_prefix is not a string literal",
		"settings fields are read under a prefix that is not known",
	})
	alias := `from pydantic import Field
from pydantic_settings import BaseSettings

class Settings(BaseSettings):
    host: str = Field(alias=NAME)
    port: int = 1
`
	eq(t, "alias found", found(alias, obligations.Env), []string{"PORT"})
	if n := len(unresolved(alias, obligations.Env)); n != 1 {
		t.Errorf("alias: %d sites", n)
	}
	eq(t, "plain", found("class Plain(object):\n    port: int = 1\n", obligations.Env), none())
}

func TestSettingsFieldsFollowAnnotatedAliasesListsAndAncestors(t *testing.T) {
	source := `from typing import Annotated
from pydantic import Field
from pydantic_settings import BaseSettings, SettingsConfigDict
class Base(BaseSettings):
    port: int = 1
    key: Annotated[str, Field(alias='API_TOKEN')] = ''
    host: str = Field('', env=['HOST', 'HOSTNAME'])
class Prod(Base):
    model_config = SettingsConfigDict(env_prefix='PROD_')
`
	eq(t, "found", found(source, obligations.Env), []string{"API_TOKEN", "HOST", "HOSTNAME", "PORT", "PROD_PORT"})
	eq(t, "unresolved", unresolved(source, obligations.Env), none())
}

func TestAnOpaqueSettingsConfigIsASite(t *testing.T) {
	source := `from pydantic_settings import BaseSettings
CONF = make()
class S(BaseSettings):
    model_config = CONF
    port: int = 1
`
	eq(t, "unresolved", unresolved(source, obligations.Env), []string{
		"settings config is not a literal; how its fields are named is not known",
		"settings fields are read under a prefix that is not known",
	})
}

func TestAClassInheritingAnImportedSettingsClassIsASite(t *testing.T) {
	source := `from config import AppSettings
class Prod(AppSettings):
    debug: bool = False
`
	eq(t, "unresolved", unresolved(source, obligations.Env), []string{"settings class inherits from imported AppSettings; its fields are not followed"})
	eq(t, "unrelated", unresolved("from shapes import Point\nclass P(Point):\n    x: int = 0\n", obligations.Env), none())
}

func TestSettingsThatParseTheCommandLineAreFlagAndCommandSites(t *testing.T) {
	source := `from pydantic_settings import BaseSettings, SettingsConfigDict
class S(BaseSettings):
    model_config = SettingsConfigDict(cli_parse_args=True)
    name: str = 'x'
`
	reason := "settings parse the command line (cli_parse_args); their flags and subcommands are not enumerated"
	eq(t, "flag", unresolved(source, obligations.Flag), []string{reason})
	eq(t, "command", unresolved(source, obligations.Command), []string{reason})
	eq(t, "env", found(source, obligations.Env), []string{"NAME"})
	atCall := `from pydantic_settings import BaseSettings
class S(BaseSettings):
    name: str = 'x'
s = S(_cli_parse_args=True)
`
	eq(t, "call", unresolved(atCall, obligations.Flag), []string{reason})
	// Control: cli_parse_args=False says nothing.
	off := strings.ReplaceAll(source, "cli_parse_args=True", "cli_parse_args=False")
	eq(t, "off flag", unresolved(off, obligations.Flag), none())
	eq(t, "off env", unresolved(off, obligations.Env), none())
}

func TestSettingsThatRenameFieldsOrChooseSourcesAreEnvSites(t *testing.T) {
	renamed := `from pydantic_settings import BaseSettings, SettingsConfigDict
from pydantic.alias_generators import to_camel
class S(BaseSettings):
    model_config = SettingsConfigDict(alias_generator=to_camel)
    api_key: str
class T(S):
    model_config = SettingsConfigDict(case_sensitive=True)
    other: str
`
	eq(t, "renamed found", found(renamed, obligations.Env), none())
	reason := "settings config alias_generator renames the fields; the variables they are read from are not enumerated"
	eq(t, "renamed", unresolved(renamed, obligations.Env), []string{reason, reason})
	sources := `from pydantic_settings import BaseSettings
class S(BaseSettings):
    name: str
    @classmethod
    def settings_customise_sources(cls, settings_cls, init, env, dotenv, secrets):
        return (init,)
`
	why := "settings sources are chosen by code; the variables and flags they read are not enumerated"
	eq(t, "sources env", unresolved(sources, obligations.Env), []string{why})
	eq(t, "sources flag", unresolved(sources, obligations.Flag), []string{why})
	unknownKey := `from pydantic_settings import BaseSettings, SettingsConfigDict
class S(BaseSettings):
    model_config = SettingsConfigDict(env_prefix_target='all', env_file='.env')
    name: str
`
	eq(t, "unknown key", unresolved(unknownKey, obligations.Env), []string{"settings config env_prefix_target is not followed; it may change which variables are read"})
}

func TestNestedSettingsUnderADelimiter(t *testing.T) {
	source := `from pydantic import BaseModel
from pydantic_settings import BaseSettings, SettingsConfigDict
class Db(BaseModel):
    host: str = 'h'
    port: int = 1
class S(BaseSettings):
    model_config = SettingsConfigDict(env_nested_delimiter='__')
    db: Db
    name: str = 'n'
`
	eq(t, "found", found(source, obligations.Env), []string{"DB", "DB__HOST", "DB__PORT", "NAME"})
	opaque := "from pydantic_settings import BaseSettings, SettingsConfigDict\nclass S(BaseSettings):\n    model_config = SettingsConfigDict(env_nested_delimiter='__')\n    db: Db\n"
	if n := len(unresolved(opaque, obligations.Env)); n == 0 {
		t.Errorf("an opaque nested model must be a site")
	}
}

func TestSettingsCreatedWithPrivateKeywordsAreSites(t *testing.T) {
	source := `from pydantic_settings import BaseSettings
class S(BaseSettings):
    name: str = 'x'
s = S(_env_prefix='X_')
`
	eq(t, "unresolved", unresolved(source, obligations.Env), []string{"settings are created with _env_prefix; the variables they read are not enumerated"})
	app := "import pydantic_settings\nsource = pydantic_settings.CliSettingsSource(S)\n"
	eq(t, "CliSettingsSource flag", unresolved(app, obligations.Flag), []string{"CliSettingsSource parses the command line; its flags are not enumerated"})
}

// A sanity check that the table of reads is stable when printed: the family detail of a field.
func TestSettingsFieldDetails(t *testing.T) {
	source := "from pydantic_settings import BaseSettings\nclass S(BaseSettings):\n    a: int\n    b: int = 2\n"
	if d, _ := detail(source, obligations.Env, "A"); d != "settings field a" {
		t.Errorf("A: %q", d)
	}
	if d, _ := detail(source, obligations.Env, "B"); d != "default 2" {
		t.Errorf("B: %q", d)
	}
	_ = fmt.Sprint()
}
