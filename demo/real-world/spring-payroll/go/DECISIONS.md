# Decisions

## ADR-001: Waive 1 obligation
Status: accepted (2026-12-06)
Context: no recorded case exercises 1 obligation: `export:src/main/java/payroll/PayrollApplication.java#main`
Decision: waived, because the Spring Boot entry point: the Go binary's main replaces it, and every route it serves is recorded
Consequences: `app lift` no longer stops on them, and nothing proves the lifted program reproduces them; delete the entry from the decisions file to make them block again

## ADR-002: Attest 6 families: export, command, flag, route, env, error-path
Status: accepted (2026-12-06)
Context: the ledger cannot prove these families complete (`export`: partial, 1 listed, 0 not listed; `command`: unknown, 0 listed, 0 not listed; `flag`: unknown, 0 listed, 0 not listed; `route`: enumerated, 5 listed, 0 not listed; `env`: none-found, 0 listed, 0 not listed; `error-path`: unknown, 0 listed, 0 not listed)
Decision: attested by a person, because read by hand: one @RestController with five mappings and an advice, no command line, flags or environment beyond Spring's own; the error paths (400, 404, 405, 415, 500) are recorded cases
Consequences: `app lift` accepts the family as it is listed today; the attestation stops holding as soon as the ledger of the family changes, and a new one is then needed
