---
name: verify-child-processes
description: Port and verify code that spawns external commands in Go without shell injection, pipe deadlocks, misclassified exit codes or orphaned subprocesses. Use when migrating subprocess wrappers, CLI pipelines or build runners.
---

# Verify Child Processes in Go

Subprocess code looks trivial until a filename contains spaces or `;`, a child writes more than 64 KiB to stderr while the parent blocks reading stdout, or a timed-out parent leaves grandchild processes running in the background.

## When to use

- Porting Python `subprocess.run`/`Popen`, Node `child_process.spawn`/`execFile`, or shell wrappers to Go `os/exec`.
- Debugging hangs on large child output, wrong exit codes, or leaked child processes on timeout.
- Verifying that a Go port spawns no unexpected shells or extra binaries (`gate` checks spawns).

## Inspect the original

- Check how arguments are passed: argv array (no shell) vs `shell=True` (quoting/globbing/redirection).
- Check stdout/stderr handling: kept separate, merged (`2>&1`), or streamed line by line.
- Check non-zero exit handling: does the original return the numeric exit code, raise an exception with stderr attached, or treat certain non-zero codes (e.g. `grep` exit 1, `diff` exit 1) as normal?
- Check environment inheritance, working directory (`cwd`), stdin closing, and timeout kill behavior.

## Go traps and fixes

1. **Passing user arguments through `sh -c` introduces shell injection.** Always pass the executable and argument slice directly to `exec.CommandContext(ctx, bin, args...)`.
2. **Conflating non-zero exit with spawn failure.** `cmd.Run()` returns `*exec.ExitError` when the child ran and exited non-zero; inspect it with `errors.As` instead of treating every error as "command not found".
3. **Leaving stdin/stdout/stderr pipes dangling or missing `WaitDelay`.** Assign explicit `bytes.Buffer`s (or concurrent readers) for stdout and stderr, and set `cmd.WaitDelay` so grandchildren holding pipes cannot hang `Wait()` forever after context cancellation.

```go
type ExecOutcome struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

func runSubprocess(ctx context.Context, bin string, args ...string) (ExecOutcome, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = 2 * time.Second
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	res := ExecOutcome{Stdout: outBuf.String(), Stderr: errBuf.String()}
	if err == nil {
		return res, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
		return res, nil
	}
	return res, err
}
```

## Prove it with go-anything

Record CLI runs with adversarial arguments (spaces, quotes, semicolons, non-zero exit codes) and enforce replay timeouts:

```sh
go-anything app record --inputs proc-cases.jsonl . -- python3 runner.py
go-anything app replay --timeout 10 . --build ./go/app/app
go-anything gate ./go/runner-go
go-anything selftest --lang python
```

## Checklist

- [ ] External commands use `exec.CommandContext(ctx, bin, args...)` without `sh -c` unless the original runs a shell script.
- [ ] Arguments containing spaces, `$VAR`, quotes, and `;` are passed verbatim without shell interpretation.
- [ ] Stdout and stderr are captured separately without pipe deadlocks.
- [ ] `*exec.ExitError` returns the child's exact exit code rather than masking it as a spawn failure.
- [ ] Context timeouts terminate the child and bound `Wait()` via `WaitDelay`.

## Does not cover

- CLI flag parsing and top-level binary exit codes: see [port-cli](../port-cli/SKILL.md).
- Goroutine cancellation and shared state races: see [verify-concurrency](../verify-concurrency/SKILL.md).
