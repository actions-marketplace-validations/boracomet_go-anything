"use strict";

// lintStdin(args, text): ESLint 10.15.0's own CLI (`bin/eslint.js`) run on text given as stdin,
// for `go-anything bridge`. It returns what the CLI printed and its exit code as JSON; the
// working directory in the output is written as `[CWD]`, so the recorded calls do not depend on
// where they ran. Copied into the ESLint clone as `wrappers/eslint-stdin.js`.
//
// The CLI runs in a child process: `cli.execute` is async and prints through `console`, and a
// bridged function has to be synchronous and print nothing.

const childProcess = require("node:child_process");
const path = require("node:path");

const bin = path.join(__dirname, "..", "bin", "eslint.js");

/**
 * Runs ESLint's CLI on text as stdin.
 * @param {string[]} args The arguments after `eslint`.
 * @param {string} text The text on stdin.
 * @returns {string} JSON of `{ stdout, stderr, code }`.
 */
function lintStdin(args, text) {
	const run = childProcess.spawnSync(process.execPath, [bin, ...args], {
		input: text,
		encoding: "utf8",
		maxBuffer: Infinity,
		env: { ...process.env, FORCE_COLOR: undefined, NO_COLOR: undefined },
	});
	const cwd = process.cwd();
	const clean = s => s.split(cwd).join("[CWD]");
	return JSON.stringify({ stdout: clean(run.stdout), stderr: clean(run.stderr), code: run.status });
}

module.exports = { lintStdin };
