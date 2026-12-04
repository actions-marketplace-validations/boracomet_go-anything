package selftest

import (
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
)

func init() {
	registerOriginal(spec{
		lang: core.LangJava, dir: "java", unit: "src/main/java/selftest/Unit.java", source: javaOriginal,
		scoreGo: "int64", scoreTS: "int", errPrefix: "IllegalArgumentException: ", wrongPrefix: "IllegalStateException: ",
		wholeFloats: true, classInErrorType: true,
		project:     "pom.xml",
		projectText: "<project xmlns=\"http://maven.apache.org/POM/4.0.0\">\n  <modelVersion>4.0.0</modelVersion>\n  <groupId>selftest</groupId>\n  <artifactId>unit</artifactId>\n  <version>0.1.0</version>\n</project>\n",
		runtime:     "java",
		toolchainMissing: func() string {
			// rust-anything's selftest names `javac` as Java's tool.
			if !jdkRuns("javac") || !jdkRuns("java") {
				return "javac missing (Java)"
			}
			if why := doctor.JDKTooOld("javac", "java"); why != "" {
				return why + " (Java)"
			}
			return ""
		},
	})
}

// javaOriginal is the built-in original in Java: rust-anything has none for Java (its selftest
// runs TS/JS and Python); this is the same three functions as the others.
const javaOriginal = `package selftest;

public final class Unit {
    private Unit() {}

    public static String shout(String text) {
        if (text.isEmpty()) {
            throw new IllegalArgumentException("text must not be empty");
        }
        return text + "!";
    }

    public static String grade(int score) {
        if (score < 0) {
            throw new IllegalArgumentException("score must not be negative");
        }
        if (score >= 90) {
            return "excellent result";
        }
        if (score >= 60) {
            return "passing result";
        }
        return "failing result";
    }

    public static double half(double x) {
        return x / 2;
    }
}
`
