package spring_test

// analyze --whole-app on a Spring Boot fixture: the framework map, the decisions and the
// dependency table that sends Spring to the standard library.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"

	_ "github.com/boracomet/go-anything/internal/lang/java"
)

func whole(t *testing.T, root string) *analyze.WholeApp {
	t.Helper()
	r, err := analyze.Run(root, analyze.Options{WholeApp: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.WholeApp == nil {
		t.Fatal("no whole-app plan")
	}
	return r.WholeApp
}

func topics(a *analyze.WholeApp) []string {
	var out []string
	for _, d := range a.Decisions {
		out = append(out, d.Topic)
	}
	return out
}

func TestWholeAppMapsASpringAppToTheStandardLibrary(t *testing.T) {
	w := whole(t, filepath.Join("..", "..", "testdata", "fixtures", "analyze", "spring"))
	f := w.Framework
	if f == nil || f.Name != "spring" || f.Version != "3.3.4" || f.Module != "net/http" {
		t.Fatalf("framework: %+v", f)
	}
	if w.Shape != "server" {
		t.Errorf("shape %s", w.Shape)
	}
	fits := map[string]string{}
	for _, p := range f.Parts {
		fits[p.Part] = p.Fit
	}
	for part, fit := range map[string]string{"controllers and routes": "good", "JPA entities": "partial", "bean validation": "partial", "configuration": "partial"} {
		if fits[part] != fit {
			t.Errorf("%s: fit %q, want %q (%v)", part, fits[part], fit, fits)
		}
	}
	for _, d := range w.Dependencies {
		if strings.HasPrefix(d.Name, "org.springframework") && (d.Go == nil || *d.Go != "net/http") {
			t.Errorf("%s is not mapped to net/http: %+v", d.Name, d)
		}
	}
	got := strings.Join(topics(w), "\n")
	if !strings.Contains(got, "framework") {
		t.Errorf("no framework decision: %s", got)
	}
	// Spring's own packages and the units blocked on Spring are the framework decision's: they
	// are not asked one by one.
	for _, no := range []string{"dependency org.springframework", "dependency jakarta.validation", "blocked "} {
		if strings.Contains(got, no) {
			t.Errorf("a decision %q is asked, the framework covers it:\n%s", no, got)
		}
	}
	if !strings.Contains(w.Decisions[0].Recommendation, "app front-door --spring") {
		t.Errorf("the shape decision does not point to the Spring front door: %s", w.Decisions[0].Recommendation)
	}
}

// A part Go has no counterpart for is a decision of its own.
func TestASpringPartWithNoCounterpartIsAsked(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"pom.xml": `<project><parent><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-parent</artifactId><version>3.4.0</version></parent>
<dependencies><dependency><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-web</artifactId></dependency>
<dependency><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-security</artifactId></dependency></dependencies></project>`,
		"src/main/java/a/App.java": "package a;\nimport org.springframework.boot.SpringApplication;\nimport org.springframework.boot.autoconfigure.SpringBootApplication;\n@SpringBootApplication\npublic class App { public static void main(String[] args) { SpringApplication.run(App.class, args); } }\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w := whole(t, root)
	if !strings.Contains(strings.Join(topics(w), "\n"), "spring Spring Security") {
		t.Errorf("Spring Security is not asked: %v", topics(w))
	}
}
