# Step 002: Mac support, plan

Milestone: M2 · Step: 002 · Status: Done

Spec: [spec.md](spec.md). Each Work row is one logical change, cited by its ID in commits,
deviations and review findings; every acceptance criterion has a row and a test. A status of
✅ counts as Done. Rows run in the order the work is done; a row added mid-step goes where it is
done, and numbers never change.

## Approach

How the step is built, part by part, before any row.

| Part | How |
|---|---|
| `Makefile` | The flags only GNU tools have are replaced by ones both have. Two checks at the top stop every target when `make` lacks a feature added in 3.82, or bash is older than 5, and print the Homebrew command |
| Pinned tools | `mise lock --platform linux-x64,macos-arm64`; the tool versions don't change |
| Port check | `scripts/port-state <port>`, used by `scripts/run` and its test. It connects to the port on 127.0.0.1, where the services listen, through bash's own `/dev/tcp`, so it needs no command that one system lacks. Connected: prints `in use`. "Connection refused": prints `free`. Anything else, or a number outside 1 to 65535: exits 2 with the reason |
| Hints | `scripts/run` picks its commands once, from `uname`. The tests put a stand-in `uname` first on the `PATH`, so both systems' hints are tested on either system |
| Mac check | Its own workflow, `.github/workflows/mac.yml`, on the `macos-26` runner, beside the Linux one, which isn't changed. It skips a change that touches only Markdown files, `docs/` or `LICENSE`; a new kind of file starts it by default. It runs the README's own Mac commands, then `make setup`, `make verify` and `make run` |
| Trying the Mac check | First in a private copy of this repository, where a failing run or a change broken on purpose leaves nothing behind once the copy is deleted. This repository gets the workflow only when it is green there. Each Mac run stops after 15 minutes, and six runs are the limit before the scope is decided again |
| Documents | The README has one block per system under "Once per machine"; everything after is shared |

## Known pitfalls, handled up front

| Pitfall | Handled in |
|---|---|
| Bash wraps a port above 65535 to another number, so 99999 reads as refused, and so as free | 002.2: the number is checked before connecting; a test uses 99999 |
| The words for a refused connection change with the system's language | 002.2: the check runs with `LC_ALL=C` |
| A test that hides Postgres by emptying the `PATH` hides other commands too, and fails for the wrong reason | 002.3: the tests build a folder holding every command the script needs except the one under test |
| Homebrew's `postgresql@18` isn't on the `PATH`, so an installed Postgres looks missing | 002.3: the Mac hint gives the `PATH` line with the install command; 002.5: so does the README |
| Homebrew makes the Mac account that installed Postgres its administrator; there is no `postgres` user | 002.3: the Mac hint for a missing role uses `createuser` from that account |
| The Mac runner has the old `make` and bash first on its `PATH`, so the check could test the wrong ones, or never see them refused | 002.4: a first step runs `make` with each old one and expects the refusal; only then are the new ones put first |
| A path filter looks at a pull request's whole diff, so a documents-only commit in this step's pull request still starts the Mac check | 002.4: criterion 7 is shown in the private copy, on a separate pull request into this step's branch |
| Mac runs in a private repository aren't free: $0.062 a minute, taken from the account's monthly allowance ([GitHub's rates](https://docs.github.com/en/billing/reference/actions-runner-pricing), read 2026-12-18) | 002.4: the 15-minute and six-run limits keep the Mac runs to $5.58 at most |
| A skipped workflow never reports, which would block a merge if it were a required check | 002.4: the Mac check isn't marked required; a red one still stops the merge by the rule in `CONTRIBUTING.md` |
| `CONTRIBUTING.md` mentions Macs from 002.1 on, before a Mac has run anything | Nothing merges until 002.4 is green. If Mac support is dropped, 002.5 takes the Mac text out and the README says so |

## Work

| ID | Work | Test that must fail first | Done when | Status |
|---|---|---|---|---|
| 002.1 | The shared working files: `Makefile`; `CONTRIBUTING.md`; the pull request, decision and spec templates; `CHANGELOG.md` with a 0.1.0 section; the ADR sentence in `docs/decisions.md`; `mise.toml` and `mise.lock` for both systems, Go kept; the `mise lock` line in `AGENTS.md` | With a stand-in bash that reports version 3 first on the `PATH`, `make lint` runs instead of refusing | That `make lint` is refused with the fix named; every tool in `mise.lock` has both platforms (criterion 4, files); `make setup` and `make verify` pass on Linux | ✅ |
| 002.2 | `scripts/port-state`, used in `scripts/run` and in both places in `scripts/run_test.sh` | A listening port reads as in use, a closed one as free, and 99999 and `abc` as "couldn't check"; `make run` with a port in use, and with one that can't be checked, starts nothing | Criteria 1 and 2 pass on Linux, and no script uses `ss` | ✅ |
| 002.3 | Hints for the system `make run` is on | With a stand-in `uname`, Postgres not installed, not running, and with no role for the account running it: the Mac's hints name Homebrew's commands and never `apt`, `service` or the `postgres` user; Linux's are as today | Criterion 3 passes for both systems | ✅ |
| 002.4 | The Mac check, `.github/workflows/mac.yml` | In the private copy: the old `make` and bash are refused on the runner; a pull request with only a document change doesn't start it, then a GNU-only flag pushed to the same one makes it fail | Criteria 4 to 8 pass in the private copy, with 1 to 3 repeated on the Mac by `make verify`; then the check is green on this step's own pull request; the Mac job's time is recorded; about an hour's work at most, or the scope is decided again | ✅ |
| 002.5 | The README's setup for both systems, and the Mac line in `CHANGELOG.md` under Unreleased | None: documents only. Each Mac command is compared with the ones `mac.yml` ran | The README gains at most 10 lines for the Mac and `AGENTS.md` none; the Linux commands are unchanged | ✅ |
| 002.6 | Close the step: review in a fresh context, findings recorded, README status and roadmap updated | None: documents only | Every finding has an outcome; `make verify` and the Mac check pass | ✅ |

## Evidence

What each row's checks showed, one check per line: results and pointers only. Checks are
named Failed first, Passed first time, Passes, Break: *what was broken*, and Measured. How a
problem was found goes in the commit body, not here.

| ID | Check | Result |
|---|---|---|
| 002.1 | Failed first | With a stand-in bash reporting version 3, `make lint` ran and exited 0; `mise.lock` had no Mac entry |
| 002.1 | Passes | The same `make lint` exits 2: "bash 5 or newer is needed; on a Mac: brew install bash, then export PATH=…" |
| 002.1 | Passes | A `make` reporting no features, as a stand-in for the old one, exits 2: "this make is too old to stop at a failing command". The real old `make` is 002.4's first step |
| 002.1 | Passes | All five tools in `mise.lock` have a checksum for both platforms; no Linux entry changed |
| 002.1 | Passes | `make setup` and `make verify` on Linux: "verify: all checks passed" |
| 002.1 | Break: an unquoted variable in a script | The rewritten `make lint` exits 2, naming SC2086 |
| 002.1 | Break: a shell test that fails | The rewritten `make test-shell` exits 2 with "FAIL scripts/zz_test.sh" |
| 002.2 | Failed first | Against a stand-in that always answered `free`: "a listening port: port '59813' gave \"free\"", and the same for 99999, 65536, 0, -1, `abc`, an empty value and two numbers |
| 002.2 | Failed first | `make run` with port 99999: "it went on to build or start services" |
| 002.2 | Measured | Before the change, with no `ss` on the `PATH`, a port in use passed as free |
| 002.2 | Passed first time | `make run` with a port in use: `ss` was there to see it. Its break is below |
| 002.2 | Passes | `scripts/port-state_test.sh` and `scripts/run_test.sh`; no script uses `ss` |
| 002.2 | Break: any failed connection reads as free | "a check that can't connect: port '53365' gave \"free\"" |
| 002.2 | Break: no upper limit on the number | "not a port: port '99999' gave \"free\"" |
| 002.2 | Break: always in use | "the same port, closed: port '37059' gave \"in use\"" |
| 002.2 | Break: `scripts/run` ignores a port in use | "port in use: it went on to build or start services" |
| 002.2 | Break: `scripts/run` takes a failed check as free | "port not checked: it went on to build or start services" |
| 002.2 | Break: services not stopped at the end | "full run: port 21864 isn't free after the run" |
| 002.3 | Failed first | With `uname` answering Darwin, all four cases gave Linux's commands: "not running, on Darwin: gives a Linux command (service postgresql)" |
| 002.3 | Passed first time | Linux's hints, which this row doesn't change. Their break is below |
| 002.3 | Passes | `scripts/run_hints_test.sh`: not installed, not running, no role, and a role that can't create databases, for each system |
| 002.3 | Break: always Linux's hints | Every Mac case fails, as before the change |
| 002.3 | Break: always the Mac's hints | "not running, on Linux: gives a Mac command" |
| 002.3 | Break: the Mac's start command swapped for Linux's | "not running, on Darwin: lacks: brew services start postgresql@18" |
| 002.4 | Passed first time | In the private copy, the Mac check: `make setup`, `make verify` and `make run` on macOS 26 with an Apple chip and PostgreSQL 18.7. Its break is below |
| 002.4 | Passes | The runner's own old tools are refused: "this make is too old to stop at a failing command", then "bash 5 or newer is needed" |
| 002.4 | Passes | `make run` on the Mac ends as on Linux: "The provider sent 1 message in all, and nothing after \"agent\"." |
| 002.4 | Passes | A pull request changing only `README.md` and `docs/roadmap.md`: the Linux check ran, the Mac check didn't start |
| 002.4 | Break: `stat -c`, which only GNU tools have, in `scripts/run` | The Mac check failed at `make verify`, "full run: exited non-zero"; the Linux check passed on the same commit |
| 002.4 | Measured | 2026-12-18, in the private copy: three of the six Mac runs used, two that passed, in 59 s and 57 s, and the one broken on purpose. The Linux job took 1 min 32 s beside the first |
| 002.4 | Passes | On this step's own pull request, 2026-12-18: the Mac check in 1 min 55 s, after about 5 minutes waiting for a runner, and the Linux check in 1 min 3 s |
| 002.5 | Passes | The README's two `brew` commands, and its `PATH` folders in their order, are the ones `mac.yml` ran |
| 002.5 | Measured | The README gains 9 lines for the Mac and `AGENTS.md` none; the two Linux commands are unchanged |
| 002.6 | Failed first | Finding 1: "a stuck listener: still waiting after 8 seconds" |
| 002.6 | Failed first | Finding 4: "same port twice: it went on to build or start services" |
| 002.6 | Failed first | Findings 2 and 3: "a script lint can't read: make lint should fail"; "a folder test-shell can't search: make test-shell should fail" |
| 002.6 | Break: each refusal of an old tool deleted from the `Makefile` | Finding 6: "an old make: make .FEATURES= lint should fail"; "an old bash: make lint should fail" |
| 002.6 | Break: the Mac's hint for a missing tool swapped for `apt` | "no jq on Darwin: make setup should fail with \"jq is missing; install it: brew install jq\"" |
| 002.6 | Passes | The fixes for findings 1, 2, 3, 4 and 6 together, in the private copy: the Mac and the Linux checks |

## Deviations

| # | Deviation | Why |
|---|---|---|

## Review findings

Each finding is reproduced first. Outcomes read "Fixed in `commit`: …", "Skipped: why" or
"No change needed: why".

| # | Finding | Outcome |
|---|---|---|
| 1 | The port check has no time limit: when a program is stuck with a full queue, `make run` hangs | Fixed in `b48b087`: it gives up after three seconds and says it couldn't check |
| 2 | `make lint` passes when it can't read a script | Fixed in `771352f`: it fails and names the script |
| 3 | `make test-shell` passes when it can't search a folder | Fixed in `771352f`: a failed search stops it |
| 4 | One port given to both services passes the check, then fails with a 404 from the wrong one | Fixed in `ab920d0`: it stops before building and names both settings |
| 5 | No document outside this step says the Mac check exists, what skips it, or that a red one stops a merge | Fixed in the commit that adds this table: the README says so under "Check everything" |
| 6 | The refusals of an old `make` and bash are tested only by the Mac check, and the Mac's hint for a missing tool nowhere | Fixed in `771352f`: `scripts/makefile_test.sh` tests them in `make verify` on either system |
| 7 | The evidence for criteria 7 and 8 gives no date and no count of runs | Fixed in the commit that adds this table: both are in 002.4's Measured line |
