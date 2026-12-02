# Security policy

Back to the [README](README.md).

## Supported versions

go-anything has no release yet. Fixes go to the default branch. Once releases exist, the latest
release is the supported one, and older releases are not.

## Reporting a vulnerability

Report it privately, not in a public issue. Use GitHub's private security advisories for
`boracomet/go-anything`:
[Report a vulnerability](https://github.com/boracomet/go-anything/security/advisories/new), on the
repository's Security tab.

Include what you found, how to reproduce it, which version and platform you used, and what an
attacker could do with it.

## What counts

go-anything runs your code on purpose. `record`, `diff` and the app commands execute the original
and the Go port to compare them, so running them on an untrusted repository is like running that
repository yourself. That alone is not a vulnerability.

These are in scope:

- Code go-anything generates (bindings, the wrapper, the shared library's glue) with memory-unsafe
  behavior that the port did not ask for.
- Reading or writing files outside the project, the port module and the system temporary folder.
- A crafted recording (`cases.jsonl`) that makes go-anything run commands it was not told to run.
- The release pipeline, once it exists: a published binary or package that does not match the tagged
  source.
- The MCP server, once it exists (M3), doing more than the tool call asked for.

## Disclosure

Once a fix is released, the advisory is published with credit to the reporter, unless they prefer
otherwise.
