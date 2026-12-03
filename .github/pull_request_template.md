## What and why

<!-- What was wrong or missing, and how this change fixes it. Link the issue: Fixes #123 -->

## Verified

<!-- What you ran and what you saw: the repro, the commands, and their output. -->

## Not verified

<!-- What you couldn't try (another OS, a runtime you don't have), and why. "Nothing" is a fine answer. -->

## Checklist

- [ ] `gofmt -l .` prints nothing, `go vet ./...` and `go test ./...` pass
- [ ] A test that fails without this change
- [ ] `docs/STATUS.md` and the docs updated if what works changed
- [ ] Changes to shared contracts (`internal/core`, `internal/jsonv`, `go.mod`) listed with the reason
- [ ] Anything I couldn't test is listed under Not verified
