"use strict";

// lintStdin(args, text): ESLint 10.15.0's own CLI (`lib/cli.js` execute) run in process on text
// given as stdin, for `go-anything bridge`. It returns what the CLI printed and its exit code as
// JSON; the working directory in the output is written as `[CWD]`, so the recorded calls do not
// depend on where they ran. Copied into the ESLint clone as `wrappers/eslint-stdin.js`.

const util = require("node:util");
const cli = require("../lib/cli");

/**
 * Runs ESLint's CLI on text as stdin.
 * @param {string[]} args The arguments after `eslint`.
 * @param {string} text The text on stdin.
 * @returns {Promise<string>} JSON of `{ stdout, stderr, code }`.
 */
async function lintStdin(args, text) {
	const stdout = [];
	const stderr = [];
	const saved = { log: console.log, info: console.info, error: console.error, warn: console.warn };
	console.log = (...a) => stdout.push(`${util.format(...a)}\n`);
	console.info = console.log;
	console.error = (...a) => stderr.push(`${util.format(...a)}\n`);
	console.warn = console.error;
	let code;
	try {
		code = await cli.execute(["node", "eslint", ...args], text);
	} finally {
		Object.assign(console, saved);
	}
	const cwd = process.cwd();
	const clean = s => s.split(cwd).join("[CWD]");
	return JSON.stringify({ stdout: clean(stdout.join("")), stderr: clean(stderr.join("")), code });
}

module.exports = { lintStdin };
