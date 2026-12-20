# Step 003: Failures reach a person

## Status

Done

Once Approved, a change adds a line here: "Amended YYYY-MM-DD: what changed, and why".

Amended 2026-12-19: `optout` and `stopall`, written as one word, are possible opt-outs too. They
match none of the seven words, so the AI answered people who were almost certainly opting out.

Amended 2026-12-20: criterion 7 holds when the second message comes after the first has used up its
tries, or once the first's reply is recorded. Otherwise the newer message takes over: it is tried
five times, with both messages, and is the one handed off
([014](../../decisions/014-unanswered-messages-get-one-reply-together.md)).

## Outcome

A message that keeps failing, or that may be an opt-out written in a sentence, moves its
conversation to a person with the reason saved. Nothing is retried forever, and the AI never
answers someone who may have asked it to stop.

Why: today a message whose handling always fails is tried again every 30 seconds without end,
and every later message in its conversation waits behind it. "Please stop texting me" gets an
answer from the AI. And a waiting conversation doesn't say why it waits.

## Scope

| Part | What it does |
|---|---|
| `handoffs` table | One row per message that sends its conversation to a person: the message, the reason (`asked`, `possible_opt_out` or `failed`), the error text when it failed, and the time. A message has at most one row, and the AI never answers a message that has one |
| Handoff words | `agent`, or another of the brand's handoff words, now saves a row with reason `asked` in the transaction that moves the conversation to `waiting` |
| Possible opt-outs | A message that contains one of the seven opt-out words as whole words, but isn't only that word, or that contains `optout` or `stopall`, is held when it is saved: the webhook's transaction adds the row and moves the conversation to `waiting`. It isn't recorded as an opt-out; a person decides |
| Failure limit | After five failed tries, one transaction saves a `failed` row and moves the conversation to `waiting`; then the job is marked done |
| What counts as a failed try | A try that returns an error, or whose lease runs out before it finishes, because the worker crashed or was too slow. Each try counts once, in `jobs.failures`. A job handed back because its conversation was locked doesn't count, nor does one interrupted by an ordinary worker stop, which is handed back at once |
| Waits between tries | After a returned error: 5 s, 15 s, 45 s, then 2 min 15 s. After a lease runs out: none, since the lease was the wait |
| Crash limit | The limit is also checked when a job is claimed, so a message that crashes the worker every time is handed off without being handled a sixth time |
| State changes | A handoff changes the state, and raises its version, only from `ai`. If the conversation already waits, the row is still saved, whatever the reason |
| Customer numbers | Must be in E.164 format (`+`, then up to 15 digits, the first not 0), checked by the webhook and by the database. A brand's numbers are exempt, since they may be short codes |
| Text Postgres can't store | A zero byte in a message, or bytes that aren't valid text in an error, are replaced with `�`. Today a message holding a zero byte is refused with `503` each time the provider sends it, so it is never saved |
| Logs | A failed try logs the job, the message's id and which try it was, never the provider's answer, which can repeat the customer's text. Today it is logged in full |
| `make waiting` | Lists the conversations in `waiting`, longest wait first: since when, the brand, the customer's number, and each reason with its message and error |
| `make run` | The sample conversation adds a second customer who writes "please stop texting me" and is held for a person |

## Out of scope

| Left out | Why not now |
|---|---|
| A page for people, replying, closing a conversation so the AI answers again, and recording a confirmed opt-out | M4. Until then `make waiting` shows who waits, and nothing is sent to them |
| Telling anyone that a conversation started waiting, the customer included | There is no one to notify until M4; the list has to be looked at |
| Opt-outs that use none of these words ("don't text me again") | Telling these from other messages needs more than a word list. The AI still answers them |
| Telling "when do you stop serving?" from an opt-out | Same. It goes to a person, which costs their time; missing a real opt-out costs more |
| Trying a failed message again from the list | A person takes over the conversation instead |
| Restarting a crashed worker | Whatever runs the worker does this; `make run` doesn't |

## Acceptance criteria

| # | Given | When | Then |
|---|---|---|---|
| 1 | A conversation in `ai`, with a question still queued | The customer sends `please stop texting me` | Before the webhook answers `200`, the conversation is `waiting` and the message has a `possible_opt_out` row. No opt-out is recorded, and the AI answers neither message |
| 2 | A conversation in `ai` | The customer sends, in separate cases, `STOP`; `When do you stop serving?`; `OPTOUT`; `Are you open this weekend?` | The first is recorded as an opt-out, with no handoff; the second and third are held as possible opt-outs; the last gets an AI reply |
| 3 | A brand with the default handoff words | A message has both an opt-out word and a handoff word: `stop this and get me an agent` | It has one row, `possible_opt_out` |
| 4 | A conversation in `ai` | The customer sends `agent` | The `asked` row and the move to `waiting` are saved together; if either can't be saved, neither is |
| 5 | A conversation already in `waiting` | A message arrives for each reason in turn | Each gets its row; the state and its version don't change |
| 6 | A message with a row, whose conversation has since been moved back to `ai` | Its job runs again | Nothing is sent and the conversation stays in `ai` |
| 7 | The AI, or in a second case the provider, fails every time | A message arrives, then another in the same conversation | The first is tried five times with the waits above. Then its `failed` row, with the fifth error, and the move to `waiting` are saved together, its job is done, and the second message's job runs |
| 8 | The provider fails twice, then works | A message arrives | The customer gets one reply, and no row is saved |
| 9 | One conversation's message is waiting for its next try | A message arrives in another conversation | It is answered without waiting for the first |
| 10 | A message that crashes the worker on every try, and a worker that is restarted each time | The fifth lease runs out | The next claim hands it off as `failed` without handling it. The error claims no more than is known: the last try's result was never saved, because the worker stopped, took too long or couldn't reach the database |
| 11 | A job handed back more than five times because its conversation was locked, and another interrupted by an ordinary worker stop | Each is claimed again | Its failures are still zero and it is handled as usual |
| 12 | A message whose reply the provider confirmed, but whose job was never marked done | Its fifth lease runs out | The job is marked done with no handoff |
| 13 | A message has failed five times | Saving the handoff fails too | Neither the row nor the move exists; the job is kept and the handoff alone is tried again until it is saved: after 2 min 15 s, or when the lease runs out if even that wait can't be saved |
| 14 | The provider's error repeats the customer's text, is longer than 500 characters and holds bytes that aren't valid text | The message fails for the fifth time | The row holds its first 500 characters, readable; no log line holds the customer's text or the provider's answer |
| 15 | The webhook is running | A signed message arrives from `(555) 0100`; another arrives for a brand that sends from the short code `55501` | The first gets `422` saying the sender's number isn't in E.164 format, and nothing is saved; the second is saved. The database refuses the first number too |
| 16 | The webhook is running | A signed message arrives with a zero byte in its text | It answers `200`, and the message is saved with `�` in that place |
| 17 | A database made by the last release, with messages and a waiting conversation | The new version starts | Every row is kept. If a customer's number isn't in E.164 format, the upgrade stops with nothing changed and an error naming the check |
| 18 | Conversations waiting for each reason, one waiting since before this step, and one handed back to the AI | `make waiting` is run | It lists all but the last, longest wait first. The one from before comes first and says that no reason or time was recorded; one whose reply was sent but never confirmed says the customer may have received it. Control characters in a message are shown escaped |
| 19 | A fresh clone with the README's prerequisites | `make run`, then `make waiting` | The sample shows the second customer held with no reply, and the list shows both sample customers with their reasons |

## When it goes wrong

| Case | What the person sees | Criterion |
|---|---|---|
| A message keeps failing | After five tries, about 3 to 4 minutes, its conversation is in `make waiting` with the error | 7 |
| A message crashes the worker, or always outlasts the lease | After five leases, 2 min 30 s or more, the same, with an error saying only that the last try's result was never saved | 10 |
| The AI or the provider is down for longer than the five tries | Every conversation with a message in that time waits for a person; none returns to the AI by itself | 7 |
| The provider took the reply but its confirmation was lost each time | The list says the customer may have received it, not that it wasn't sent | 18 |
| An ordinary message holds an opt-out word | It is held, and the list shows the message so a person can tell | 2, 18 |
| The handoff itself can't be saved | A log line for each try. This is the one thing retried without a limit: giving up would lose the message | 13 |
| A sender's number isn't in E.164 format | The provider gets `422` with the reason; a log line has the provider's message id | 15 |
| An existing database holds a badly formed number | The new version doesn't start, and the database is unchanged | 17 |

## Constraints

| Constraint | Limit |
|---|---|
| Time until a person has it | The waits add up to 3 min 20 s. The tries add to that: the provider client gives up after 10 s, so at most 50 s more when the provider doesn't answer. These are set values, not measured against real outages |
| The webhook | An ordinary message costs no extra query: matching is a pure function of its text |
| Guarantees | Every invariant from step 001 still holds, with its tests |
| Growth | `waiting` is entered only from `ai`, so a later state for a person replying doesn't change this step's code. `handoffs` links to the conversation and message by id, never by phone number |
| Private text | Customer text and the provider's answers are kept in the database and shown by `make waiting`; they never go to the logs |
| Platforms | Linux and Apple-chip Macs, as in step 002; nothing newer than PostgreSQL 16 |
| Cost | $0, and no new dependency |

## Decisions

- [007: A handoff is a row per message, not a reason on the conversation](../../decisions/007-a-handoff-is-a-row-per-message.md)
- [008: Hold a possible opt-out for a person when the message is saved](../../decisions/008-hold-a-possible-opt-out-when-it-is-saved.md)
- [009: After five failures a message goes to a person, not to a dead letter queue](../../decisions/009-a-failing-message-goes-to-a-person.md)
- [010: The queue counts failed tries, apart from claims](../../decisions/010-the-queue-counts-failed-tries.md)
