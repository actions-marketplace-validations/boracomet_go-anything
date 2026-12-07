package spring

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture() string {
	return filepath.Join("..", "..", "testdata", "fixtures", "analyze", "spring")
}

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDetectReadsAMavenSpringBootApp(t *testing.T) {
	a := Detect(fixture())
	if a == nil {
		t.Fatal("the Spring fixture is not recognised")
	}
	if a.Version != "3.3.4" || a.Build != "maven" || a.Main != "src/main/java/com/example/notes/NotesApplication.java" || a.Reactive {
		t.Errorf("app: %+v", a)
	}
	for _, s := range []string{"spring-boot-starter-web", "spring-boot-starter-data-jpa", "postgresql"} {
		found := false
		for _, x := range a.Starters {
			found = found || x == s
		}
		if !found {
			t.Errorf("starter %s missing: %v", s, a.Starters)
		}
	}
}

func TestDetectReadsGradleAndTheContextPath(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"build.gradle.kts": `plugins { id("org.springframework.boot") version "3.2.1" }
dependencies {
    implementation("org.springframework.boot:spring-boot-starter-webflux")
    implementation("org.springframework.boot:spring-boot-starter-security")
}`,
		"src/main/java/a/App.java":                  `package a; @SpringBootApplication class App {}`,
		"src/main/resources/application.yml":        "server:\n  servlet:\n    context-path: /shop/  # the prefix\nspring:\n  datasource:\n    url: ${DATABASE_URL}\n",
		"src/main/java/a/build/Builder.java":        "package a.build; @Service class Builder {}",
		"build/generated/x/Generated.java":          "package x; @Service class Generated {}",
		"src/test/java/a/AppTest.java":              "package a; @SpringBootApplication class AppTest {}",
		"src/main/resources/templates/index.html":   "<p>hi</p>",
		"src/main/java/a/web/Hello.java":            "package a.web; @RestController class Hello { @GetMapping(\"/\") String hi() { return \"hi\"; } }",
		"src/main/resources/application.properties": "",
	})
	a := Detect(root)
	if a == nil {
		t.Fatal("not recognised")
	}
	if a.Version != "3.2.1" || a.Build != "gradle" || a.ContextPath != "/shop" || !a.Reactive {
		t.Errorf("app: %+v", a)
	}
	parts := Parts(root, a)
	byName := map[string]Part{}
	for _, p := range parts {
		byName[p.Part] = p
	}
	if p := byName["beans and dependency injection"]; p.Found != "1 bean class" {
		t.Errorf("beans: %q (a package named build is read, build output and tests are not)", p.Found)
	}
	for _, want := range []string{"WebFlux (reactive)", "Spring Security", "server-side views", "controllers and routes"} {
		if _, ok := byName[want]; !ok {
			t.Errorf("no part %q", want)
		}
	}
	if !strings.Contains(byName["controllers and routes"].Note, "/shop") {
		t.Errorf("the route note does not name the context path: %q", byName["controllers and routes"].Note)
	}
	if !strings.Contains(byName["configuration"].Found, "DATABASE_URL") {
		t.Errorf("configuration: %q", byName["configuration"].Found)
	}
	if parts[0].Fit != "none" {
		t.Errorf("the parts with no counterpart come first: %+v", parts[0])
	}
}

// A module of a multi-module build inherits Spring Boot from the root pom.
func TestDetectReadsTheVersionOfAParentPom(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"pom.xml":                   "<project><parent><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-parent</artifactId><version>3.5.16</version></parent><artifactId>tut</artifactId><packaging>pom</packaging></project>",
		"svc/pom.xml":               "<project><parent><groupId>g</groupId><artifactId>tut</artifactId><version>1</version></parent><artifactId>svc</artifactId><dependencies><dependency><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-web</artifactId></dependency><dependency><groupId>com.h2database</groupId><artifactId>h2</artifactId></dependency></dependencies></project>",
		"svc/src/main/java/A.java":  "@SpringBootApplication class A {}",
		"lone/pom.xml":              "<project><parent><groupId>g</groupId><artifactId>x</artifactId><relativePath/></parent><dependencies><dependency><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-web</artifactId></dependency></dependencies></project>",
		"lone/src/main/java/A.java": "@SpringBootApplication class A {}",
	})
	a := Detect(filepath.Join(root, "svc"))
	if a == nil || a.Version != "3.5.16" {
		t.Fatalf("svc: %+v", a)
	}
	found := false
	for _, p := range Parts(filepath.Join(root, "svc"), a) {
		found = found || p.Part == "H2 database"
	}
	if !found {
		t.Error("the H2 database is not a part")
	}
	if a := Detect(filepath.Join(root, "lone")); a == nil || a.Version != "" {
		t.Errorf("an empty relativePath looks up no parent: %+v", a)
	}
}

func TestDetectRefusesWhatIsNotASpringBootApp(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"pom.xml": "<project><artifactId>plain</artifactId></project>", "src/main/java/A.java": "class A {}"})
	if Detect(root) != nil {
		t.Error("a plain Maven project is a Spring app")
	}
	write(t, root, map[string]string{"pom.xml": "<project><groupId>org.springframework.boot</groupId></project>"})
	if Detect(root) != nil {
		t.Error("a Spring build with no @SpringBootApplication is a Spring app")
	}
}

func TestPartsOfTheFixture(t *testing.T) {
	a := Detect(fixture())
	got := map[string]string{}
	for _, p := range Parts(fixture(), a) {
		got[p.Part] = p.Found
	}
	for part, found := range map[string]string{
		"controllers and routes":   "6 mappings in 2 controllers",
		"JPA entities":             "1 entity",
		"Spring Data repositories": "1 repository",
		"bean validation":          "2 files validate",
	} {
		if got[part] != found {
			t.Errorf("%s: %q, want %q", part, got[part], found)
		}
	}
	if !strings.Contains(got["configuration"], "DATABASE_URL, DATABASE_USER, PORT") {
		t.Errorf("configuration: %q", got["configuration"])
	}
}

func TestCovers(t *testing.T) {
	for name, want := range map[string]bool{
		"org.springframework.boot:spring-boot-starter-web": true, "org.springframework": true, "jakarta.validation": true,
		"com.fasterxml.jackson.core:jackson-databind": true, "org.postgresql:postgresql": false, "com.google.guava:guava": false,
	} {
		if Covers(name) != want {
			t.Errorf("Covers(%q) = %v", name, !want)
		}
	}
}
