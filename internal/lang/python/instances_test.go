package python

import (
	"testing"
)

func blockers(t *testing.T, source string) map[string]string {
	t.Helper()
	fns, _ := fileExports("m.py", []byte(source))
	if len(fns) == 0 {
		t.Fatal("no function is exported")
	}
	out := map[string]string{}
	for _, f := range fns {
		out[f.Name] = f.Blocker
	}
	return out
}

func takes(class string) string {
	return "takes an instance of `" + class + "`, which would cross as plain data, not as the class"
}

// audit2_python.rs and unobserved_effects.rs (#2860): a value of the module's own Enum or class
// reaches the port as plain data, and every recorded input is a failing call.
func TestAFunctionThatTakesTheModulesEnumOrClassStaysInPython(t *testing.T) {
	exports, kept := bridgeOne(t, "values.py", "import enum\n\n"+
		"class Color(enum.Enum):\n    RED = 'red'\n\n"+
		"class Point:\n    def __init__(self, x: int):\n        self.x = x\n\n"+
		"def name_of(c: Color) -> str:\n    return c.name\n\n"+
		"def left(p: Point) -> int:\n    return p.x\n\n"+
		"def json_values(count: int, name: str, items: list[int], labels: dict[str, str]) -> str:\n    return name\n")
	if len(exports) != 1 || exports[0] != "json_values" {
		t.Errorf("bridged %v, kept %v", exports, kept)
	}
	for name, class := range map[string]string{"name_of": "Color", "left": "Point"} {
		if got := keptFor(kept, name); got != name+": "+takes(class) {
			t.Errorf("%s is kept as %q", name, got)
		}
	}
}

// audit2_python.rs `a_function_that_takes_the_units_dataclass_can_cross` and
// `a_returned_dataclass_stays_and_a_typed_dict_argument_crosses` (the parameter half): the
// recorder builds a dataclass from its fields, and a TypedDict is a dict.
func TestDataclassAndTypedDictParametersCross(t *testing.T) {
	for name, why := range blockers(t, "import dataclasses\nfrom dataclasses import dataclass\nfrom typing import TypedDict\n\n"+
		"@dataclass\nclass User:\n    name: str\n\n"+
		"@dataclasses.dataclass(frozen=True)\nclass Limits:\n    low: int\n\n"+
		"class Row(TypedDict):\n    name: str\n\n"+
		"class Wide(Row, total=False):\n    note: str\n\n"+
		"def user(u: User) -> str:\n    return u.name\n\n"+
		"def limits(v: Limits | None = None) -> int:\n    return 1\n\n"+
		"def row(r: Row) -> str:\n    return r['name']\n\n"+
		"def wide(r: Wide) -> str:\n    return r['name']\n") {
		if why != "" {
			t.Errorf("%s stays: %s", name, why)
		}
	}
}

func TestWhereAHintNamesTheModulesClass(t *testing.T) {
	got := blockers(t, "import other\nfrom typing import Annotated, Literal, Optional\n\n"+
		"class User:\n    pass\n\n"+
		"class Child(User):\n    pass\n\n"+
		"def quoted(u: 'User') -> int:\n    return 1\n\n"+
		"def nested(us: dict[str, list[Optional[User]]]) -> int:\n    return 1\n\n"+
		"def default(n: int, u: User | None = None) -> int:\n    return n\n\n"+
		"def keyword(*, u: Child) -> int:\n    return 1\n\n"+
		"def annotated(u: Annotated[User, 'a user']) -> int:\n    return 1\n\n"+
		"def literal(tag: Literal[\"User\", \"a]b\", 'User']) -> str:\n    return tag\n\n"+
		"def metadata(n: Annotated[int, User, 'User']) -> int:\n    return n\n\n"+
		"def dotted(u: other.User) -> int:\n    return 1\n\n"+
		"def longer(u: UserName) -> int:\n    return 1\n\n"+
		"def mixed(tag: Literal['x'] | User) -> int:\n    return 1\n")
	want := map[string]string{
		"quoted": takes("User"), "nested": takes("User"), "default": takes("User"), "keyword": takes("Child"),
		"annotated": takes("User"), "mixed": takes("User"),
		"literal": "", "metadata": "", "dotted": "", "longer": "",
	}
	for name, why := range want {
		if got[name] != why {
			t.Errorf("%s: %q, want %q", name, got[name], why)
		}
	}
}

// audit2_python.rs `type_parameter_shadowing_module_class_is_not_blocked`,
// `alias_to_module_class_still_blocks_when_type_parameter_shares_name` and
// `a_type_parameter_does_not_shadow_inside_a_module_alias`.
func TestATypeParameterHidesTheClassInTheHintAndNotInsideAnAlias(t *testing.T) {
	got := blockers(t, "class User:\n    pass\n\ntype A = User\ntype B = A\n\n"+
		"def identity[User](value: User) -> int:\n    return 1\n\n"+
		"def bounded[T: User](value: T) -> int:\n    return 1\n\n"+
		"def packed[*User](value: User) -> int:\n    return 1\n\n"+
		"def consume[User](value: A) -> int:\n    return 1\n\n"+
		"def through[A](value: B) -> int:\n    return 1\n\n"+
		"def hidden[A](value: A) -> int:\n    return 1\n")
	want := map[string]string{
		"identity": "", "bounded": "", "packed": "", "hidden": "",
		"consume": takes("User"), "through": takes("User"),
	}
	for name, why := range want {
		if got[name] != why {
			t.Errorf("%s: %q, want %q", name, got[name], why)
		}
	}
}

// The reason a function already has says more than the class it takes.
func TestAnEarlierReasonComesFirst(t *testing.T) {
	got := blockers(t, "class User:\n    pass\n\nasync def load(u: User) -> int:\n    return 1\n\n"+
		"def main(u: User) -> int:\n    return 1\n\nif __name__ == '__main__':\n    main(User())\n")
	if got["load"] != asyncReason || got["main"] != entryPointReason {
		t.Errorf("%v", got)
	}
}
