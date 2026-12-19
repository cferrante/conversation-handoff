# Step 003: Failures reach a person, plan

Milestone: M2 · Step: 003 · Status: Done

Spec: [spec.md](spec.md). Each Work row is one logical change, cited by its ID in commits,
deviations and review findings; every acceptance criterion has a row and a test. A status of
✅ counts as Done. Rows run in the order the work is done; a row added mid-step goes where it is
done, and numbers never change.

## Approach

How the step is built, part by part, before any row.

| Part | How |
|---|---|
| Saving a handoff | One function in a new package, `internal/handoff`, used by the webhook, the message handler and the failure path. One SQL statement inserts the row unless the message has one, and moves the conversation from `ai` to `waiting`, so it needs no transaction or lock of its own |
| Possible opt-outs | `intent.Classify` gains a result between opt-out and handoff. The webhook acts on it when it saves; the handler does too, for messages saved before the upgrade |
| Failure count | `jobs` gains `failures` and `held_until`. `Release` and the new `Fail` end the lease and set `held_until`, so a lease still there when a job is claimed is one that ran out |
| Failure limit | The worker takes the conversation's lock, then checks the limit: below five it handles the job; at five it only hands it off. The waits are one list beside the lease, and the limit follows from its length: one try, then one more after each wait |
| Ordinary stop | When the worker's context has ended, an interrupted job is released at once, with a fresh context that has a time limit |
| Provider's answer | The provider's error prints only the status code. Its answer is in a separate field that only the failure path reads, so logging an error can't leak it |
| `make waiting` | A small Go program, `cmd/waiting`, with the same `DATABASE_URL` setting as the rest; it only reads |
| Data model | `docs/data-model.md` shows what the migrations create, starting with today's eight tables; each migration here changes it in the same commit |

## Known pitfalls, handled up front

| Pitfall | Handled in |
|---|---|
| Two test files use a uuid as the customer's number and would fail the format check for the wrong reason | 003.2: they get phone numbers in the same commit |
| A zero byte in the provider's message id or the brand's number also gives `503` every time; replacing it could make two ids the same | 003.3: refused with `400`, like a missing one |
| The webhook and a worker change one conversation at the same moment and block each other | 003.5: a test runs both at once |
| A job held back by the old version looks like a lease that ran out after the upgrade | 003.6: it costs that job one failure of five, once; accepted |
| The error can't be saved because of its own bytes, so the handoff fails forever | 003.8: cleaned before saving; a test uses a zero byte and invalid UTF-8 |
| Tests that wait out the real waits take minutes | 003.8: the list of waits is a field of the worker, set to milliseconds in tests; one test checks the real values and that they give five tries |
| The fifth failure is reported after a reply was confirmed | 003.8: the failure path looks for a confirmed reply first |
| A customer's text holds control characters that change the terminal | 003.9: printed escaped |
| `make waiting` runs on a database the new version hasn't upgraded | 003.9: it stops and says to run `make run`, or start the API, first |

## Work

| ID | Work | Test that must fail first | Done when | Status |
|---|---|---|---|---|
| 003.1 | `docs/data-model.md` with today's eight tables, linked from `docs/decisions.md` and `AGENTS.md`; the migrations rule says it changes with each migration | None: documents only. Its tables and columns are compared with a migrated database | Every table and column matches, `schema_migrations` aside | ✅ |
| 003.2 | Customer numbers in E.164 format: the webhook's check, and a migration for the database's | `(555) 0100` is saved today; the database accepts it too | Criterion 15; criterion 17 for a bad number | ✅ |
| 003.3 | A zero byte in a message no longer stops it being saved | A message with one gets `503` | Criterion 16; in an id or the brand's number it gets `400` | ✅ |
| 003.4 | The `handoffs` table and `internal/handoff`; a handoff word saves its row; a message with a row is left alone | `agent` leaves no row; its job run again after a hand-back moves the conversation to `waiting` again | Criteria 4 and 6, and 5 for `asked` | ✅ |
| 003.5 | Possible opt-outs held when saved | `please stop texting me` gets an AI reply, and so does the question queued ahead of it | Criteria 1, 2 and 3, and 5 for `possible_opt_out` | ✅ |
| 003.6 | The queue counts failures: `Fail`, `held_until`, and leases that ran out; new cases in the contract suite | A lease that ran out leaves the count at zero; a job handed back keeps it at zero | The contract suite passes with the new cases; criterion 11 for the hand-backs | ✅ |
| 003.7 | The provider's answer kept out of the logs | A failed send logs the customer's text | Criterion 14 for the logs | ✅ |
| 003.8 | The failure limit in the worker: the waits, the handoff, the check at claim, the ordinary stop | A message that always fails is still tried after the fifth time, and the next message never runs | Criteria 7 to 13, 14 for the saved error, and 5 for `failed` | ✅ |
| 003.9 | `make waiting` | The list leaves out a conversation with no row, and prints a control character as it is | Criterion 18, and 17 for a database with rows | ✅ |
| 003.10 | The sample's second customer, the README's sample output and `make waiting` in it | `make run` shows no held message | Criterion 19 | ✅ |
| 003.12 | Hold `optout` and `stopall`, written as one word, as possible opt-outs | The AI answers `OPTOUT` | Criterion 2 | ✅ |
| 003.11 | Close the step and M2: review in a fresh context, findings recorded, the README's Status and roadmap updated, `CHANGELOG.md` section 0.2.0 | None: documents only | Every finding has an outcome; `make verify` and the Mac check pass | ✅ |

## Evidence

What each row's checks showed, one check per line: results and pointers only. Checks are
named Failed first, Passed first time, Passes, Break: *what was broken*, and Measured. How a
problem was found goes in the commit body, not here.

| ID | Check | Result |
|---|---|---|
| 003.1 | Passes | Compared with a database built from the three migrations: all 51 columns of the 8 tables match, name and type |
| 003.2 | Failed first | The webhook answered `200` to all eight badly formed numbers and saved them; the database took all seven it was given; the upgrade went through with one stored |
| 003.2 | Passes | The same tests with the check in both places; a brand with the short code `55501` still receives |
| 003.2 | Passes | The queue's and the worker's tests, with phone numbers in place of uuids |
| 003.2 | Break: the webhook's check removed | `from "(555) 0100": 503 "message not saved; retry"`: the database still refuses it, but the provider would retry |
| 003.2 | Break: the database's check without its end anchor | `customer number "+1234567890123456": got <nil>`, and the same for a number ending in a newline |
| 003.3 | Failed first | A zero byte in the message, in the provider's id and in the brand's number each gave `503` |
| 003.3 | Passes | The message is saved as `a�b` with its job; the other two get `400`; `make verify-fast` |
| 003.3 | Break: the byte dropped instead of replaced | `saved "ab", want "a�b"` |
| 003.3 | Break: the provider's id not checked | `status = 503, want 400` |
| 003.4 | Failed first | With the table there and the handler unchanged: `a request for a person has the reason ""; want asked`; with the table refusing writes, `agent` still moved the conversation; its job run again took the conversation from the AI a second time |
| 003.4 | Passes | `internal/conversation`, `internal/handoff` and `internal/schema`; the data model page matches all 59 columns of 9 tables |
| 003.4 | Passed first time | Two tests added because the breaks below got past the first ones: a failed question left alone, and one message saved twice |
| 003.4 | Break: the handler's check for a row removed | `AI calls 1, replies 1 for a message a person has; want 0` |
| 003.4 | Break: the state moved even when the row was already there | `saved again: state "waiting", version 4` |
| 003.4 | Break: the state moved from any state | `state "waiting" version 3 after two requests; want waiting, 2` |
| 003.5 | Failed first | "please stop texting me" was an ordinary message: no reason, state `ai`, and the AI answered both it and the question queued ahead of it; with both kinds of word it was a request for a person |
| 003.5 | Passes | `make verify-fast`; the webhook and two workers saving 80 handoffs in 4 conversations at once, ten times over with the race detector |
| 003.5 | Break: held only by the worker | `"please stop texting me" has the reason "" when the webhook answered; want possible_opt_out` |
| 003.5 | Break: handoff words checked before opt-out words | `Classify("stop this and get me an agent") = Handoff, want PossibleOptOut` |
| 003.6 | Failed first | Against a stub that hands the job back uncounted: `the claimed job has 0 failures; want 1: the first lease ran out`; a failed job came back at once instead of after its delay |
| 003.6 | Passed first time | Nine claims with eight hand-backs leave no failures, since the stub counted nothing. Its break is the first below |
| 003.6 | Passes | The contract suite and the worker's tests, three times over with the race detector; `make verify-fast`; the data model page matches all 61 columns of 9 tables |
| 003.6 | Break: a hold stored as a lease, as before | `the claimed job has 1 failures; want 0: it was only handed back` |
| 003.6 | Break: a lease that ran out not counted | `the claimed job has 0 failures; want 1: the first lease ran out` |
| 003.6 | Break: `Fail` not counting | `the claimed job has 0 failures; want 1: it failed once` |
| 003.7 | Failed first | `the log holds the provider's answer`, with the customer's text in it |
| 003.7 | Passes | The log line says `answered 502 Bad Gateway` and nothing of the answer, which the error still carries for the handoff |
| 003.7 | Break: the answer put back in the error's text | Both the provider's test and the log's fail: `want the status and not the provider's reason` |
| 003.8 | Failed first | Against empty functions: `tried 1 times and given up 0 times; want 5 and 1`; after one stop the job stayed leased; `0 failed handoffs, state "ai"; want 1, waiting`, for the provider and for the AI |
| 003.8 | Passes | Every test with the race detector, the worker's five times over. The waits are milliseconds in the tests, and one test holds the real values; a full run with the real waits was not timed |
| 003.8 | Passed first time | A job claimed by a worker that can't get a database connection is handed back with no failure. Its break is the last below |
| 003.8 | Break: the limit not checked at the claim | `handled 1 times, given up 1 times, 0 pending; want 0, 1, 0` |
| 003.8 | Break: a stop counted as a failure | `after 6 stops: started 4 times, given up 0 times, 4 failures; want 6, 0, 0` |
| 003.8 | Break: the job's end not saved once the worker is stopping | `after 6 stops: started 1 times`: the job stays leased |
| 003.8 | Break: a confirmed reply not looked for | `1 handoffs, state "waiting"; want 0, ai` |
| 003.8 | Break: a zero byte left in the error | `invalid byte sequence for encoding "UTF8": 0x00`: the handoff can never be saved |
| 003.8 | Break: no wait before a failed handoff is tried again | `gave up three times in 73.360815ms; want the longest wait before each` |
| 003.8 | Break: always the first wait | `try 3 came 21.451289ms after the one before; want at least 40ms` |
| 003.8 | Break: the job done though its handoff failed | `handled 5 times, given up 1 times, 0 pending; want 5, 3, 1` |
| 003.8 | Break: a job left leased when it couldn't be tried | `worked false, error <nil>; want a claimed job and an error` |
| 003.9 | Failed first | Against an empty list: nothing printed for any case, and no error for a database that is missing or not upgraded |
| 003.9 | Passes | The list, word for word, for every reason, a conversation from before reasons were kept, and one back with the AI; both databases that aren't ready name `make run` |
| 003.9 | Passed first time | A database from 0.1.0 keeps every row of its eight tables when upgraded, and its old job has no failures. Its break is the last below |
| 003.9 | Break: conversations with no reason left out | The list lacks the one that was waiting before |
| 003.9 | Break: text printed without escaping | `control characters printed as they are` |
| 003.9 | Break: the one with no time not first | The list comes out in another order |
| 003.9 | Break: confirmed and unconfirmed replies swapped | `the list doesn't say the reply may have arrived` |
| 003.9 | Break: the upgrade changes old rows | `conversations changed`, and `the old job has 7 failures` |
| 003.10 | Failed first | `scripts/run_test.sh`: no held message in the sample, and `make waiting` lacked `2 conversations wait for a person` |
| 003.10 | Passes | The same test; the sample checks the state and the reason itself, and that the second customer is sent nothing. The README's output is from one run, with its numbers changed |
| 003.10 | Break: possible opt-outs not recognised | `after "please stop texting me" the conversation is "ai" with the reason "none"`: `make run` exits non-zero |
| 003.12 | Failed first | `Classify("OPTOUT") = None, want PossibleOptOut`; the webhook saved `OPTOUT` with no reason |
| 003.12 | Passes | Both words, in any case, alone or in a sentence, and before a handoff word; `optouts` is still an ordinary message |
| 003.12 | Break: both added to the seven words | `Classify("OPTOUT") = OptOut`, and the webhook's test finds 1 opt-out recorded |
| 003.11 | Passes | Eight review findings, each with an outcome; `make verify` on Linux with PostgreSQL 18 |

## Deviations

| # | Deviation | Why |
|---|---|---|
| 1 | 003.4: a handoff is saved by one SQL statement, without first locking the conversation | The lock was planned to save the row and the state change together, and to keep the webhook and a worker from blocking each other. One statement is already saved whole or not at all. While a worker waits for the conversation it holds nothing the webhook needs, so neither can block the other for good; 003.5 tests both at once |
| 2 | The test of the webhook and a worker at once is in 003.5, not 003.4 | The webhook saves its first handoff in 003.5, so before that there is nothing to run at once |
| 3 | `conversations` gains `waiting_since` (migration 0007), which the approach didn't have | The review found that the list took the first saved reason as the start of the wait, so a customer waiting since before this step lost their place by writing again |

## Review findings

Each finding is reproduced first. Outcomes read "Fixed in `commit`: …", "Skipped: why" or
"No change needed: why".

| # | Finding | Outcome |
|---|---|---|
| 1 | `make waiting` takes the first saved reason as the start of the wait. A customer waiting since before reasons were kept loses their place, and the note that their start is unknown, by writing again | Fixed in `8bc6fb5`: the start is saved with the move to `waiting`, and shown as unknown where it is |
| 2 | Go's own errors quote what the provider sent, such as a `Location` it can't parse, so the provider's answer can still reach the log | Fixed in `b952a49`: the log says only what kind of failure it was; the whole error goes to the handoff |
| 3 | A redirect from the provider is followed as a GET, and a 200 from that page is recorded as a confirmed send: the customer gets nothing and no one is told. It was there before this step | Fixed in `b952a49`: a redirect isn't followed and counts as a failed try |
| 4 | A stop can cancel a claim that the database has already saved. The job stays leased, and its lease running out counts as a failure, which criterion 11 rules out | Fixed in `6d0fa95`: the claim outlives the stop, then the job is handed back |
| 5 | Only 512 bytes of the provider's answer are read, so one in a script that takes more than a byte a character is cut short of the 500 characters criterion 14 asks for | Fixed in `b952a49`: 4,096 bytes are read |
| 6 | Two behaviours of the worker can be removed without a test failing: handing back a job whose conversation is locked without counting a failure, and handing it back at once on a stop | Fixed in `e7e06b9`: a test for each; with the behaviour removed, it fails |
| 7 | Row 003.8 claims criterion 5 for `failed`, and no test saves a failure for a conversation that already waits | Fixed in `e7e06b9`: a test; the code was right |
| 8 | `CHANGELOG.md` has nothing for this step | Fixed in the commit that adds this table |
