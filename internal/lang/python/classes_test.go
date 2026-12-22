package python

import (
	"strings"
	"testing"
)

// classBlockers is why each public class of a file stays in Python, "" for one that crosses.
func classBlockers(t *testing.T, source string) map[string]string {
	t.Helper()
	_, classes := fileExports("m.py", []byte(source))
	if len(classes) == 0 {
		t.Fatal("no class is exported")
	}
	out := map[string]string{}
	for _, c := range classes {
		out[c.Name] = ""
		if c.Blocker != nil {
			out[c.Name] = *c.Blocker
		}
	}
	return out
}

func wantBlockers(t *testing.T, got, want map[string]string) {
	t.Helper()
	for name, why := range want {
		if g, ok := got[name]; !ok || g != why {
			t.Errorf("%s: %q, want %q", name, g, why)
		}
	}
}

func methodReturns(method, class string) string {
	return "method `" + method + "` " + returnsInstance(class)
}

// The three kinds of class through `bridge`: what stays is named with its reason, the rest of the
// file crosses.
func TestClassesWhoseCallersWouldNoticeTheSwitchStayInPython(t *testing.T) {
	exports, kept := bridgeOne(t, "boxes.py", "class Size:\n    def __init__(self, n: int):\n        self._n = n\n    def get(self) -> int:\n        return self._n\n\n"+
		"class Box:\n    def __init__(self, n: int):\n        self._n = n\n    def size(self) -> Size:\n        return Size(self._n)\n\n"+
		"class Named:\n    def __init__(self, *, size: int):\n        self._size = size\n    def get(self) -> int:\n        return self._size\n\n"+
		"class Scale:\n    def by(self, n: int, *, factor: int = 2) -> int:\n        return n * factor\n\n"+
		"class User:\n    def __init__(self, n: int):\n        self._n = n\n    def rename(self, name: str) -> str:\n        self.name = name\n        return name\n")
	if len(exports) != 1 || exports[0] != "class Size" {
		t.Errorf("bridged %v, kept %v", exports, kept)
	}
	for name, want := range map[string]string{
		"Box":   "class: " + methodReturns("size", "Size"),
		"Named": "class: constructor takes a keyword-only parameter `size`",
		"Scale": "class: `by`: takes a keyword-only parameter `factor`",
		"User":  "class: public attribute `name` set by `rename`",
	} {
		if got := keptFor(kept, name); got != name+": "+want {
			t.Errorf("%s is kept as %q", name, got)
		}
	}
}

// Upstream refuses only the class itself and `Self`: any other class of the file reaches callers
// as a dict too.
func TestAMethodThatReturnsAnotherClassOfTheFile(t *testing.T) {
	head := "import enum\nfrom dataclasses import dataclass\nfrom typing import Annotated, Literal, Optional, TypedDict\n\n" +
		"class Size:\n    pass\n\nclass Color(enum.Enum):\n    RED = 'red'\n\n@dataclass\nclass Limits:\n    low: int\n\n" +
		"class Row(TypedDict):\n    name: str\n\nclass Deep(TypedDict):\n    size: Size\n\nSizes = list[Size]\n\n"
	want := map[string]string{
		"Size": "Size", "'Size'": "Size", "Optional[\"Size\"]": "Size", "dict[str, list[Size]]": "Size",
		"tuple[int, Size]": "Size", "Annotated[Size, 'tag']": "Size", "Sizes": "Size", "Color": "Color",
		"Limits": "Limits", "Deep": "Size", "list[Boxes]": "Box",
		"int": "", "Row": "", "Literal['Size']": "", "Annotated[int, Size]": "", "other.Size": "",
	}
	for hint, class := range want {
		got := classBlockers(t, head+"class Box:\n    def get(self) -> "+hint+":\n        ...\n\nBoxes = list[Box]\n")
		why := ""
		if class != "" {
			why = methodReturns("get", class)
		}
		wantBlockers(t, got, map[string]string{"Box": why})
	}
}

func TestTheReturnedClassIsReadInTheScopeOfTheClass(t *testing.T) {
	wantBlockers(t, classBlockers(t, "class Size:\n    pass\n\n"+
		"class Param[Size]:\n    def get(self) -> list[Size]:\n        ...\n\n"+
		"class Own:\n    def get[Size](self) -> list[Size]:\n        ...\n\n"+
		"class Bound[T: Size]:\n    def get(self) -> list[T]:\n        ...\n\n"+
		"class Holder:\n    class Part:\n        pass\n    def part(self) -> Part:\n        ...\n\n"+
		"class Other:\n    def part(self) -> Part:\n        ...\n\n"+
		"class Private:\n    def _size(self) -> Size:\n        ...\n    def get(self) -> int:\n        ...\n\n"+
		"class Same:\n    def clone(self) -> 'Same':\n        ...\n"), map[string]string{
		"Param": "", "Own": "", "Bound": "", "Other": "", "Private": "",
		"Holder": methodReturns("part", "Part"),
		"Same":   "method `clone` returns an instance",
	})
}

// audit2_python.rs `keyword_only_constructor_keeps_the_class_in_python` and
// `keyword_only_method_keeps_the_class_in_python`: the recorder passes every argument of a class by
// position, so each scenario was a TypeError.
func TestAKeywordOnlyParameterKeepsTheClassInPython(t *testing.T) {
	wantBlockers(t, classBlockers(t, "class Init:\n    def __init__(self, n: int, *, size: int, wide: bool = False):\n        self._n = n\n\n"+
		"class Method:\n    def greet(self, name: str, *, loud: bool = False) -> str:\n        return name\n\n"+
		"class Private:\n    def _greet(self, *, loud: bool) -> str:\n        return ''\n    def get(self) -> int:\n        return 1\n\n"+
		"class Before:\n    def get(self, n: int, /, k: int = 1) -> int:\n        return n\n\n"+
		"class Earlier:\n    def run(self, fn, *, n: int) -> int:\n        return fn(n)\n"), map[string]string{
		"Init":    "constructor takes a keyword-only parameter `size`",
		"Method":  "`greet`: takes a keyword-only parameter `loud`",
		"Private": "", "Before": "",
		"Earlier": "`run`: calls its parameter `fn`: a callable",
	})
	// audit2_python.rs `a_top_level_keyword_only_function_still_crosses`: `record` calls a function
	// with its keywords.
	if got := blockers(t, "def scale(x: float, *, factor: float = 2.0) -> float:\n    return x * factor\n"); got["scale"] != "" {
		t.Errorf("scale stays: %s", got["scale"])
	}
}

// audit2_python.rs `public_attribute_set_outside_init_keeps_the_class_in_python`: the wrapper has
// the methods only, so callers lose the attribute.
func TestAPublicAttributeSetByAnyMethodKeepsTheClassInPython(t *testing.T) {
	const byName = "public attribute `name` set by `act`"
	for statement, want := range map[string]string{
		"self.name = 1":                               byName,
		"self.name: int = 1":                          byName,
		"self.name += 1":                              byName,
		"self._n = self.name = 1":                     byName,
		"self._n, self.name = 1, 2":                   byName,
		"*self.name, self._n = 1, 2":                  byName,
		"self._n, *self.name = 1, 2":                  byName,
		"[self._n, (*self.name,)] = 1, (2, 3)":        byName,
		"for self.name in [1]: pass":                  byName,
		"for i, self.name in [(1, 2)]: pass":          byName,
		"with open('f') as self.name: pass":           byName,
		"setattr(self, 'name', 1)":                    byName,
		"setattr(self, 'na' 'me', 1)":                 byName,
		"object.__setattr__(self, 'name', 1)":         byName,
		"super().__setattr__('name', 1)":              byName,
		"self.__setattr__('name', 1)":                 byName,
		"setattr(self, key, 1)":                       "`act` writes attributes through `setattr`",
		"setattr(self, f'{key}_n', 1)":                "`act` writes attributes through `setattr`",
		"setattr(self, *pair)":                        "`act` writes attributes through `setattr`",
		"self.__dict__['name'] = 1":                   "`act` writes attributes through `__dict__`",
		"self.__dict__[key] += 1":                     "`act` writes attributes through `__dict__`",
		"self.__dict__ = {'name': 1}":                 "`act` writes attributes through `__dict__`",
		"self.__dict__ |= {'name': 1}":                "`act` writes attributes through `__dict__`",
		"self.__dict__.update(name=1)":                "`act` writes attributes through `__dict__`",
		"self.__dict__.setdefault('name', 1)":         "`act` writes attributes through `__dict__`",
		"vars(self)['name'] = 1":                      "`act` writes attributes through `vars(self)`",
		"vars(self).update(name=1)":                   "`act` writes attributes through `vars(self)`",
		"if self._n:\n            self.name = 1":      byName,
		"def helper():\n            self.name = 1":    byName,
		"class Inner:\n            self.name = 1":     byName,
		"class Inner:\n            if 1: self.name=1": byName,
		"f = lambda v: setattr(self, 'name', v)":      byName,

		"self._name = 1":                       "",
		"self._n, self._m = 1, 2":              "",
		"self._n.name = 1":                     "",
		"self._n['name'] = 1":                  "",
		"other.name = 1":                       "",
		"name = self._n":                       "",
		"setattr(self, '_name', 1)":            "",
		"setattr(self, '_' + key, 1)":          "",
		"setattr(self, '_%s' % key, 1)":        "",
		"setattr(self, f'_{key}', 1)":          "",
		"setattr(other, 'name', 1)":            "",
		"object.__setattr__(other, 'name', 1)": "",
		"self.__dict__['_name'] = 1":           "",
		"n = self.__dict__['name']":            "",
		"n = self.__dict__.get('name')":        "",
		"n = vars(self)":                       "",
		"other.__dict__['name'] = 1":           "",
		"vars(other)['name'] = 1":              "",
		"self._n.__dict__['name'] = 1":         "",
		"self._n.update(name=1)":               "",
		// A nested function or class with a `self` of its own.
		"def helper(self):\n            self.name = 1":                                                       "",
		"def helper(self: object):\n            self.name = 1":                                               "",
		"def helper(n, self=None):\n            self.name = 1":                                               "",
		"def helper(n, self: int = 1):\n            self.name = 1":                                           "",
		"def helper(*self):\n            self.name = 1":                                                      "",
		"f = lambda self: setattr(self, 'name', 1)":                                                          "",
		"class Inner:\n            def __init__(self):\n                self.name = 1":                       "",
		"class Inner:\n            def make(this):\n                this.name = 1":                           "",
		"class Inner:\n            if 1:\n                def run(self):\n                    self.name = 1": "",
		"class Inner:\n            @deco\n            def run(self):\n                self.name = 1":         "",
	} {
		source := "class Act:\n    def __init__(self):\n        self._n = 1\n\n    def act(self, key: str) -> int:\n        " + statement + "\n        return 1\n"
		if got := classBlockers(t, source)["Act"]; got != want {
			t.Errorf("%s: %q, want %q", statement, got, want)
		}
	}
}

// Every method counts, the ones no caller sees too, and an attribute is named once.
func TestWhichMethodSetsThePublicAttribute(t *testing.T) {
	wantBlockers(t, classBlockers(t, "class Hidden:\n    def _fill(self):\n        self.name = 1\n    def get(self) -> int:\n        return 1\n\n"+
		"class Twice:\n    def rename(self) -> int:\n        self.name = 1\n        self.name = 2\n        return 1\n    def again(self) -> int:\n        self.name = 3\n        return 1\n\n"+
		"class Init:\n    def rename(self) -> int:\n        self.name = 1\n        return 1\n    def __init__(self):\n        self.name = 0\n        setattr(self, 'size', 1)\n        self.n += 1\n\n"+
		"class Outer:\n    def __init__(self):\n        self._n = 1\n\n    class Inner:\n        def __init__(self):\n            self.value = 1\n"), map[string]string{
		"Hidden": "public attribute `name` set by `_fill`",
		"Twice":  "public attribute `name` set by `rename`",
		"Init":   "public attribute `n`, public attribute `name`, public attribute `size`",
		"Outer":  "",
	})
}

func TestAHalfWrittenMethodDoesNotStopTheReader(t *testing.T) {
	for _, body := range []string{"self.", "self. = 1", "setattr(", "setattr(self", "setattr(self,)", "self.__dict__[", "self.__dict__[] = 1", "vars(self", "object.__setattr__()", "self.__dict__.setdefault()", "for self.", "def f(", "lambda self", "with x as"} {
		fileExports("m.py", []byte("class A:\n    def f(self) -> int:\n        "+body))
	}
	fileExports("m.py", []byte("class A:\n    def f(self) -> int:\n        x = "+strings.Repeat("(", 5000)))
}
