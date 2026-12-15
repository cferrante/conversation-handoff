# Repository guide

Two-way customer messaging where an AI agent answers first and hands the conversation to a person, without losing or duplicating a message.

How work is done here: [CONTRIBUTING.md](CONTRIBUTING.md).

## Commands

- `make setup`: once per clone; needs mise. Installs the tools `mise.toml` pins, from
  `mise.lock` (a tool change: edit `mise.toml`, run `mise lock --platform linux-x64`,
  commit both).
- `make verify-fast`: lint and the repo's own shell tests, `TEST_JOBS` at once (default one
  per core). Run it before each commit; it must pass.
- `make verify`: `verify-fast`, the full-history secret scan, workflow lint and any check
  `repo.mk` adds to `verify`. CI runs it; run it before a pull request. Checks this repo
  adds to `verify` are listed in their own bullet below.
- This repo's own targets go in `repo.mk` (`REPO_CHECKS += <target>` adds one to
  `verify-fast`, `REPO_SHELL_FILES += <path>` lints another script); the `Makefile` holds
  only the common targets and isn't edited.

## Where things are

- `docs/roadmap.md`: milestones, every step and its status, and at most two next steps.
- `docs/steps/`: a folder per step: its spec, approved before any code, and its
  plan with checks, deviations and review outcomes.
- `docs/decisions/`: one record per decision, never renumbered.

## Invariants

<!-- Rules that must hold in this system that no hook enforces, one row each, with the test
     or review that checks it. -->

| Rule | How it is checked |
|---|---|

## Gotchas

- The Go tests need a running Postgres and a role with `CREATEDB`; each `testdb.New` call gets its
  own throwaway database from `internal/testdb`. `TEST_DATABASE_URL` sets the server
  (default: the local Unix socket, database `postgres`).
