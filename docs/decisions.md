# Decisions

The parts of the system, the ten decisions that shape it most, and every decision record.
Each choice between real options has its own architecture decision record (ADR) in
[decisions/](decisions/), written from
[the template](decisions/000-template.md) with the spec of the step that needs it.

## Architecture

```mermaid
%% One box per part, top to bottom; parts outside the system are dashed. Update this diagram
%% in the same commit as a decision that adds a part or changes how data flows.
flowchart TB
    phone["Phone"] -.-> prov["1 SMS provider"]
    prov --> api["2 Webhook API"]
    api --> db[("3 Postgres")]
    db <--> worker["4 Worker"]
    worker --> ai["5 AI"]
    ai -.-> model["7 Model API, optional"]
    worker --> send["6 Sender"]
    send <--> db
    send --> prov
    classDef outside stroke-dasharray: 5 5
    class phone,prov,model outside
```

Each number matches a box in the diagram.

| # | Part | What it does |
|---|---|---|
| 1 | SMS provider | • outside the system; a local fake for now<br>• signs and posts each inbound text to the webhook<br>• sends the replies it is given |
| 2 | Webhook API | • checks the signature<br>• saves the message and its job in one transaction, and records an opt-out ([005](decisions/005-record-opt-outs-when-the-message-is-saved.md)) or holds a possible one for a person ([008](decisions/008-hold-a-possible-opt-out-when-it-is-saved.md)) in it<br>• answers "OK" only after the commit<br>• drops a repeated provider message id |
| 3 | Postgres | • messages, conversations and opt-outs<br>• each handoff to a person, with its reason ([007](decisions/007-a-handoff-is-a-row-per-message.md))<br>• the jobs table, which is the queue ([002](decisions/002-postgres-as-the-first-queue.md)) |
| 4 | Worker | • claims a job with a lease<br>• takes the conversation's advisory lock, so no two workers handle it at once ([003](decisions/003-advisory-locks-per-conversation.md)); the queue's claim keeps its messages in order ([004](decisions/004-queue-interface-claim-done-release.md))<br>• applies the opt-out and handoff rules, writing opt-outs, handoffs and state changes to Postgres<br>• tries a failing message five times, then hands it to a person ([009](decisions/009-a-failing-message-goes-to-a-person.md))<br>• asks the AI only while the conversation is in state `ai`, on the newest message's turn, with every message still unanswered ([014](decisions/014-unanswered-messages-get-one-reply-together.md)), and hands its reply to the sender |
| 5 | AI | • behind an interface: a stub, or a client of the model that the settings choose<br>• asked by the worker with the brand's facts ([011](decisions/011-a-brands-facts-are-rows-sent-whole.md)); returns a reply, which the worker passes to the sender, or a handoff<br>• refuses a model's answer that names none of those facts ([013](decisions/013-the-model-answers-in-a-fixed-format.md)) |
| 6 | Sender | • every reply leaves through it<br>• re-checks the opt-out list, the conversation state and whether a newer message waits, just before sending<br>• records each reply in Postgres before calling the provider, and the provider's confirmation after<br>• keys each reply by the inbound message id, so a redelivered job sends nothing new |
| 7 | Model API | • outside the system, and optional: settings turn it on ([012](decisions/012-a-model-is-chosen-by-settings.md))<br>• is sent the facts and the customer's unanswered messages, never a phone number or an id<br>• has 60 s to answer |

The tables and how they link: [data-model.md](data-model.md).

## Top ten

The decisions a new reader most needs, most important first. Each links its record.

| # | Decision | Why | Cost | Record |
|---|---|---|---|---|
| 1 | Postgres is the first job queue, behind a queue interface | Message and job saved in one transaction, so none is lost; one system to run | $0; throughput bounded by one database | [002](decisions/002-postgres-as-the-first-queue.md) |
| 2 | An advisory try-lock per conversation, not a row lock | Order within a conversation without holding a transaction across the AI call | One dedicated connection per busy worker | [003](decisions/003-advisory-locks-per-conversation.md) |
| 3 | An opt-out is recorded when the message is saved, not when its job runs | It stops every reply not yet sent, including those queued ahead of it | The webhook depends on the opt-out matching; one more insert per opt-out | [005](decisions/005-record-opt-outs-when-the-message-is-saved.md) |
| 4 | A message that may be an opt-out is held for a person when it is saved | Writing to someone who asked to stop is the worse mistake, and replies queued ahead of it stop too | Ordinary messages that hold an opt-out word also wait for a person | [008](decisions/008-hold-a-possible-opt-out-when-it-is-saved.md) |
| 5 | After five failures a message goes to a person, not to a dead letter queue | A customer is waiting for an answer, and the AI must not carry on without the failed message | Nothing can be replayed after a long outage; those conversations stay with people | [009](decisions/009-a-failing-message-goes-to-a-person.md) |
| 6 | A model is chosen by settings; the stub is the default and never stands in for a failing model | Everything runs from a fresh clone with no model, and a canned reply never passes as a model's | $0; real answers need a download of several GB or an online API that may charge, and a failing model's messages go to people | [012](decisions/012-a-model-is-chosen-by-settings.md) |
| 7 | Unanswered messages get one reply together, and a reply not yet recorded is dropped when a newer message arrives | The last text can correct or complete the one before, and a request for a person stops the AI | A customer who keeps texting waits until they pause, with no upper limit; a dropped reply is a wasted model call | [014](decisions/014-unanswered-messages-get-one-reply-together.md) |
| 8 | The queue interface is claim, done, release and fail; a release or a fail can hold the job back for a delay; only failed tries are counted as failures; jobs are written only through the outbox | A locked conversation's job is handed back without blocking, and held back so one slow conversation doesn't stall the others; a worker whose lease ran out can't finish a job another holds | A broker version must map claim and release onto partitions and offsets, where releasing one job holds back its partition, support a delayed hand-back, and needs an outbox relay | [004](decisions/004-queue-interface-claim-done-release.md), [006](decisions/006-a-released-job-comes-back-after-a-delay.md), [010](decisions/010-the-queue-counts-failed-tries.md) |
| 9 | Go for the services | Single binaries, standard-library HTTP and testing, race detector for concurrent code | $0 | [001](decisions/001-go-for-the-services.md) |
| 10 | A model answers in a fixed format, naming its facts and quoting whole sentences of them, or hands off | Code, not the model, decides what is sent: an answer that can't point to the words behind it is refused | $0; some right answers are refused and tried again; an answer that quotes a real fact but gets it wrong still reaches the customer | [013](decisions/013-the-model-answers-in-a-fixed-format.md) |

## Appendix: every decision

Every record in number order, including those superseded.

| # | Decision | Status | Record |
|---|---|---|---|
| 001 | Go for the services | Accepted | [001](decisions/001-go-for-the-services.md) |
| 002 | Postgres as the first queue | Accepted | [002](decisions/002-postgres-as-the-first-queue.md) |
| 003 | Advisory locks per conversation, not row locks | Accepted | [003](decisions/003-advisory-locks-per-conversation.md) |
| 004 | The queue interface: claim, done and release | Accepted | [004](decisions/004-queue-interface-claim-done-release.md) |
| 005 | Record an opt-out when the message is saved, not when its job runs | Accepted | [005](decisions/005-record-opt-outs-when-the-message-is-saved.md) |
| 006 | A released job comes back after a delay | Accepted | [006](decisions/006-a-released-job-comes-back-after-a-delay.md) |
| 007 | A handoff is a row per message, not a reason on the conversation | Accepted | [007](decisions/007-a-handoff-is-a-row-per-message.md) |
| 008 | Hold a possible opt-out for a person when the message is saved | Accepted | [008](decisions/008-hold-a-possible-opt-out-when-it-is-saved.md) |
| 009 | After five failures a message goes to a person, not to a dead letter queue | Accepted | [009](decisions/009-a-failing-message-goes-to-a-person.md) |
| 010 | The queue counts failed tries, apart from claims | Accepted | [010](decisions/010-the-queue-counts-failed-tries.md) |
| 011 | A brand's facts are rows in the database, all sent with each request | Accepted | [011](decisions/011-a-brands-facts-are-rows-sent-whole.md) |
| 012 | A model is chosen by settings, and the stub never stands in for it | Accepted | [012](decisions/012-a-model-is-chosen-by-settings.md) |
| 013 | The model answers in a fixed format and names its facts, or hands off | Accepted | [013](decisions/013-the-model-answers-in-a-fixed-format.md) |
| 014 | Unanswered messages get one reply together | Accepted | [014](decisions/014-unanswered-messages-get-one-reply-together.md) |
