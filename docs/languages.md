# Languages

Back to the [README](../README.md). The status of each language is in [STATUS](STATUS.md).

| Language | Unit | Bridge | Recorded and replayed by |
| --- | --- | --- | --- |
| TypeScript/JavaScript | a file that `analyze` lists as a unit (`.ts`, `.js`) | the C shared library, loaded through koffi by a generated `index.cjs` | Node, running the original's sources; `record --node-arg` passes an extra argument to Node |
| Python | a file that `analyze` lists as a unit (`.py`) | the C shared library, loaded through ctypes by a generated `python/<name>/__init__.py` | Python, importing the original |

`analyze` detects the language from the repository. `--lang python` or `--lang ts` picks it by hand, and
`bridge` and `record` take the same flag when the detection is not what you want. TypeScript and JavaScript
share one plugin: `--lang ts` covers both `.ts` and `.js` files, and JavaScript types come from JSDoc tags.

Types come from the source: TypeScript annotations and JSDoc tags, Python hints. [Types](types.md) lists what
each becomes in the port, and which keep a function in its language.

What is tested and how: both languages have been taken through the whole loop once, on the two demos
(`demo/py-textkit` and `demo/ts-textkit`). The demos are small: each original is a few dozen lines, and no
library that someone uses in production has been ported yet. The result is that the two languages are
"tested" in the sense the README defines, not "verified". See [examples](examples.md).

Not built yet: the other nine languages (Ruby, Java, C, PHP, C#, Kotlin, PowerShell, Swift and Rust). Their
plugins, bridges and drivers do not exist, and `analyze --lang` accepts only `python` and `ts`. They are
planned for milestone M5, in the order of [PLAN.md](../PLAN.md#milestones).
