package selftest

import (
	"os/exec"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

func init() {
	registerOriginal(spec{
		lang: core.LangPHP, dir: "php", unit: "selftest_unit.php", source: phpOriginal,
		scoreGo: "int64", scoreTS: "int", errPrefix: "InvalidArgumentException: ", wrongPrefix: "LengthException: ",
		wholeFloats: true, classInErrorType: true,
		project: "composer.json", projectText: "{\"name\": \"selftest/unit\", \"require\": {\"php\": \">=8.1\"}}\n",
		runtime: "php",
		toolchainMissing: func() string {
			if !onPath("php") {
				return "php missing (PHP)"
			}
			out, err := exec.Command("php", "-m").Output()
			if err != nil || !strings.Contains(strings.ToLower(string(out)), "ffi") {
				return "the FFI extension of php missing (PHP)"
			}
			return ""
		},
	})
}

const phpOriginal = `<?php

function shout(string $text): string
{
    if (strlen($text) === 0) {
        throw new InvalidArgumentException("text must not be empty");
    }
    return $text . "!";
}

function grade(int $score): string
{
    if ($score < 0) {
        throw new InvalidArgumentException("score must not be negative");
    }
    if ($score >= 90) {
        return "excellent result";
    }
    if ($score >= 60) {
        return "passing result";
    }
    return "failing result";
}

function half(float $x): float
{
    return $x / 2;
}
`
