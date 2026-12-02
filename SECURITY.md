# Security policy

Back to the [README](README.md).

## Supported versions

go-anything has no release yet: there is no tagged version, and `go install ...@latest` resolves to the newest
commit of the default branch. Fixes go to the default branch. Once releases exist, the latest release is the
supported one, and older releases are not.

## Reporting a vulnerability

Report it privately, not in a public issue. Use GitHub's private security advisories for
`boracomet/go-anything`:
[Report a vulnerability](https://github.com/boracomet/go-anything/security/advisories/new), on the
repository's Security tab.

Include what you found, how to reproduce it, which version and platform you used, and what an
attacker could do with it.

## What counts

go-anything runs your code on purpose. `record`, `diff`, `bench`, `fuzz` and `selftest` execute the
original and the Go port to compare them, and `profile` runs your workload, so running them on an
untrusted repository is like running that repository yourself. That alone is not a vulnerability.

These are in scope:

- Code go-anything generates (the cgo side, the wrappers, the shared library's glue) with memory-unsafe
  behavior that the port did not ask for.
- Reading or writing files outside the project, the port module and the system temporary folder.
- A crafted recording (`cases.jsonl`) or a crafted `go-anything.json` that makes go-anything run commands
  it was not told to run.
- `record --sandbox`, which is meant to run the original with no network, its repository read-only and a
  CPU limit, if the original can get out of any of those.
- The `setup` command writing settings for your coding agents: a change to a file it does not own, or a
  backup it fails to make.
- The `mcp` server doing more than the tool call asked for.
- The release pipeline, once it exists: a published binary or package that does not match the tagged
  source.

## Disclosure

Once a fix is released, the advisory is published with credit to the reporter, unless they prefer
otherwise.
