package selftest

import "github.com/boracomet/go-anything/internal/core"

func init() {
	registerOriginal(spec{
		lang: core.LangPython, dir: "python", unit: "selftest_unit.py", source: pyOriginal,
		scoreGo: "int64", scoreTS: "int", errPrefix: "ValueError: ", wrongPrefix: "KeyError: ", wholeFloats: true,
		project: "pyproject.toml", projectText: "[project]\nname = \"selftest-unit\"\nversion = \"0.1.0\"\n",
		runtime: "python3",
		toolchainMissing: func() string {
			if !onPath("python3") && !onPath("python") {
				return "python3 missing (Python)"
			}
			return ""
		},
	})
}

// grade refuses what the port's int64 cannot take, as the port's wrapper does: `record` tries it.
const pyOriginal = `def shout(text: str) -> str:
    if len(text) == 0:
        raise ValueError("text must not be empty")
    return text + "!"


def grade(score: int) -> str:
    if not -(2**63) <= score < 2**63:
        raise OverflowError("score must fit in 64 bits")
    if score < 0:
        raise ValueError("score must not be negative")
    if score >= 90:
        return "excellent result"
    if score >= 60:
        return "passing result"
    return "failing result"


def half(x: float) -> float:
    return x / 2
`
