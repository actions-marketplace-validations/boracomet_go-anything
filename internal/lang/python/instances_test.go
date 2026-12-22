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

func returnsInstance(class string) string {
	return "returns an instance of `" + class + "`, which would cross as plain data, not as the class"
}

// audit2_python.rs `a_factory_that_returns_the_units_class_stays_in_python` and
// `a_returned_dataclass_stays_and_a_typed_dict_argument_crosses`: a port that returns the recorded
// plain data matches every case, and callers get a dict (a tuple for a NamedTuple).
func TestAFunctionThatReturnsAnInstanceOfTheFilesClassStaysInPython(t *testing.T) {
	exports, kept := bridgeOne(t, "shapes.py", "import enum\nfrom dataclasses import dataclass\nfrom typing import NamedTuple\n\n"+
		"class Point:\n    def __init__(self, x: bool):\n        self.x = x\n\n"+
		"class Color(enum.Enum):\n    RED = 'red'\n\n"+
		"@dataclass\nclass Size:\n    w: bool\n\n"+
		"class Pair(NamedTuple):\n    a: bool\n\n"+
		"def point(x: bool) -> Point:\n    return Point(x)\n\n"+
		"def color(x: bool) -> Color:\n    return Color.RED\n\n"+
		"def size(x: bool) -> Size:\n    return Size(x)\n\n"+
		"def pair(x: bool) -> Pair:\n    return Pair(x)\n\n"+
		"def width(s: Size) -> bool:\n    return s.w\n\n"+
		"def plain(x: bool) -> dict[str, bool]:\n    return {'x': x}\n")
	if len(exports) != 2 || exports[0] != "width" || exports[1] != "plain" {
		t.Errorf("bridged %v, kept %v", exports, kept)
	}
	for name, class := range map[string]string{"point": "Point", "color": "Color", "size": "Size", "pair": "Pair"} {
		if got := keptFor(kept, name); got != name+": "+returnsInstance(class) {
			t.Errorf("%s is kept as %q", name, got)
		}
	}
}

// audit2_python.rs `a_factory_through_a_type_alias_stays_in_python`,
// `annotated_metadata_is_not_a_returned_instance`, `a_quoted_forward_reference_is_a_returned_instance`,
// `a_literal_string_hint_is_not_a_class_instance` and
// `generic_factories_preserve_type_arguments_before_dialect_mapping`. An alias without `TypeAlias`
// is this port's own.
func TestWhereAReturnHintNamesTheFilesClass(t *testing.T) {
	got := blockers(t, "import other\nfrom typing import Annotated, Literal, Optional, TypeAlias\n\n"+
		"class User:\n    pass\n\nclass string:\n    pass\n\n"+
		"Marked: TypeAlias = User\ntype Stated = list[User]\nPlain = User\nUsers = dict[str, User]\n"+
		"Maybe = (\n    User | None\n)\nChained = Users\nTags = Literal['User']\nCount = int\nTwice = int\nTwice = User\n\n"+
		"def listed() -> list[User]:\n    return []\n\n"+
		"def optional() -> Optional[\"User\"]:\n    return None\n\n"+
		"def union() -> int | User:\n    return 1\n\n"+
		"def members() -> tuple[User, int]:\n    return (User(), 1)\n\n"+
		"def annotated() -> Annotated[User, 'tag']:\n    return User()\n\n"+
		"def marked() -> Marked:\n    return User()\n\n"+
		"def stated() -> Stated:\n    return []\n\n"+
		"def plain() -> Plain:\n    return User()\n\n"+
		"def users() -> Users:\n    return {}\n\n"+
		"def maybe() -> Maybe:\n    return None\n\n"+
		"def chained() -> list[Chained]:\n    return []\n\n"+
		"def literal() -> Literal[\"User\"]:\n    return 'User'\n\n"+
		"def metadata() -> Annotated[int, User]:\n    return 1\n\n"+
		"def dotted() -> other.User:\n    return other.user()\n\n"+
		"def text() -> str:\n    return 'ok'\n\n"+
		"def tags() -> Tags:\n    return 'User'\n\n"+
		"def count() -> Count:\n    return 1\n\n"+
		"def twice() -> Twice:\n    return 1\n\n"+
		"def identity[User](n: int) -> list[User]:\n    return []\n\n"+
		"def unhinted(n: int):\n    return n\n")
	want := map[string]string{
		"listed": "User", "optional": "User", "union": "User", "members": "User", "annotated": "User",
		"marked": "User", "stated": "User", "plain": "User", "users": "User", "maybe": "User", "chained": "User",
		"literal": "", "metadata": "", "dotted": "", "text": "", "tags": "", "count": "", "twice": "",
		"identity": "", "unhinted": "",
	}
	for name, class := range want {
		why := ""
		if class != "" {
			why = returnsInstance(class)
		}
		if got[name] != why {
			t.Errorf("%s: %q, want %q", name, got[name], why)
		}
	}
}

// A TypedDict is a dict before and after the bridge (rust-anything keeps the function). An
// instance in one of its fields is not.
func TestAReturnedTypedDictCrossesUnlessAFieldHoldsAnInstance(t *testing.T) {
	got := blockers(t, "from dataclasses import dataclass\nfrom typing import NotRequired, TypedDict\n\n"+
		"@dataclass\nclass Size:\n    w: int\n\n"+
		"class Row(TypedDict):\n    name: str\n    next: 'Row | None'\n\n"+
		"class Wide(Row, total=False):\n    note: str\n\n"+
		"class Deep(TypedDict):\n    name: str\n    sizes: NotRequired[list[Size]]\n\n"+
		"class Deeper(Deep):\n    n: int\n\n"+
		"class Around(TypedDict):\n    inner: Deeper\n\n"+
		"def row() -> Row:\n    return {'name': 'a', 'next': None}\n\n"+
		"def rows() -> list[Wide]:\n    return []\n\n"+
		"def deep() -> Deep:\n    return {'name': 'a'}\n\n"+
		"def deeper() -> list[Deeper]:\n    return []\n\n"+
		"def around() -> Around:\n    return {}\n\n"+
		"def takes_deep(d: Deep) -> str:\n    return d['name']\n")
	want := map[string]string{
		"row": "", "rows": "", "takes_deep": "",
		"deep": returnsInstance("Size"), "deeper": returnsInstance("Size"), "around": returnsInstance("Size"),
	}
	for name, why := range want {
		if got[name] != why {
			t.Errorf("%s: %q, want %q", name, got[name], why)
		}
	}
}

// A reason a function already has comes first, and what it takes before what it returns.
func TestTheReturnedInstanceIsTheLastReason(t *testing.T) {
	source := "from typing import Callable\n\nclass User:\n    pass\n\n" +
		"async def load() -> User:\n    return User()\n\n" +
		"def same(u: User) -> User:\n    return u\n\n" +
		"def factory() -> Callable[[], User]:\n    return User\n\n" +
		"def main() -> User:\n    return User()\n\nif __name__ == '__main__':\n    main()\n"
	got := blockers(t, source)
	if got["load"] != asyncReason || got["same"] != takes("User") || got["main"] != entryPointReason {
		t.Errorf("%v", got)
	}
	if _, kept := bridgeOne(t, "m.py", source); keptFor(kept, "factory") != "factory: takes or returns a function" {
		t.Errorf("kept %v", kept)
	}
}

func TestAHalfWrittenClassDoesNotStopTheReader(t *testing.T) {
	for _, source := range []string{"class Row(TypedDict", "class Row(TypedDict):", "class Row(TypedDict):\n    a:\n", "U =\nclass", "class A(A): pass\ndef f() -> A: ..."} {
		fileExports("m.py", []byte(source))
	}
}
