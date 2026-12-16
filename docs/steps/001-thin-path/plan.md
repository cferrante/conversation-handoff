# Step 001: thin path, plan

Milestone: M1 · Step: 001 · Status: Done

Spec: [spec.md](spec.md). Each Work row is one logical change, cited by its ID in commits,
deviations and review findings; every acceptance criterion has a row and a test. A status of
✅ counts as Done. Rows run in the order the work is done; a row added mid-step goes where it is
done, and numbers never change.

## Approach

| Part | How |
|---|---|
| Layout | One Go module; `cmd/api`, `cmd/worker` and `cmd/fakeprovider` are thin `main` packages; the logic lives in `internal/` packages, one per part, each tested on its own |
| Tools | Go pinned in `mise.toml` and `mise.lock` beside the other tools, so CI and every clone build with the same version |
| The gate | `repo.mk` adds `go vet` and `go test -race ./...` to `verify-fast`, so the pre-commit hook and CI run them |
| Test databases | A test helper creates a fresh database per test package from the schema and drops it afterwards; tests never share rows and never use a fixed port (`httptest` and port `0`) |
| Postgres driver | `pgx` (v5): the maintained Go driver, with a pool whose connections can be held for a session advisory lock; the only module this step adds besides a UUID library |
| Ids | UUIDv7 made in Go, so ids exist before the insert and the schema needs no Postgres-18-only function |
| Schema | Plain SQL migration files embedded in the binary and applied in order by a small runner that records them in a `schema_migrations` table; no migration tool |
| Settings | One `config` package: each setting has a default, a flag and an environment variable; the signing secret is read from the environment only and has no flag |
| Webhook | Reads the raw body (size-capped), checks an HMAC-SHA256 signature with a constant-time compare, then in one transaction inserts the message (`ON CONFLICT DO NOTHING` on the provider message id) and, only if it was new, its job; writes `200` after `Commit` returns |
| Queue | `Queue` interface with `Publish(ctx, key, job)` and `Consume(ctx, handler)`; the Postgres version claims with `FOR UPDATE SKIP LOCKED`, only the oldest unfinished job of each conversation, and sets a lease; one contract test suite, run against every version |
| Worker | For each claimed job: take `pg_try_advisory_lock` on a key hashed from the conversation id, on a connection held for the job; if taken elsewhere, hand the job back; else read the state, apply the intent rules, ask the AI in state `ai`, pass the reply to the sender, finish the job, unlock |
| Intent rules | A pure function: opt-out when the whole message, ignoring case, surrounding spaces and punctuation, is one of the seven words (fixed in code); handoff when one of the brand's handoff words appears as a whole word or phrase |
| Sender | In one short transaction: re-read the opt-out list and the conversation state and version, insert the outbound row keyed by the inbound message id (unique); then call the provider with that key; a redelivered job finds the row and sends nothing new |
| Fake provider | An HTTP service: posts signed inbound messages to the webhook, accepts sends, drops a repeated idempotency key, and lists what it sent |
| `make run` | A shell script, added to `REPO_SHELL_FILES` so the shell lint covers it: checks Go and Postgres and names the fix for each missing one, creates the database, applies the schema, generates the signing secret into the environment, starts the three services on their default ports, plays the sample conversation and prints it, then stops what it started |

## Known pitfalls, handled up front

| Pitfall | Handled in |
|---|---|
| `SKIP LOCKED` alone breaks order: two workers can claim two jobs of one conversation, and the later one can finish first | 001.7: the claim takes only the oldest unfinished job of each conversation; 001.8 tests two workers |
| A lease expires while its worker is still running, so a second worker gets the same job | 001.8: the advisory lock, held by the first worker's connection, stops the second; 001.10: the outbound row keyed by the inbound id stops a second send |
| A session advisory lock is tied to its connection; returned to the pool still locked, it blocks that conversation | 001.8: the lock and unlock run on one held connection, unlocked in a `defer`; a test checks the conversation can be locked again after a handler fails |
| Advisory lock keys are 64-bit; conversation ids are 128-bit | 001.8: the key is a hash of the id; a collision only makes two conversations wait for each other, never run together |
| Answering `200` before the commit loses a message on a crash | 001.6: the response is written only after `Commit` returns; a test makes the commit fail and expects `5xx` and no rows |
| Two copies of one webhook arriving at the same moment | 001.6: the unique provider message id with `ON CONFLICT DO NOTHING` decides; a test posts both at once |
| A signature compared with `==` leaks timing | 001.5: `hmac.Equal`, over the raw body as received |
| An AI reply in flight when the conversation is handed off or opted out | 001.10: the sender re-checks state, version and opt-out in the same transaction that records the send |
| A crash after recording a send and before calling the provider | 001.10: a redelivered job re-sends with the same idempotency key; the fake provider drops the repeat |
| CI has no running Postgres, and the hosted runner's Postgres is older than the one used locally | 001.2: the workflow starts the runner's preinstalled Postgres; the code uses no feature newer than Postgres 16 (UUIDs are made in Go) |
| The signing secret leaking onto a command line or into a log | 001.3: no flag exists for it and a test checks that; 001.12: `make run` passes it through the environment only |

## Work

| ID | Work | Test that must fail first | Done when | Status |
|---|---|---|---|---|
| 001.1 | Spec, decision records 001 to 003, decisions page and roadmap | None: documents only | `make verify-fast` passes | ✅ |
| 001.2 | Go module, Go pinned in mise, `gofmt`, `go vet` and `go test -race` in the gate, the test-database helper, CI starts Postgres | A test that opens a fresh test database fails before the helper exists | The test passes locally and in CI | ✅ |
| 001.3 | Settings: defaults, flags and environment variables for ports and the database address; the secret from the environment only | Defaults, overrides and "no flag for the secret" fail before the `config` package exists | Criterion 7 passes for the settings | ✅ |
| 001.4 | Schema: tenants, brands with handoff words, the numbers each brand sends from, conversations with state and version, messages, jobs, opt-outs, outbound messages; the migration runner | Inserting a second message with the same provider id fails; a new brand has the default handoff words | Both tests pass; migrations apply twice with no error | ✅ |
| 001.5 | Webhook signature check | A missing or wrong signature gets `401` and leaves no rows | Criterion 1 passes; 001.6 repeats it against the database, with no rows saved | ✅ |
| 001.6 | Webhook save first: message and job in one transaction, `200` after commit, duplicates dropped; malformed messages `400`, an unknown brand number `422`; a test helper for a migrated database | A failed commit answers `5xx` with no rows; a repeated or concurrent duplicate leaves one message and one job | Criteria 2 (storage part) and 3 pass | ✅ |
| 001.7 | Queue interface, Postgres version and contract tests | A claimed job is invisible to others; an expired lease frees it; a conversation's later job can't be claimed before its earlier one finishes | The contract suite passes against the Postgres version | ✅ |
| 001.8 | Worker with the per-conversation advisory lock | Two workers on one conversation process its messages out of order or at the same time | Criterion 4 passes, and its test fails when the lock is removed | ✅ |
| 001.9 | Intent rules and the stub AI behind its interface; the handler that records an opt-out, hands off, or asks the AI; the number each message was sent to saved (migration 0002), so a reply goes out from it | Opt-out and handoff cases from the spec, including the per-brand words and `Cancel my order` | Criteria 5 (recording) and 6 (state change) pass | ✅ |
| 001.10 | Sender with the opt-out and state re-check, keyed by the inbound id; the provider's confirmation recorded (migration 0003), so a confirmed send isn't repeated; the provider client and the fake provider | A reply is sent to an opted-out number, after a handoff, or twice on redelivery | Criteria 2 (one reply), 5 and 6 pass, including replies in flight | ✅ |
| 001.11 | End-to-end test: the fake provider posts a duplicate, a question, then `agent`; the parts wired as the programs will run them | Exactly one AI reply and nothing after `agent` | It passes, and fails when the guards against an AI reply after a handoff are removed; each guard alone is caught by its own row's tests (001.9, 001.10) | ✅ |
| 001.12 | `make run` and the README's "try it yourself" section; the programs it starts (API, worker, fake provider) and the sample conversation it plays; the API and provider addresses as settings | Run with Postgres stopped or Go missing: it must exit non-zero and name the fix | Criterion 8 passes from a fresh clone; the README's sample output is copied from that run | ✅ |
| 001.13 | Close the step: review, findings recorded, README status and roadmap updated | None: documents only | Every finding has an outcome; `make verify` passes | ✅ |

## Evidence

What each row's checks showed, one check per line: results and pointers only. Checks are
named Failed first, Passed first time, Passes, Break: *what was broken*, and Measured. How a
problem was found goes in the commit body, not here.

| ID | Check | Result |
|---|---|---|
| 001.1 | Passes | `make verify-fast` passes |
| 001.2 | Measured | Before downloading: 169 GB free on `/`; the Go 1.27.1 toolchain 70.6 MB, pgx v5.13.0 0.8 MB |
| 001.2 | Failed first | Against a stub `New` that returned the shared database: "both calls returned database \"postgres\"" and "database \"postgres\" still exists after its test ended" |
| 001.2 | Passes | `go test -race` on `internal/testdb`; no `test_` databases left afterwards |
| 001.2 | Break: database not dropped | "database \"test_…\" still exists after its test ended" |
| 001.2 | Break: Postgres unreachable | `make verify-fast` fails: "testdb: can't reach Postgres (is it running? TEST_DATABASE_URL sets where)" |
| 001.2 | Break: unformatted Go file | `make verify-fast` fails: "go-fmt: run gofmt -w on: …" |
| 001.2 | Passes | `make verify` locally |
| 001.2 | Passes | CI run 49638071874 on `683aff9`: `make verify` passed against the runner's PostgreSQL 16.16 |
| 001.3 | Failed first | Against a stub `Load` returning empty settings: every test failed on its values (port 0, empty database address, flags and secret flag accepted) |
| 001.3 | Passes | `go test -race` on `internal/config` |
| 001.3 | Break: a `-webhook-secret` flag added | "-webhook-secret was accepted; no flag may carry the secret" |
| 001.3 | Break: the port's environment variable ignored | "Port = 8091, want 9100" and every bad port accepted |
| 001.4 | Measured | Before adding the UUID module: 168 GB free on `/`; google/uuid v1.6.0 is 32 KB, already in the module cache |
| 001.4 | Failed first | Against a stub `Migrate` that applied nothing: "table tenants is missing" (and the other seven); the duplicate-id and default-words tests stopped at "relation \"tenants\" does not exist" |
| 001.4 | Passes | `go test -race` on `internal/schema` |
| 001.4 | Break: unique constraint on the provider id removed | "second insert with the same provider id: got <nil>, want a unique violation (23505)" |
| 001.4 | Break: default handoff words changed | "handoff_words = [agent], want [agent human]" |
| 001.4 | Break: the runner re-applies a recorded migration | "second Migrate: … relation \"tenants\" already exists" |
| 001.5 | Failed first | Against a stub that passed every request: each refusal case got 200 and reached the saving handler; the empty-secret and oversized-body cases too |
| 001.5 | Passes | `go test -race` on `internal/webhook` |
| 001.5 | Break: an empty secret allowed | "status = 200, reached handler = true; want 401 and not reached" |
| 001.5 | Break: the body not passed on after the check | "the handler got body \"\", want the request's body" |
| 001.5 | Break: any well-formed signature accepted | "status = 200, want 401" and "the request reached the handler that saves messages" |
| 001.6 | Failed first | Against a stub that answered 200 and saved nothing: "messages 0, jobs 0, conversations 0; want 1 each", "status = 200 after a failed commit, want 5xx", and every malformed case got 200 |
| 001.6 | Passes | `go test -race` on `internal/webhook`, including eight copies of one message posted at once and a commit made to fail by a deferred trigger |
| 001.6 | Break: `200` written before the commit | "status = 200 after a failed commit, want 5xx" |
| 001.6 | Break: a job added for a repeated message | "post 2: status = 503, want 200" and "a copy got status 503, want 200" |
| 001.6 | Break: no duplicate handling on the provider id | "post 2: status = 503, want 200" |
| 001.7 | Failed first | Against a stub that handed out nothing: every contract case with a job failed with "Claim found no job" or "0 distinct jobs claimed; want 24" |
| 001.7 | Passes | The nine contract cases on the Postgres queue, with `go test -race` |
| 001.7 | Break: no conversation-order rule | "Claim returned job …; want none, because the key's earlier job is still unfinished" |
| 001.7 | Break: leases ignored | Ordering, other-keys and concurrency cases fail ("4 distinct jobs claimed; want 24") |
| 001.7 | Break: no stale-claim check | "Done with the stale claim: got <nil>, want ErrLeaseLost" |
| 001.7 | Break: no row locking (`SKIP LOCKED` removed), 20 runs | "job … claimed 3 times; want once" |
| 001.8 | Failed first | Against a stub worker with no lock: "two handlers ran for one conversation at the same time" when a handler outran its 50 ms lease. The order test passed against the stub, as expected: the queue alone keeps a conversation's jobs in order, so the lease case is the lock's test |
| 001.8 | Passes | The three worker tests, five runs with `go test -race` |
| 001.8 | Break: lock and unlock removed, 3 runs | "two handlers ran for one conversation at the same time", 3 of 3 |
| 001.8 | Break: unlock removed | "the conversation is still locked after its handler failed", checked from a separate connection |
| 001.8 | Passes | CI run 49651212963 on `c3b1782`: rows 001.3 to 001.8 pass `make verify` against the runner's PostgreSQL 16.16 |
| 001.9 | Failed first | Against a stub classifier: every opt-out and handoff case "= None"; against a stub handler: "0 opt-outs recorded", "state \"ai\" version 1 after a handoff word", "AI calls 0, replies 0; want 1 each"; with the column missing: "column \"to_number\" does not exist" |
| 001.9 | Failed first | "opt-out" and "OPT-OUT." were not opt-outs while the classifier also required no punctuation inside the message; that check was removed |
| 001.9 | Passes | `go test -race` on every package |
| 001.9 | Break: an opt-out word at the start counts | "Classify(\"Cancel my order\") = OptOut, want not an opt-out" |
| 001.9 | Break: the AI asked in state `waiting` | "AI calls 1, replies 1 after the handoff; want 0" |
| 001.9 | Break: a handoff doesn't raise the version | "state \"waiting\" version 1 after a handoff word; want waiting, 2" |
| 001.9 | Break: the reply sent from the wrong number | "reply = {… From:+15550100 …}, want {… From:+15550198 …}" |
| 001.9 | Break: the AI asked for an opted-out customer | "an opted-out customer got AI calls 1, replies 1; want 0" |
| 001.10 | Failed first | Against a stub provider client, fake provider and sender: "sent = []; want k1 then k2", "a send with no idempotency key was accepted", "provider got 0 messages; want 1", "provider called 2 times; want 1". The opt-out and handoff cases passed against the stub, which sent nothing; the breaks below prove them |
| 001.10 | Passes | `go test -race` on every package |
| 001.10 | Break: opt-out check removed | the opted-out customer's replies sent |
| 001.10 | Break: state and version check removed | replies sent after the handoff and at a stale version |
| 001.10 | Break: version check removed | the reply at a stale version sent |
| 001.10 | Break: state check removed | Not caught at first: every state change also raises the version. A test now covers a state change made without a version change, and catches it |
| 001.10 | Break: no conflict handling on the reply key | "Send 2: … duplicate key value violates unique constraint" |
| 001.10 | Break: provider called after a confirmed send | "provider called 2 times; want 1" |
| 001.10 | Break: fake provider keeps a repeated key | "sent = [{Key:k1 …} {Key:k1 …} …]" |
| 001.11 | Failed first | Against stub wiring that finished every job without handling it: "the provider sent 0 messages: []; want exactly one AI reply" |
| 001.11 | Passes | Five runs with `go test -race` |
| 001.11 | Break: handoff word ignored | "the provider sent 3 messages" |
| 001.11 | Break: duplicate saved twice | "deliver SM-1: webhook answered 503 Service Unavailable" |
| 001.11 | Break: the handler asks the AI after a handoff | Not caught here: the sender drops the reply in state `waiting`. Caught by 001.9's handler test |
| 001.11 | Break: the sender's state and version re-check removed | Not caught here: within one conversation the handler never asks the AI after a handoff. Caught by 001.10's sender tests |
| 001.11 | Break: both of those removed together | "the provider sent 2 messages" |
| 001.12 | Failed first | Config: "defaults: API \"\", provider \"\"" and "flag provided but not defined: -provider-url". `scripts/run_test.sh` before `scripts/run` existed: all five checks failed (no Go, no Postgres, full run) |
| 001.12 | Passes | `scripts/run_test.sh`, run by `make verify-fast`: Go missing, Postgres unreachable, and a full run on a throwaway database and free ports, with nothing left listening after it |
| 001.12 | Criterion 8 from a fresh clone | Cloned, `make setup`, then `make run` with no database: it created `conversation_handoff` and printed the conversation the README shows; a second run reused the database |
| 001.12 | Postgres stopped | Tested by pointing `PGHOST` at a folder with no server, which `pg_isready` sees as Postgres not running; stopping the service needs `sudo`, so that is in the click-through steps |
| 001.12 | Break: no Go check | "output lacks: Go is not installed" |
| 001.12 | Break: no Postgres check | "output lacks: can't reach PostgreSQL" |
| 001.12 | Break: services not stopped at the end | "a service is still listening after the run" |
| 001.13 | Packages without tests of their own | Each is covered from elsewhere: the programs by `scripts/run_test.sh`, the queue interface and its contract by the Postgres queue's tests, the stub AI and the sample by the end-to-end and run tests. The provider client's own tests are review finding 9 |

## Deviations

A deviation changes something approved: the scope, an acceptance criterion, a decision record
or the Approach table. Detail that fills in a row without changing what it promised goes in
that row and its evidence.

| # | Deviation | Why |
|---|---|---|
| 1 | 001.7: the queue interface is `Claim`, `Done` and `Release`, not `Publish` and `Consume` as in Approach; recorded in [decision 004](../../decisions/004-queue-interface-claim-done-release.md) | A job is written in its message's transaction (001.6), the outbox a broker version would relay, so publishing isn't the queue's job. The worker needs to hand a job back when its conversation is locked (001.8), and a claim's attempt number stops a worker whose lease ran out from finishing a job another worker holds |
| 2 | 001.9 and the review: an opt-out is recorded by the webhook, in the transaction that saves the message, not by the handler as in Approach; recorded in [decision 005](../../decisions/005-record-opt-outs-when-the-message-is-saved.md) | The branch review found a `STOP` queued behind a question didn't stop that question's reply: recorded by the handler, the opt-out waited for the earlier job, so the sender's last check didn't see it. Criterion 5 requires replies already queued to be stopped. The handler still records it too, harmlessly |
| 3 | 001.7 and the review: `Release` takes a delay, and a worker that finds a conversation locked releases its job for one second, where Approach and decision 004 had it claimable again at once; recorded in [decision 006](../../decisions/006-a-released-job-comes-back-after-a-delay.md) | The branch review found that a job whose lease ran out while its handler still ran was claimed and released in a tight loop by the other workers, holding up every other conversation |

## Review findings

Each finding is reproduced first. Outcomes read "Fixed in `commit`: …", "Skipped: why" or
"No change needed: why".

| # | Finding | Outcome |
|---|---|---|
| 1 | A `STOP` queued behind a question didn't stop that question's reply: the opt-out was recorded only when the `STOP`'s own job ran, so the sender's last check didn't see it (criterion 5) | Fixed in `e1a2f91`: the webhook records an opt-out in the transaction that saves the message ([decision 005](../../decisions/005-record-opt-outs-when-the-message-is-saved.md), deviation 2). Failed first: "no opt-out recorded for the brand when the webhook answered"; "sent 1 message(s) to a customer who had texted STOP" |
| 2 | A job whose lease ran out while its handler still ran was claimed and released by the other workers in a tight loop, stalling every other conversation, and was handled twice | Fixed in `7475b1c`: `Release` takes a delay and the worker releases a locked conversation's job for one second ([decision 006](../../decisions/006-a-released-job-comes-back-after-a-delay.md), deviation 3). Failed first: "the other conversation's job wasn't handled while the slow one ran", and the contract's "Claim returned job …; want none, because its only job was released for 300ms". After: the other conversation handled at about 314 ms, the slow job claimed 3 times, where the review measured 1.52 s and 173 claims. The slow job still runs twice; its second run changes nothing (finding 6) |
| 3 | Two webhook saves for one conversation didn't wait for each other, so a later message's job could commit, and be handled, before an earlier one's | Fixed in `eccbc25`: the save locks the conversation's row until it commits. Failed first: "saves committed SM-2 then SM-1". A first version of the test held a `for update` lock no real save takes, and passed before the fix; it was replaced |
| 4 | The decisions page says the advisory lock keeps a conversation's messages in order; the queue's claim does, and the lock prevents overlap | Fixed in `03bb170`: the Worker's part and decision 003's Why row say the lock keeps two workers from overlapping and the claim keeps the order |
| 5 | Decision 001 says Go installs with apt and that a Postgres driver is the only planned module | Fixed in `03bb170`: its Install row names `make setup` and the pinned Go; its modules row names the UUID library too |
| 6 | Each retry of a reply recorded but not confirmed asks the AI again | Fixed in `df5e6ad`: a reply already recorded for the message is passed to the sender as it is, without asking the AI. Failed first: "AI asked 2 times; want once, before the reply was recorded" |
| 7 | The Invariants table in `AGENTS.md` is empty, and no rules exist yet for Go or for migrations | Fixed in `7ea949c`: eight invariants, each with the tests that check it; `.claude/rules/go.md` and `.claude/rules/migrations.md`, listed in `AGENTS.md` |
| 8 | The diagram shows the AI calling the sender, and no writes from the worker or the sender to Postgres | Fixed in `03bb170`: the worker passes the AI's reply to the sender; the worker and the sender each read and write Postgres; the parts table says what each writes |
| 9 | The provider client had no tests of its own: only the fake provider's tests happened to use it, and the sender treats a nil from `Send` as a confirmed send. Found by a manual run of the README's steps, not by the branch review | Fixed in `7ea949c`: its own tests check that any answer but 2xx is an error carrying the provider's reason, and that the idempotency key goes out in its header. Each caught a break: no status check ("answer 400: Send returned nil"), no reason in the error, no idempotency header |
