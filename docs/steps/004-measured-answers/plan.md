# Step 004: Measured answers, plan

Milestone: M3 · Step: 004 · Status: In progress

Spec: [spec.md](spec.md). Each Work row is one logical change, cited by its ID in commits,
deviations and review findings; every acceptance criterion has a row and a test. A status of
✅ counts as Done. Rows run in the order the work is done; a row added mid-step goes where it is
done, and numbers never change.

## Approach

How the step is built, part by part, before any row.

| Part | How |
|---|---|
| What the AI is asked | `ai.Request` holds the brand's facts, the most characters a reply may have and the unanswered messages in order. The handler reads them from the database, so a replier needs no database and `make eval` can use the same one |
| What the AI returns | An answer, or a handoff, instead of plain text. The handler ends the first with the automated notice and sends it, and saves the second as `no_answer` |
| Unanswered messages | Those saved after the last message of the conversation that has a reply or a handoff row, up to the one being handled, in the order of `jobs.seq`. The handler leaves a message without a reply if a newer one is saved; the sender checks that again while it holds the conversation's row. Neither check applies to a reply already recorded |
| The model client | In `internal/ai`, with the standard library only: `POST {MODEL_URL}/chat/completions`, temperature 0, the format as a JSON schema, and 1,000 tokens at most. The instructions and facts are the system message; the customer's messages are a separate user message. It follows no redirect |
| Checking the answer | A pure function of the model's text and the fact names, tested without a server |
| Errors | The provider client's way of keeping another system's answer out of an error's text moves to a package that both clients use |
| Time limits | Constants beside each other in `internal/app`. The lease is written as the sum of the model's limit, the provider's and 20 s, so it can't fall behind them |
| `make run` | `scripts/run` builds, then runs a small `cmd/modelcheck`: with a model set, it asks the sample's own first question through the same client. Only then does it start the services |
| `make eval` | `cmd/eval` and `internal/eval`. The cases and the sample brand's facts are one JSON file. Each case goes through `intent.Classify`, then the model client |
| A model for the tests | `internal/fakemodel`, an HTTP server that gives the answers it is told to; `cmd/fakemodel` runs it for `scripts/run_test.sh` |

## Known pitfalls, handled up front

| Pitfall | Handled in |
|---|---|
| Answering messages together changes step 003's criterion 7. Today, when two messages wait and sending fails, the first is tried five times and goes to a person. Now the first is left for the second, whose reply covers both, so the second is tried five times and goes to a person | 004.4: 003's spec gets an "Amended" line, and its test changes in the same commit. A new case sends the second message only after the first has failed five times, which works as before |
| It also changes step 001's end-to-end test, which queues a question and then `agent` before a worker runs. Today the question gets a reply first; now it gets none. That step's spec doesn't change: its criterion 6 already says a handoff word stops a reply in flight | 004.4: the test changes in the same commit. A new case sends `agent` only after the question was answered, which works as before |
| A drop that looks at any newer message could take back a reply the provider may already have | 004.4: a recorded reply skips the check; criterion 25 |
| Opting out while the model works, then a handoff by the model: a person would be asked to write to someone who opted out | 004.2: the `no_answer` statement saves nothing for a number that has opted out |
| `MODEL_URL` or `MODEL_NAME` exported in the shell of whoever runs `make verify` | 004.5: the Go tests pass their own environment, and the scripts' tests unset both; tried with both exported |
| A key could reach a log through an error that prints the request | 004.6: a test uses a known key and searches the logs, the errors and the output for it |
| An API accepts the format setting and ignores it | 004.6: the instructions state the format too, and the code checks every answer |
| Tests that wait out 60 s | 004.6, 004.7: the limit is a field, set to milliseconds in tests; one test checks the real values |
| The sample gives up after 15 s, before a slow first answer | 004.8: the model check has already loaded the model, and the sample waits longer than one model call |
| The fake model is mistaken for a real one in the results | 004.9: the evaluation's tests write to a temporary file, never to `docs/evaluation.md` |
| The instructions are tuned until these cases pass and no others would | 004.9 commits the cases and the bar before 004.10 tunes anything. A case changed after that is a deviation, with the reason |
| None of the three models meets the bar | 004.10: the instructions first, then another model, each download agreed first. The step stays open |

## Work

| ID | Work | Test that must fail first | Done when | Status |
|---|---|---|---|---|
| 004.1 | The `brand_facts` table (migration 0008), and reading one brand's facts with the 2,000-character limit; `docs/data-model.md` | The table doesn't exist; then facts of 2,001 characters are returned | One brand's facts are read and no other's; too many is an error that names the limit | ✅ |
| 004.2 | The reason `no_answer` (migration 0009), its words in `make waiting`, and nothing saved for a number that has opted out; `docs/data-model.md` | The database refuses the reason; a handoff is saved after `STOP` | Criterion 19; criterion 15 for the handoff after `STOP` | ✅ |
| 004.3 | The AI gets the facts and messages, and returns an answer or a handoff; the handler acts on both. The stub still answers | A handoff from the AI is sent to the customer as a reply | Criterion 10; the sample conversation is unchanged | ✅ |
| 004.13 | The sender sees an opt-out that is saved while it waits for the conversation; `AGENTS.md`. Found while building 004.4, whose check works the same way; release 0.2.0 has it too | A reply goes out after a `STOP` saved during the check | Criterion 15 for `STOP`, at that moment | ✅ |
| 004.4 | Unanswered messages get one reply together: the check before asking and the one before sending, and an index that finds a conversation's jobs (migration 0010); an "Amended" line in 003's spec; the invariants in `AGENTS.md` | Two queued questions get two replies; a question gets its reply though `agent` arrived while the AI worked | Criteria 15 and 22 to 25 | ✅ |
| 004.5 | The settings `MODEL_URL`, `MODEL_NAME` and `MODEL_API_KEY`; the worker says at start which AI it uses. Until 004.7 it refuses to start with a model set, rather than let the stub answer for it | One of the two set alone is accepted | Criterion 6 for the worker; criterion 7 for the flag | ✅ |
| 004.6 | The model client: the request, the checks on the answer, the limits, the token counts, and errors that keep the API's text apart, in a package shared with the provider's client; the handler adds the notice | An answer that names no fact is accepted; the key follows a redirect | Criteria 8, 11 and 16 at the client, 9 at the handler, and 7, 12, 14 and 26 for a call. 17 was met by 004.3 | ✅ |
| 004.7 | The worker uses the model when one is set: the lease, the log line for each call; a fake model for the tests; the architecture diagram's text and `AGENTS.md` | The lease is shorter than the two limits together; a question with a model set gets the stub's reply | Criteria 7, 9 to 14, 16 to 18 and 26, end to end against the fake model | ✅ |
| 004.14 | `make waiting` marks a customer who has opted out; criterion 27 in the spec; `AGENTS.md`. Found while reviewing 004.7; release 0.2.0 has the gap too | A customer texts `STOP` after their conversation went to a person, and the list doesn't say so | Criterion 27 | ✅ |
| 004.8 | `make run` with and without a model: the check before it starts, the names in the output, the sample brand's facts, the third customer | The output doesn't say the replies are a stub's; a missing model is found only after the services start | Criteria 1 to 4, and 6 for `make run` | ✅ |
| 004.9 | `make eval`: the 28 cases, their checks, and the results file | A known wrong answer is marked as passed; a failed call is left out | Criteria 5 and 20, and 26 for the results; a second model's run leaves the first one's alone | ✅ |
| 004.10 | Run it on `granite4:micro`, `llama3.2:3b` and `llama3.1`, tune the instructions, and commit the results. Compare, on the same model, instructions and cases, the facts' names listed in the request's format and not; keep the better | None: measured, not tested. The first run of each model, before any tuning, goes in Evidence | Criterion 21, the README aside: a model meets the bar | Not started |
| 004.11 | The README: how to turn a model on, the suggested model and its download size, a dated sample conversation, the results | None: documents only. Its commands are run as written | The rest of criterion 21; each command gives the output shown | Not started |
| 004.12 | Close the step and M3: review in a fresh context, findings recorded, the README's Status and the roadmap updated, `CHANGELOG.md` section 0.3.0, with 004.13 and 004.14 under Fixed | None: documents only | Every finding has an outcome; `make verify` and the Mac check pass | Not started |

## Evidence

What each row's checks showed, one check per line: results and pointers only. Checks are
named Failed first, Passed first time, Passes, Break: *what was broken*, and Measured. How a
problem was found goes in the commit body, not here.

| ID | Check | Result |
|---|---|---|
| 004.1 | Failed first | Against a bare table with no rules and a reader that returned one wrong fact: "ForBrand = [{Name:stub Body:stub}]; want [{Name:hours …} {Name:returns …}]", "over the limit: 1 facts, error <nil>", "the same name again: saved; want 23505". The first run, with no table, stopped at the inserts and isn't counted |
| 004.1 | Passes | The `facts` and `schema` tests. `docs/data-model.md` has the same 68 columns as a migrated database, `schema_migrations` aside |
| 004.1 | Break: *every brand's facts are read* | Caught: the other brand's "Always open." is in the result |
| 004.1 | Break: *bytes are counted, not characters* | Caught: 2,000 characters refused as 3,998 |
| 004.1 | Break: *part of the facts is returned over the limit* | Caught: "1 facts; want none" |
| 004.1 | Break: *no limit* | Caught: "2 facts, error <nil>" |
| 004.2 | Failed first | With no migration: "violates check constraint \"handoffs_reason_check\"" for `no_answer`. With the migration alone: "1 handoffs, state \"waiting\"; want 0, ai" after an opt-out, and `make waiting` printed the message with no words for its reason |
| 004.2 | Passes | The `handoff`, `schema` and `waiting` tests. An upgrade from 0.2.0 keeps handoffs of every reason, and still refuses a reason that isn't one |
| 004.2 | Break: *the opt-out rule covers every reason* | Caught: a customer who opted out and then asked for a person gets no handoff |
| 004.2 | Break: *any brand's opt-out counts* | Caught: "0 handoffs; want 1" |
| 004.2 | Break: *any number's opt-out counts* | Caught: "0 handoffs; want 1" |
| 004.3 | Failed first | Against a handler that sent whatever the AI returned: "sent [… Body:Sorry, I can't help with that.]; want nothing", "state \"ai\", reason \"\"; want waiting, 2, no_answer"; the AI was given no facts; too many facts gave "error <nil>, AI calls 1" |
| 004.3 | Passes | The `conversation` and `app` tests; `make run` prints the same sample conversation as before |
| 004.3 | Break: *a handoff with a reply beside it is sent* | Caught: "sent [… Body:Sorry, …]; want nothing" |
| 004.3 | Break: *the wrong reason is saved* | Caught: "reason \"asked\"; want … no_answer" |
| 004.3 | Break: *the last handoff word is given, not the first* | Caught: "HandoffWord:human", "HandoffWord:staff" |
| 004.13 | Failed first | Five runs of five, with the opt-out committed while the sender waited for the conversation: "sent [… Body:an AI reply}] after the opt-out was saved; want nothing" |
| 004.13 | Passes | Twenty runs of twenty, and the other `sender` tests |
| 004.4 | Failed first | "before the newest's turn: AI calls 2, replies 2; want 0"; "sent [… Body:an AI reply}] after a newer message was saved; want nothing"; for `agent` sent while the AI worked: "sent [\"reply 1\"] …; want []"; "the handoff is for SM-1; want 5, SM-2 only" |
| 004.4 | Passed first time | The limits on it: a message that was answered, handed off or is another customer's is left out; a recorded reply isn't taken back; the word rules run on each message's own turn; `STOP`. Each is proven by a break below, `STOP` by row 004.13 |
| 004.4 | Passes | The `conversation`, `sender`, `app` and `schema` tests |
| 004.4 | Break: *the handler, then the sender, doesn't look for a newer message* | Both caught, the sender's by four tests |
| 004.4 | Break: *the handler, then the sender, holds back a recorded reply* | Both caught |
| 004.4 | Break: *replies, then handoffs, don't settle messages* | Both caught: answered messages are given to the AI again |
| 004.4 | Break: *another conversation's newer message counts, in the handler, then the sender* | Both caught |
| 004.4 | Break: *the newest message is given first* | Caught |
| 004.4 | Break: *a newer message is looked for before the word rules* | Caught: `agent` is left for the message after it |
| 004.5 | Failed first | With the settings not read: "MODEL_URL alone: got <nil>; want an error that says MODEL_NAME is not set"; every address that can't be used was accepted; with a model set: "ChooseAI = ai.Stub, <nil>; want an error" |
| 004.5 | Passed first time | Programs that ask no model ignore its settings; no flag takes the key. Proven by the first two breaks |
| 004.5 | Passes | The `config` and `app` tests; `make verify-fast` with `MODEL_URL` and `MODEL_NAME` exported, at an address where nothing listens |
| 004.5 | Break: *every program reads the model's settings* | Caught, for each of the four that shouldn't |
| 004.5 | Break: *a flag takes the key* | Caught |
| 004.5 | Break: *the error repeats the address* | Caught, for a password and for a key in it |
| 004.6 | Failed first | Against a client that asked and believed the answer: "1 requests followed the redirect; want the status 307, and 0"; "no fact: … error <nil>"; "never answers: error <nil> after 5.0 s"; the API's 401 was taken for an answer. Against a handler with no notice: "Body:We open at 9.; want … Text TEAM." |
| 004.6 | Passed first time | Nothing listening is a failed try; a reply that says it is automated gets no notice, proven by a break |
| 004.6 | Passes | The `ai`, `apierror`'s users `provider` and `sender`, `conversation` and `app` tests |
| 004.6 | Break: *redirects are followed; the key stays in the error's detail; the model's text is in the error* | All three caught |
| 004.6 | Break: *an answer is accepted that names no fact, names one the brand doesn't have, is empty, or was cut off* | All four caught |
| 004.6 | Break: *bytes are counted, not characters, in the reply, then in the messages* | Both caught |
| 004.6 | Break: *no time limit; no token limit; no facts, yet the model is asked; the customer's text joins the instructions; a handoff's reply is kept* | All five caught |
| 004.6 | Break: *one of the two token counts is enough; a refused answer loses its counts* | Both caught |
| 004.6 | Break: *the notice is added to a reply that has one; it names the last handoff word* | Both caught |
| 004.6 | Measured | Nine questions to each of two local models, with the facts' names listed in the format and not. "Do you sell gift cards?", which no fact covers, got an invented yes all four times. `llama3.2:3b` named `gift cards` when free to, which the check refuses, and real facts when held to the list, which it accepts. It also had three other answers refused when free, each for naming something else beside a real fact. `granite4:micro` named real facts both ways, so its invented answer is accepted either way: for 004.10 |
| 004.7 | Failed first | With the stub still answering for a chosen model: "ChooseAI = ai.Stub"; "the lease is 30s; want more than the model's 1m0s and the provider's 10s together"; "the model was asked 0 times; want once"; for each answer that can't be accepted, "1 sent, 0 calls; want 0, 5, waiting, SM-1 failed" |
| 004.7 | Passed first time | Too many facts and the messages the word rules catch never reach the model: rows 004.3 and 003.5 did that. The other cases of the same test failed first |
| 004.7 | Passes | The `app`, `ai`, `conversation` and `provider` tests |
| 004.7 | Measured | The programs themselves, with `granite4:micro` and one fact: "What are your hours?" got "Open Monday to Friday 9 am to 6 pm. Closed on weekends." and the notice, once; nothing after `agent` |
| 004.7 | Break: *the stub answers for a chosen model; the model gets another time limit; the lease covers the model only* | All three caught |
| 004.7 | Break: *the key is in what is said at start; the reply is logged; the model's text is in the error* | All three caught |
| 004.7 | Break: *failed calls aren't logged; a call that wasn't made is; a handoff is logged as an answer; tokens not reported are logged as 0* | All four caught |
| 004.7 | Break: *a handoff is saved after an opt-out* | Caught |
| 004.14 | Failed first | `STOP` before the handoff, after it, and saved in the same moment as a model's handoff: each was listed with no word of the opt-out |
| 004.14 | Passes | The `waiting` and `app` tests |
| 004.14 | Break: *any brand's opt-out counts; any customer's counts* | Both caught |
| 004.14 | Break: *a customer who opted out is left off the list* | Caught |
| 004.8 | Failed first | With a check that found nothing wrong: "a missing model: output holds: make run: starting"; "no model: output lacks: a stub, not a model"; "it isn't there: error <nil>; want one that says \"ollama pull a-model\"". A first question that was handed off made the run fail |
| 004.8 | Passes | The `sample`, `config` and `app` tests, `scripts/run_test.sh` and `scripts/run_model_test.sh` |
| 004.8 | Break: *a failed check doesn't stop the run; a model that is too slow is taken for one that isn't there* | Both caught |
| 004.8 | Break: *a stub's reply isn't called one; an invented answer isn't pointed out; a reply's second line isn't indented* | All three caught |
| 004.8 | Break: *the sample waits as long for a model as for the stub* | Caught |
| 004.8 | Measured | `granite4:micro`: the whole run took 52 s, with other tests running beside it. It answered the first question from the facts and invented an answer to the third customer's, which the output points out. `llama3.2:3b` was stopped by the check: its answer named something that isn't a fact. Both are for 004.10 |
| 004.9 | Failed first | Against a marker that passed everything: "a number no fact holds: marked \"\"; want it to pass: false", and so for 12 more; "three missed: meets the bar: true; want false"; a second model's run replaced the first one's results |
| 004.9 | Passed first time | The written cases are the spec's 28, and the word rules catch none of them. Proven by a break |
| 004.9 | Passes | The `eval`, `sample` and `ai` tests, and `scripts/eval_test.sh`, which writes to a temporary file. No real model was asked any of the cases |
| 004.9 | Break: *numbers aren't checked; words to avoid aren't; a failed call passes; an answer passes where a person is needed* | All four caught |
| 004.9 | Break: *part of a word counts* | Not caught at first: no test had a word at the end of another ("no" in "casino"). Caught since one was added |
| 004.9 | Break: *failed calls are left out; two runs of three are enough; a stopped evaluation is scored* | All three caught |
| 004.9 | Break: *any kind may miss two cases; a report with no results meets the bar* | Both caught |
| 004.9 | Break: *other models' results are dropped; a model is found by the start of its name* | Both caught |
| 004.9 | Break: *missing token counts are ignored, then shown as numbers; a line break in a reply breaks the table; the word rules catch a case* | All four caught |

## Deviations

| # | Deviation | Why |
|---|---|---|
| 1 | 004.6: the handler, not the model client, adds the automated notice and sets the 320 characters | Both suit text messages. Another channel can then change them in one place, and the client doesn't depend on how a reply travels |
| 2 | 004.6: the format sent to the model doesn't list the brand's fact names | Held to the list, a model put real names on an answer it had made up, and the check let it through. See Measured, above. That was one question on two models, so 004.10 compares both ways on every case |

## Review findings

Each finding is reproduced first. Outcomes read "Fixed in `commit`: …", "Skipped: why" or
"No change needed: why".

| # | Finding | Outcome |
|---|---|---|
