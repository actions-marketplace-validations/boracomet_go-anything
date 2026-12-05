package python

import (
	"reflect"
	"strings"
	"testing"
)

func TestCodeInsideAnInterpolationStaysVisibleAndTheTextAroundItDoesNot(t *testing.T) {
	blanked := blank("def home(x):\n    return f\"{os.environ['HOME']}/{x}\"")
	if !strings.Contains(blanked, "os.environ") {
		t.Errorf("the environment read was blanked: %q", blanked)
	}
	// Text that only looks like code, outside an interpolation, is still blanked, and a plain
	// Python string is not an f-string.
	plain := blank("x = \"os.environ {os.environ}\"\nf = f\"os.environ {1}\"")
	if strings.Contains(plain, "os.environ") {
		t.Errorf("%q", plain)
	}
	// Offsets and line breaks stay.
	src := "a = '''x\ny'''  # c\nb = 1\n"
	if got := blank(src); len(got) != len(src) || strings.Count(got, "\n") != 3 {
		t.Errorf("%q", got)
	}
}

func TestATopLevelFunctionIsKeptOnlyForWhatIsNotSeen(t *testing.T) {
	seen := observed([]string{"xs", "s"}, "def f(xs, s):\n    xs.append(1)\n    print(s)\n    return s")
	if !reflect.DeepEqual(seen.Mutates, []string{"xs"}) || !seen.Prints {
		t.Errorf("%+v", seen)
	}
	if r := functionReason([]string{"xs"}, "def f(xs):\n    xs.append(1)\n    print(xs)\n    return 1"); r != "" {
		t.Errorf("%q", r)
	}
	// Standard error and a file object are not captured.
	for _, code := range []string{
		"def f(s):\n    print(s, file=sys.stderr)\n    return s",
		"def f(s):\n    sys.stderr.write(s)\n    return s",
	} {
		if r := functionReason([]string{"s"}, code); !strings.Contains(r, "prints") {
			t.Errorf("%s: %q", code, r)
		}
	}
	// Methods keep the old rule: `reason` is what a class method goes through.
	if r := reason([]string{"xs"}, "def f(self, xs):\n    xs.append(1)\n    return 1"); r == "" {
		t.Error("a method that changes its argument stays")
	}
	if r := reason([]string{"xs"}, "def f(self, xs):\n    xs.append(1)\n    return 1"); !strings.Contains(r, "the recording only compares return values, not the arguments after the call") {
		t.Errorf("%q", r)
	}
}

func TestMutationSpellings(t *testing.T) {
	for _, c := range []struct{ param, code string }{
		{"xs", "def f(xs):\n    xs.sort()\n    return 1"},
		{"xs", "def f(xs):\n    xs[0] += 1\n    return 1"},
		{"d", "def f(d):\n    del d['k']\n    return 1"},
		{"o", "def f(o):\n    o.n = 99\n    return 1"},
		{"o", "def f(o):\n    o.a.b += 1\n    return 1"},
		{"o", "def f(o):\n    o.a[0] = 1\n    return 1"},
		{"o", "def f(o):\n    o.set_name('x')\n    return 1"},
	} {
		why := reason([]string{c.param}, c.code)
		if !strings.Contains(why, "mutates") {
			t.Errorf("%s: %q", c.code, why)
		}
	}
}

func TestPureCodeHasNoEffect(t *testing.T) {
	for _, c := range []struct{ param, code string }{
		{"xs", "def f(xs):\n    \"\"\"print(xs)\"\"\"\n    return sorted(xs)"},
		{"xs", "def f(xs):\n    ys = list(xs)\n    ys.append(1)\n    return ys"},
		{"xs", "def f(xs):\n    return [x for x in xs if x == 1]"},
		{"d", "def f(d):\n    dd = dict(d)\n    del dd['k']\n    return dd"},
		{"xs", "def f(xs):\n    # xs.append(1)\n    return len(xs)"},
	} {
		if why := reason([]string{c.param}, c.code); why != "" {
			t.Errorf("%s: %q", c.code, why)
		}
	}
}

func TestPrintsAreFoundButNotLookAlikes(t *testing.T) {
	if reason(nil, "def f():\n    print(1)\n    return 2") == "" {
		t.Error("print")
	}
	if reason(nil, "def f():\n    pprint(1)\n    return 2") != "" {
		t.Error("pprint is not print")
	}
	if reason(nil, "def f():\n    log.print(1)\n    return 2") != "" {
		t.Error("x.print is not a global print")
	}
}

func TestEnvironmentClockAndStateAreFound(t *testing.T) {
	why := reason([]string{"x"}, "def f(x):\n    return os.environ.get('HOME', '') + x")
	if !strings.Contains(why, "environment") {
		t.Errorf("%q", why)
	}
	// The clock matters when nothing is passed: one recorded case is one moment.
	if reason(nil, "def f():\n    return time.time()") == "" {
		t.Error("clock")
	}
	if reason([]string{"t"}, "def f(t):\n    return t + time.time()") != "" {
		t.Error("a function that takes the time as an argument is fine")
	}
	if state := reason(nil, "def counter():\n    global n\n    n += 1\n    return n"); !strings.Contains(state, "state") {
		t.Errorf("%q", state)
	}
	// Comments and strings mention the words without reading anything.
	if why := reason([]string{"x"}, "def f(x):\n    # os.environ\n    return 'os.environ' + x"); why != "" {
		t.Errorf("%q", why)
	}
}

func TestValueReturns(t *testing.T) {
	if hasValueReturn("def f():\n    return\n") {
		t.Error("a bare return gives no value")
	}
	if !hasValueReturn("def f():\n    return None\n") {
		t.Error("return None gives a value")
	}
	if hasValueReturn("def f():\n    # return 1\n    x = 'return 1'\n    returned = 1\n") {
		t.Error("comments, strings and longer names are not returns")
	}
}

func TestTheWiderClockAndEnvironmentListsAndASpaceBeforeTheParenthesis(t *testing.T) {
	for _, call := range []string{"time.localtime()", "time.strftime('%Y')", "time.ctime()", "time.perf_counter()",
		"datetime.datetime.now()", "time.time ()", "os.urandom(4)"} {
		if r := functionReason(nil, "def f():\n    return "+call+"\n"); !strings.Contains(r, "reads the clock or randomness") {
			t.Errorf("%s: %q", call, r)
		}
	}
	for _, call := range []string{"os.getpid()", "getpass.getuser()", "platform.node()", "tempfile.gettempdir()", "os.getenv ('HOME')"} {
		if r := functionReason([]string{"x"}, "def f(x):\n    return str(x) + str("+call+")\n"); !strings.Contains(r, "reads the environment") {
			t.Errorf("%s: %q", call, r)
		}
	}
	// With an argument, a clock read is varied by its input; a name that only ends like one is not.
	for _, code := range []string{"def f(t):\n    return time.strftime('%Y', t)\n", "def f(x):\n    return my_os.getpid_count(x)\n"} {
		if r := functionReason([]string{"x"}, code); r != "" {
			t.Errorf("%q: %q", code, r)
		}
	}
}
