Two small originals with their own test suites, for `record --from-tests`. Each parses a
duration written as text (`1h30m`, `90s`): generated strings almost never have that shape, so
`record` alone records the function failing; the test suite calls it with the inputs it accepts.
