package frontdoor

import (
	"strings"
	"testing"
)

func TestRoutesParseAndOverlapsAreRefused(t *testing.T) {
	r, err := ParseRoute("get /div/{a}/{b}")
	if err != nil || r.Key() != "GET /div/{a}/{b}" {
		t.Fatalf("%v %v", r, err)
	}
	if r, _ := ParseRoute("/any"); r.Method != "" {
		t.Error(r)
	}
	for _, bad := range []string{"FETCH /x", "GET x", "GET /x?y"} {
		if _, err := ParseRoute(bad); err == nil {
			t.Errorf("%s parsed", bad)
		}
	}
	s := &State{Units: []WiredUnit{{Name: "api", Routes: []string{"GET /hello", "*", "GET /users/{id}", "GET /files/{*rest}"}}}}
	for _, ok := range []string{"POST /hello", "DELETE /users/{id}", "GET /users/me", "GET /users/{name}/posts", "GET /files/x/{*rest}", "GET /users/{{id}}"} {
		if _, err := checkRoutes(s, "other", []string{ok}); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, clash := range []string{"GET /hello", "/hello", "*", "GET /users/{name}", "GET /users/{*rest}", "/files/{name}"} {
		if _, err := checkRoutes(s, "other", []string{clash}); err == nil {
			t.Errorf("%s accepted", clash)
		}
	}
	if _, err := checkRoutes(s, "api", []string{"GET /hello"}); err != nil {
		t.Errorf("a unit may wire its own routes again: %v", err)
	}
}

func TestCommandsAreInferredFromSuccessfulCases(t *testing.T) {
	cases := []recordedCase{
		{[]string{"upper", "--loud", "x"}, true},
		{[]string{"lower", "-q", "--width=3", "y"}, true},
		{[]string{"broken"}, false},
		{nil, false},
	}
	commands, flags, note := inferCLI(cases, nil)
	if strings.Join(commands, ",") != "lower,upper" || note != "" {
		t.Fatalf("%v %q", commands, note)
	}
	if f := flags["lower"]["width"]; f == nil || !f.TakesValue {
		t.Errorf("--width=3 takes a value: %+v", flags["lower"])
	}
	if f := flags["lower"]["short-q"]; f == nil || f.Short != "q" {
		t.Errorf("-q: %+v", flags["lower"])
	}
	commands, _, note = inferCLI(append(cases, recordedCase{[]string{"./x.json"}, true}), nil)
	if len(commands) != 0 || !strings.Contains(note, "`./x.json` is a free first argument") || !strings.Contains(note, "--command lower --command upper") {
		t.Errorf("%v %q", commands, note)
	}
	commands, _, _ = inferCLI(cases, []string{"upper"})
	if strings.Join(commands, ",") != "upper" {
		t.Errorf("explicit commands: %v", commands)
	}
}

func TestNamesAndSwitches(t *testing.T) {
	for module, want := range map[string]string{"textkit_go": "GO_ANYTHING_UNIT_TEXTKIT", "my-tool-go": "GO_ANYTHING_UNIT_MY_TOOL", "type_go": "GO_ANYTHING_UNIT_TYPE"} {
		if got := KillSwitch(module); got != want {
			t.Errorf("%s: %s", module, got)
		}
	}
	if ident("type") != "unit_type" || ident("cli") != "unit_cli" || ident("9lives") != "unit_9lives" {
		t.Error(ident("type"), ident("cli"), ident("9lives"))
	}
	if packageName("My Tool!") != "my-tool" || packageName("42") != "app-42" {
		t.Error(packageName("My Tool!"), packageName("42"))
	}
	if !isStub(cliGlueGo("app", "x_go", "x")) || !isStub(httpGlueGo("x_go", "x")) || isStub("package x\n") {
		t.Error("stub detection")
	}
}
