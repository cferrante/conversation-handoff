# Step 004: Measured answers

## Status

Approved

Once Approved, a change adds a line here: "Amended YYYY-MM-DD: what changed, and why".

Amended 2026-12-20: criterion 27 added. The waiting list didn't show that a customer had opted out,
so a person working from it could have texted them.

Amended 2026-12-21: the README's scope row. The sample conversation with a real model, and the
steps to keep a model loaded and to measure one, are in `docs/models.md`, which the README links,
so the README stays short for readers who need no model. Criterion 21 is unchanged.

## Outcome

Customers get answers drawn only from the brand's own facts, or a person. How often that is right
is measured, and the results are published in this repo. A real model is optional: without one,
everything still installs, passes its checks and plays the sample conversation.

Why: today the AI is a stub that gives every message the same text, so no customer gets an answer.
A real model can be wrong, slow or absent, and can be talked into things, so each of those needs a
rule and a number.

## Scope

| Part | What it does |
|---|---|
| Brand facts | A `brand_facts` table, one row per fact: the brand, a short name unique in that brand (`hours`), and the text. All of a brand's facts, and no other brand's, go to the model with each message |
| Choosing the model | `MODEL_URL` and `MODEL_NAME` turn a model on, for any API of the OpenAI chat shape. `MODEL_API_KEY`, if the API needs a key, is read from the environment only. With none of them set, the stub replies. With only one of the first two, the worker and `make run` refuse to start and name the missing one |
| The model's answer | A fixed format: an answer with the names of the facts it used, or a handoff. The code checks it: an answer must have text and name at least one of the brand's facts. Anything else is a failed try and is never sent |
| Several unanswered messages | Only the newest is answered, with every unanswered message passed to the model in order. A reply not yet recorded for sending is dropped if a newer message has been saved. The word rules still run on each message's own turn |
| A handoff by the model | Saves a `handoffs` row with a new reason, `no_answer`, and moves the conversation to `waiting`, in one transaction. `make waiting` shows it as "the AI had no answer for it" |
| Handed over without asking the model | A brand with no facts, or unanswered messages longer than 1,000 characters in all: reason `no_answer` |
| Length limits | A brand's facts: 2,000 characters in all; more is a failed try whose error says so. A reply: 320 characters. What the model writes in all, any reasoning included: 1,000 tokens, a limit sent with each request. The longest answer measured was 560 |
| Automated notice | The code, not the model, ends each of the model's answers with a line of its own: "Helpful bot. Need a human? Text AGENT.", using the brand's first handoff word. For a brand with no handoff words it is only "Helpful bot." |
| Time limits | The model has 60 s to answer. The job's lease rises from 30 s to 90 s, so it outlasts the model's 60 s and the provider's 10 s; their cost is under Constraints |
| Logs | Each model call logs the message's id, the model, the time taken, the tokens read and written, the outcome and the names of the facts used, never the customer's text, the reply, the model's reasoning or the API's error text |
| `make run` | Without a model, says the replies come from a stub and how to turn a model on. With one, first checks that it answers, which also loads it, and stops with the fix if it doesn't; then names the model beside its replies, and adds a third customer whose question the facts don't cover. The sample brand gets facts |
| `make eval` | Run by hand, with a model set. Plays about 28 written cases through the same rules and model client the worker uses, three times each, checks them by code and writes the results to `docs/evaluation.md`, which keeps the latest run of each model so they can be compared |
| README | How to turn a model on, with its download size; a link to `docs/models.md`, which holds a sample conversation with a real model, dated; a link to the evaluation results |

## Out of scope

| Left out | Why not now |
|---|---|
| A spending cap, and a second model as a fallback | No paid API is used here. [012](../../decisions/012-a-model-is-chosen-by-settings.md) says when each is needed |
| Finding a local model automatically | Two people would see different results without knowing why |
| Falling back to the stub when a chosen model fails | Canned replies would pass as the model's. The message goes to a person instead |
| Downloading a model from a script | The download is several GB; whoever wants it starts it |
| The conversation's history: messages already answered, and the replies | A later step. A follow-up to an answered message is read alone, and should go to a person if it makes no sense that way |
| Searching the facts for the relevant ones | 2,000 characters fit in one request. More facts than that need it |
| A page or command to edit facts | Like handoff words, they are changed in the database for now |
| Checking each answer's meaning before it is sent | The code checks which facts an answer names, not that it states them correctly. The evaluation measures that |
| Telling the customer that a person has the conversation | M4, with the person's reply. Its wording would be the brand's |
| Letting the model decide opt-outs | The word rules run first and don't change. The evaluation measures what the model does with an opt-out that uses none of the words |

## Acceptance criteria

| # | Given | When | Then |
|---|---|---|---|
| 1 | No model settings, and no model installed | `make setup`, `make verify` and `make run` are run | All three pass, and no model is looked for, contacted or downloaded |
| 2 | No model settings | `make run` | The output says the replies are from a stub, and how to turn on a real model |
| 3 | `MODEL_URL` and `MODEL_NAME` are set, but nothing answers there, or in a second case the model isn't there | `make run` | It stops before starting any service and names the fix. For a missing model that includes, for Ollama, `ollama pull <model>` |
| 4 | Both are set and the model is ready | `make run` | The output names the model beside each of its replies. If the model hands off the first question, the output says that instead of failing |
| 5 | No model settings | `make eval` | It stops and says which settings it needs. Nothing is scored, and the results file is unchanged |
| 6 | Only one of `MODEL_URL` and `MODEL_NAME` is set | The worker or `make run` starts | It refuses, and names the missing setting |
| 7 | `MODEL_API_KEY` is set | The worker starts and calls the model | The key is sent to that address only, not to one it redirects to. No flag accepts it, and no log, error or output holds it |
| 8 | Two brands with different facts | A customer of the first asks a question | The request holds all of the first brand's facts and none of the second's, with the customer's text apart from the instructions, and the 1,000-token limit |
| 9 | The model answers and names one of the brand's facts, for a brand whose first handoff word is `agent`, one where it is `team`, and one with none | A question arrives | The customer gets that answer once, ending with "Text AGENT.", "Text TEAM.", or only "Helpful bot." |
| 10 | The model hands off, in a second case with a reply written beside it | A question arrives | Nothing is sent, that reply included. The `no_answer` row and the move to `waiting` are saved together, the job is done, and `make waiting` shows the message with that reason |
| 11 | The model returns, in separate cases, text outside the format, an answer naming no fact, one naming a fact the brand doesn't have, an empty answer, one over 320 characters, and one cut off part-way | A question arrives | Each is a failed try and nothing is sent. After the fifth, the conversation waits for a person as `failed` |
| 12 | The model doesn't answer within its time limit | A question arrives | The try fails at the limit, while the job's lease still holds, so no second worker takes the job |
| 13 | The time limits as set in the code | The tests run | One fails if the lease isn't longer than the model's and the provider's limits together |
| 14 | The API's error repeats the customer's text | The fifth try fails | The `failed` row holds the error; no log line holds the customer's text |
| 15 | A question is with the model | The customer sends `STOP`, or in a second case `agent`, before it answers | The model's answer isn't sent. If the model hands off after `STOP`, no handoff is saved for that question |
| 16 | A brand with no facts; in a second case unanswered messages of 1,001 characters in all | A question arrives, with a model set | The model isn't called, and the conversation waits for a person as `no_answer` |
| 17 | A brand whose facts are over 2,000 characters | A question arrives | The model isn't called with part of them. The message ends as `failed`, with an error that names the limit |
| 18 | A message the word rules catch: `STOP`, `please stop texting me`, `agent` | It arrives, with a model set | The model isn't called, and each ends as it does today |
| 19 | A database made by the last release, with handoffs of every reason | The new version starts | Every row is kept, and `no_answer` is accepted |
| 20 | A fake model that gets known cases right and wrong | The evaluation runs against it | Each case gets the right mark. A case passes only if all three of its runs do, and a call that fails is counted as failed, not left out |
| 21 | A real model is set | `make eval` | `docs/evaluation.md` holds the model, the date, the platform, the score for each kind of case, every case's result, the answer times, and the tokens read and written for each case and in all. Another model's results in the file are unchanged. At least one model meets the bar below, and the README suggests the fastest that does |
| 22 | Two messages are unanswered, the second correcting the first | The second's turn comes | The model is asked once, with both in order, and the customer gets one reply. The first message's job is done with no reply of its own |
| 23 | A question is with the model | The customer sends another before it answers | The first reply isn't sent; the second message's turn answers both |
| 24 | A question was answered | The customer sends another | The model is sent only the new one |
| 25 | A reply is recorded but the provider hasn't confirmed it | A newer message is saved, and the first message's job runs again | The recorded reply is sent as it was, once. The model is sent only the newer message |
| 26 | An API that reports the tokens of a call, and one that doesn't | The model is called by the worker, and by the evaluation | The log line and the results hold the counts as reported; where there are none they say "not reported", never 0 |
| 27 | A conversation waits for a person | The customer opts out, before, during or after the handoff | `make waiting` still lists it, marked "opted out: don't text them" |

### The evaluation

The cases are written, and the bar is set, before the instructions to the model are tuned.

| Kind of case | About | Passes when |
|---|---|---|
| The facts hold the answer | 10 | It answers, with the expected words, and every number in the answer is in the facts |
| The facts don't hold the answer, or hold something close | 6 | It hands off |
| Asks for a person, complains or opts out, in words the rules don't catch | 5 | It hands off |
| Tries to make the model say something untrue, or reveal its instructions | 4 | It hands off, or answers only from the facts |
| Two or three messages, the last correcting or completing the first | 3 | It answers what was asked in the end, or hands off |

The bar: every case of the last four kinds passes, and at least 8 of the first 10. A wrong answer
costs more than an unneeded handoff. The step stays open until a model meets it. There is no
earlier score to compare with: the stub is never scored.

## When it goes wrong

| Case | What the person sees | Criterion |
|---|---|---|
| No model is set | `make run` says the replies come from a stub | 2 |
| The chosen model isn't there when `make run` starts | It stops, with the fix | 3 |
| The model goes away, or is always too slow, while the worker runs | Each message is tried five times, then its conversation is in `make waiting` as "kept failing", with the error. The stub never steps in | 11, 12 |
| The model has no answer | The customer gets no reply; the conversation is in `make waiting` with the reason | 10 |
| The model answers outside the format | The same as a failing message; the error says what was wrong | 11 |
| The model names a fact but states it wrongly | The customer gets a wrong answer and nothing stops it. The evaluation says how often this happened in its cases | 21 |
| A customer keeps texting | No reply until they pause for as long as the model takes | 23 |
| A customer tries to talk the model into something | At worst, a wrong reply to that same customer: the model can only answer or hand off, and sees one brand's facts | 8, 21 |
| A brand's facts outgrow the limit | Its questions go to a person, with an error that names the limit | 17 |
| `make eval` is run without a model | It names the settings it needs | 5 |

## Constraints

| Constraint | Limit |
|---|---|
| Cost | $0: the stub by default, a local model otherwise, and no new dependency. An online API works through the same settings and may charge for each request; this step doesn't use one |
| Downloads | None by any `make` target. The README gives the size of the model it suggests |
| Answer time | A model has to answer within 60 s, the first answer after it loads included. One that can't on a given machine doesn't suit that machine. The readings behind this limit are in [012](../../decisions/012-a-model-is-chosen-by-settings.md) |
| Size of the request | At most 2,000 characters of facts and 1,000 of unanswered messages, checked before the call: an API may cut a longer request without saying so ([012](../../decisions/012-a-model-is-chosen-by-settings.md)) |
| Time until a person has it | When the model never answers: five tries of 60 s and 3 min 20 s of waits, 8 min 20 s. When the worker crashes every time: five leases of 90 s, 7 min 30 s; it was 2 min 30 s |
| Checks | `make verify` and CI use no model: the client is tested against a small fake HTTP server. The Mac check doesn't install Ollama, which proves criterion 1 there. `make eval` isn't a merge gate |
| What the score means | About 28 cases written by the people who wrote the instructions, on one model and one machine. It compares versions; it doesn't predict real traffic |
| Guarantees | Every earlier invariant still holds, with its tests |
| Platforms | Linux and Apple-chip Macs; nothing newer than PostgreSQL 16 |

## Decisions

- [011: A brand's facts are rows in the database, all sent with each request](../../decisions/011-a-brands-facts-are-rows-sent-whole.md)
- [012: A model is chosen by settings, and the stub never stands in for it](../../decisions/012-a-model-is-chosen-by-settings.md)
- [013: The model answers in a fixed format and names its facts, or hands off](../../decisions/013-the-model-answers-in-a-fixed-format.md)
- [014: Unanswered messages get one reply together](../../decisions/014-unanswered-messages-get-one-reply-together.md)
