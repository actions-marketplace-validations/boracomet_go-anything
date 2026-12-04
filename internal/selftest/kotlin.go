package selftest

import (
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
)

func init() {
	registerOriginal(spec{
		lang: core.LangKotlin, dir: "kotlin", unit: "SelftestUnit.kt", source: ktOriginal,
		scoreGo: "int64", scoreTS: "int", errPrefix: "IllegalArgumentException: ", wrongPrefix: "IllegalStateException: ",
		wholeFloats: true, classInErrorType: true,
		project: "build.gradle.kts", projectText: "plugins {\n    kotlin(\"jvm\") version \"2.0.21\"\n}\n",
		runtime: "java",
		toolchainMissing: func() string {
			switch {
			case !onPath("kotlinc"):
				return "kotlinc missing (Kotlin)"
			case !jdkRuns("java"):
				return "java missing (Kotlin)"
			}
			if why := doctor.JDKTooOld("java"); why != "" {
				return why + " (Kotlin)"
			}
			return ""
		},
	})
}

// ktOriginal is the built-in original in Kotlin: top-level functions. `half` takes and returns a
// Double, so its result is a float as Python's `x / 2` is.
const ktOriginal = `package selftest

fun shout(text: String): String {
    if (text.isEmpty()) {
        throw IllegalArgumentException("text must not be empty")
    }
    return text + "!"
}

fun grade(score: Long): String {
    if (score < 0) {
        throw IllegalArgumentException("score must not be negative")
    }
    if (score >= 90) {
        return "excellent result"
    }
    if (score >= 60) {
        return "passing result"
    }
    return "failing result"
}

fun half(x: Double): Double = x / 2
`
