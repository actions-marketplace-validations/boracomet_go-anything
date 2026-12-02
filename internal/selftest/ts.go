package selftest

import "github.com/boracomet/go-anything/internal/core"

func init() {
	registerOriginal(spec{
		lang: core.LangTS, dir: "ts", unit: "src/unit.mjs", source: jsOriginal,
		scoreGo: "float64", scoreTS: "number", errPrefix: "RangeError: ", wrongPrefix: "TypeError: ",
		project: "package.json", projectText: `{ "name": "selftest-unit", "private": true, "type": "module" }` + "\n",
		runtime: "node", classInErrorType: true,
		toolchainMissing: func() string {
			for _, p := range []string{"node", "npm"} {
				if !onPath(p) {
					return p + " missing (TypeScript/JavaScript)"
				}
			}
			return ""
		},
	})
}

const jsOriginal = `/**
 * @param {string} text
 * @returns {string}
 */
export function shout(text) {
  if (text.length === 0) {
    throw new RangeError("text must not be empty");
  }
  return text + "!";
}

/**
 * @param {number} score
 * @returns {string}
 */
export function grade(score) {
  if (score < 0) {
    throw new RangeError("score must not be negative");
  }
  if (score >= 90) {
    return "excellent result";
  }
  if (score >= 60) {
    return "passing result";
  }
  return "failing result";
}

/**
 * @param {number} x
 * @returns {number}
 */
export function half(x) {
  return x / 2;
}
`
