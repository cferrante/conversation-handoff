# Step 002: Mac support

## Status

Approved

Once Approved, a change adds a line here: "Amended YYYY-MM-DD: what changed, and why".

## Outcome

A developer with an Apple-chip Mac can clone the repo, follow the README and get the same
result as on Linux: the checks pass and `make run` plays the sample conversation. A check on
every change that could break this keeps it true.

Why: anyone who would like to contribute should be able to start on the computer they already
have, and for many people that is a Mac. Today the setup supports only Linux: the lock file has
no Mac downloads, and the port check needs a command macOS lacks.

## Scope

| Part | What it does |
|---|---|
| `Makefile` | Uses only flags that both GNU and BSD tools have; refuses a `make` or bash too old to stop at a failing command, naming the fix |
| Pinned tools | `mise.lock` gains an Apple-chip Mac download and checksum for every tool, Go included |
| Port check in `scripts/run` | Works the same on both systems, and stops the run when it can't tell whether a port is free. Today it relies on `ss`, which macOS doesn't have; without `ss`, a port in use passes as free |
| `scripts/run_test.sh` | Uses a check that works on both, in the two places it uses `ss` |
| Hints in `scripts/run` | Each missing prerequisite names the command for the system it runs on: Homebrew's on a Mac, `apt` and `service` on Linux |
| Mac check in CI | On an Apple-chip runner with Postgres: `make setup`, `make verify` and `make run`, when code, scripts, tools or the check itself change |
| Setup instructions | `README.md` holds them: one short command block per system, then the same steps for both. `CONTRIBUTING.md` gains only the Mac's newer `make` and bash, and `AGENTS.md` only the second platform in its `mise lock` line |
| Decision template | `docs/decisions/000-template.md` gains a Context section before Decision: the situation that forces a choice, without naming the answer. `CONTRIBUTING.md` and `docs/decisions.md` call the records architecture decision records (ADRs), and `CONTRIBUTING.md` says how a decision changed in part is noted. Records 001 to 006 stay as accepted |
| Other working documents | The spec template asks what happens when something goes wrong; `CHANGELOG.md` starts, with a section for 0.1.0; the contributing guide and the pull request template say when to add to it |

## Out of scope

| Left out | Why not now |
|---|---|
| macOS versions before 26 | Each version promised needs its own Mac job to keep green |
| Macs with an Intel chip | Each platform adds lock entries and another check to keep green |
| Containers | Postgres is the only service to install, and each system has a package for it; looked at again when a second service is needed |
| Windows | The scripts need bash and a Unix socket |
| Any change to how messages are handled | This step changes how the system is set up and checked; failures and possible opt-outs are step 003 |

## Acceptance criteria

| # | Given | When | Then |
|---|---|---|---|
| 1 | Another program is listening on the API's or the fake provider's port, on Linux or a Mac | `make run` is run | It exits non-zero before starting anything, naming the port and the setting that changes it |
| 2 | The port check can't run, for example because a command it needs is missing | `make run` is run | It exits non-zero saying it couldn't check the port; it never treats the port as free |
| 3 | Postgres is not installed, not running, or has no role for this user | `make run` is run on a Mac, then on Linux | Each stops with the command that fixes it on that system; the Mac's hints never mention `apt`, `service` or the `postgres` system user |
| 4 | A clone on Linux x86-64 or an Apple-chip Mac | `make setup` is run | Every tool in `mise.toml`, Go included, installs from the lock file's download and checksum |
| 5 | A Mac whose `make` or bash is the old one macOS ships | Any `make` target is run | It stops before running anything, naming the tool that is too old and the command that fixes it |
| 6 | A fresh clone on an Apple-chip Mac with the README's prerequisites installed | `make setup`, `make verify` and `make run` are run in turn | All three exit zero, and `make run` prints the same sample conversation as on Linux |
| 7 | A pull request | It changes code, scripts, pinned tools or the Mac check itself; another changes only documents | The first starts the Mac check, the second doesn't; the Linux check runs on both |
| 8 | A change that works on Linux and breaks on a Mac, such as a flag only GNU tools have | The Mac check runs | It fails |

## When it goes wrong

| Case | What the person sees | Criterion |
|---|---|---|
| The port check can't tell whether a port is free | "Couldn't check the port", and the run stops; it is never reported as free | 2 |
| Something needed is missing, too old or not running | The run stops at once, naming the piece and the command that fixes it on that system. Nothing is retried | 1, 3, 5 |
| A change works on Linux and breaks on a Mac | A failed Mac check on the pull request | 8 |

## Constraints

| Constraint | Limit |
|---|---|
| Platforms | Linux x86-64 and Apple-chip Macs. The Mac promise covers macOS 26, the version the check runs on |
| Promise | The documents promise Mac support only in a merge whose Mac check is green |
| Effort | If the Mac check isn't green after about an hour's work on it, the work stops and the scope is decided again. Dropping Mac support, with the README saying so, is an accepted result |
| Cost | $0: GitHub's standard runners are free for public repositories ([GitHub's billing page](https://docs.github.com/en/billing/concepts/product-billing/github-actions), read 2026-12-18) |
| CI time | The Linux check took between 1 min 37 s and 2 min 4 s in its last four runs, as of 2026-12-18. The Mac check runs beside it; its time is measured in this step |
| Postgres on a Mac | The [macOS 26 runner's software list](https://github.com/actions/runner-images/blob/main/images/macos/macos-26-arm64-Readme.md) names no Postgres (read 2026-12-18), so the check installs it. Homebrew's `postgresql@18` is 18.7, and its commands aren't on the `PATH` until added ([formula](https://formulae.brew.sh/formula/postgresql@18), read 2026-12-18) |
| Postgres access | Over the local Unix socket, as on Linux, so no database password exists. The Go driver (pgx 5.13.0) uses the first of `/var/run/postgresql`, `/private/tmp` and `/tmp` that exists; that this finds Homebrew's server is confirmed by criterion 6 |
| Length of the documents | The README gains at most 10 lines for the Mac and `AGENTS.md` none. Explanations and fixes for a missing piece stay in the messages `make` and `make run` print, not in the documents |
| Runtime | Native processes only; no containers |
| Linux | Nothing a Linux user types to set up, check or run the system changes |

## Decisions

No record is needed. Which systems are supported is this step's scope, with its reason in the
Outcome. Installing Postgres natively continues what step 001 set, and Out of scope says when
containers are looked at again. How the port is checked and how the Mac check is triggered are
set in the plan's Approach.
