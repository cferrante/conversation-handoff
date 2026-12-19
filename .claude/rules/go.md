---
paths:
  - "**/*.go"
---

# Go

- A test that needs Postgres gets its own database from `testdb.New` or `testdb.Migrated`;
  never share one between tests or rely on rows another test made.
- A stub written to see a test fail first returns well-formed wrong values, never zero
  values that make the test panic: a panic isn't the failure the test is for. A red run
  counts only when it fails on its assertion, and a deliberate break counts only once it
  builds (`go vet`).
- A test that waits on concurrent work has a deadline and fails at it; it never waits
  without a bound.
- Every database call takes the caller's `context.Context`; unlocking or cleanup that must
  run after the caller's context ends uses a fresh, bounded one.
- Errors are wrapped with the package's name and what was being done
  (`fmt.Errorf("sender: record reply: %w", err)`); a service logs with `log/slog`, never
  the signing secret, a message body or another system's answer, which can repeat one
  (`provider.AnswerError` keeps it out of the error's text).
- Ports, addresses and the database URL are settings read through `internal/config`;
  nothing is hard-coded in a program.
