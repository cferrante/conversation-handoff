# Step 001: thin path

## Status

Done

Once Approved, a change adds a line here: "Amended YYYY-MM-DD: what changed, and why".

Amended 2026-12-19: Out of scope no longer says each item is taken up in a later milestone,
because the roadmap decides what is built and not every item is on it.

## Outcome

One inbound text message travels from the SMS provider's webhook to one reply, and the three
guarantees a customer depends on hold under retries and concurrent workers: no acknowledged
message is lost, no message is answered twice, and the AI never replies after the
conversation is handed to a person. Anyone with Go and Postgres installed can see this from a
fresh clone with one command.

## Scope

| Part | What it does |
|---|---|
| Schema | Tenants, brands (each with its handoff words, default `agent` and `human`), conversations, messages, jobs and opt-outs; `tenant_id` and `brand_id` on every row; the provider's message id unique; UUIDv7 ids |
| Webhook API | Checks the provider's signature, saves the message and its job in one transaction, answers `200 OK` only after the commit, drops a repeated provider message id |
| Queue | A small interface (`Publish(key, job)`, `Consume(handler)`), keyed by conversation id, at least once; a Postgres version using `FOR UPDATE SKIP LOCKED` and a lease per job; one contract test suite every version must pass |
| Worker | Takes a job, holds a per-conversation advisory try-lock, reads the conversation state, applies the intent rules, then asks the AI or stays quiet |
| Intent rules | An opt-out word records an opt-out; one of the brand's handoff words moves the conversation from `ai` to `waiting`; matching is case-insensitive, on whole words or phrases |
| AI | An interface with a stub that returns a fixed, deterministic reply |
| Sender | Checks the opt-out list and the conversation state just before sending; keys each reply by the inbound message id so a redelivered job sends nothing new |
| Fake SMS provider | A local HTTP service that signs and posts inbound messages to the webhook and records what it is asked to send |
| `make run` | Checks prerequisites, creates the database, applies the schema, starts the API, worker and fake provider, plays a sample conversation and prints it |

## Out of scope

None is part of this step. The roadmap says what is built next.

| Left out | Why not now |
|---|---|
| Web chat | A second channel adds nothing to the guarantees this step proves |
| The agent web page, and an agent claiming a conversation (`waiting` → `human`) | The handoff is proven by the AI going quiet in `waiting`; what a person does next is its own step |
| The `callback` and `closed` states | Not needed for one inbound text and one reply |
| A real LLM | A stub behind the AI interface keeps tests fast, free and deterministic |
| A real SMS provider | A local fake behind the provider interface; a real one needs business-texting registration first |
| A broker-backed queue | The Postgres queue sits behind the queue interface ([002](../../decisions/002-postgres-as-the-first-queue.md)) |
| Row-level security policies | The `tenant_id` columns exist now; the policies come in a later step |
| Monthly partitioning of messages | Not needed at this step's volume |
| Opting out every number linked to one customer (a home and a work number) | This step has no customer identity, only numbers; a later step that links numbers to a customer decides whether `STOP` covers them all |
| Changing handoff words other than in the database (a page or an API), patterns, tenant-wide defaults, a classifier or the AI spotting intent, and other handoff triggers (sensitive topics, turn counts, confidence) | Each is its own feature with its own tests; this step stores the words as brand data so those can build on it |
| Opt-outs written as a sentence (`STOP please`, `please stop texting me`) | Telling these from a customer's request needs more than a word list; a later intent step takes them up |
| Opt-out words set per brand | The seven are a legal list, fixed in code so no brand can drop one |
| Observability beyond structured logs | Metrics and traces come once there is traffic to watch |

## Acceptance criteria

| # | Given | When | Then |
|---|---|---|---|
| 1 | The webhook is running with a signing secret | A request arrives whose signature is missing or does not match its body | It answers `401`, and no message or job row is saved |
| 2 | A provider message has been accepted | The provider posts the same message (same provider message id) again | It answers `200`; there is still one message row and one job, and the fake provider records exactly one reply |
| 3 | A signed inbound message | The webhook handles it, including when the transaction fails to commit | It answers `200` only after the message and its job are both committed; if the commit fails it answers `5xx` and neither row exists |
| 4 | Several messages queued for one conversation, and two workers running | The workers drain the queue | Each message of that conversation is processed strictly in arrival order, and no two are processed at the same time |
| 5 | A tenant with two brands, the first sending from two numbers | A customer texts `STOP` to one of the first brand's numbers | An opt-out is recorded for that brand and that customer number; from then on nothing is sent to that number from either of the brand's numbers, including replies already queued or in flight; the second brand can still send to it |
| 6 | A conversation in state `ai`, for a brand with the default handoff words and for a brand whose only handoff word is `representative` | The customer sends a message containing one of its brand's handoff words, or (second brand) `agent` | A handoff word moves the conversation to `waiting`, and the AI sends nothing for that or any later message, including a reply already in flight; `agent` to the second brand gets an AI reply and no handoff |
| 7 | No settings given | The API, worker and fake provider start | They use default ports and a default database address that a setting (flag or environment variable) can each override; none is hard-coded |
| 8 | A fresh clone on a machine with Go and Postgres installed | `make run` is run | It sets up the database and prints a sample conversation: a duplicate dropped, one AI reply, the handoff after `agent`, and nothing sent afterwards; with Postgres stopped or Go missing it exits non-zero naming the missing piece and the command that fixes it |

## Constraints

| Constraint | Limit |
|---|---|
| Cost | $0: local Postgres, a fake SMS provider and a stub AI; no paid service or download beyond Go modules |
| Platform | Built and tested on Ubuntu 26.04, x86-64, 8 cores, with Go 1.27.1 and PostgreSQL 18.7 |
| Runtime | Native processes only; no containers |
| Postgres access | Over the local Unix socket with peer authentication, so no database password exists; the operating-system user needs a Postgres role with `CREATEDB` |
| Ports | Every listening port and the database address are settings. Defaults: API `8091`, fake provider `8092`, Postgres `5432`; 8080 is avoided as a default because it is commonly taken |
| Secrets | The webhook signing secret is never on a command line, in output, in a log or on disk. `make run` generates a random one each run and hands it to the API and the fake provider through their environment only |
| Opt-out | The opt-out words are the seven in the FCC's September 2026 order on revoking consent: stop, quit, end, revoke, opt out, cancel, unsubscribe ([Troutman Pepper summary, 2026-09-17](https://www.troutman.com/insights/fcc-revises-tcpa-revocation-of-consent-rules-that-were-set-to-go-into-effect-in-january/)). An opt-out stops every message from that brand to that number, which is at least what the order requires |
| Dependencies | Go standard library plus a Postgres driver; each added module needs a reason in the plan |

## Decisions

- [001: Go for the services](../../decisions/001-go-for-the-services.md)
- [002: Postgres as the first queue](../../decisions/002-postgres-as-the-first-queue.md)
- [003: Advisory locks per conversation, not row locks](../../decisions/003-advisory-locks-per-conversation.md)

Open points:

- A message is an opt-out only when the whole message is one of the opt-out words, ignoring
  case, surrounding spaces and punctuation: `STOP`, `Stop!` and ` stop. ` opt out; `Cancel my
  order` and `I can't stop laughing` do not.
