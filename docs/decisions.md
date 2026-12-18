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
    worker --> send["6 Sender"]
    send <--> db
    send --> prov
    classDef outside stroke-dasharray: 5 5
    class phone,prov outside
```

Each number matches a box in the diagram.

| # | Part | What it does |
|---|---|---|
| 1 | SMS provider | • outside the system; a local fake for now<br>• signs and posts each inbound text to the webhook<br>• sends the replies it is given |
| 2 | Webhook API | • checks the signature<br>• saves the message and its job in one transaction, and records an opt-out in it ([005](decisions/005-record-opt-outs-when-the-message-is-saved.md))<br>• answers "OK" only after the commit<br>• drops a repeated provider message id |
| 3 | Postgres | • messages, conversations and opt-outs<br>• the jobs table, which is the queue ([002](decisions/002-postgres-as-the-first-queue.md)) |
| 4 | Worker | • claims a job with a lease<br>• takes the conversation's advisory lock, so no two workers handle it at once ([003](decisions/003-advisory-locks-per-conversation.md)); the queue's claim keeps its messages in order ([004](decisions/004-queue-interface-claim-done-release.md))<br>• applies the STOP and handoff rules, writing opt-outs and state changes to Postgres<br>• asks the AI only while the conversation is in state `ai`, and hands its reply to the sender |
| 5 | AI | • behind an interface; a stub for now<br>• asked by the worker, which passes its reply to the sender |
| 6 | Sender | • every reply leaves through it<br>• re-checks the opt-out list and the conversation state just before sending<br>• records each reply in Postgres before calling the provider, and the provider's confirmation after<br>• keys each reply by the inbound message id, so a redelivered job sends nothing new |

## Top ten

The decisions a new reader most needs, most important first. Each links its record.

| # | Decision | Why | Cost | Record |
|---|---|---|---|---|
| 1 | Postgres is the first job queue, behind a queue interface | Message and job saved in one transaction, so none is lost; one system to run | $0; throughput bounded by one database | [002](decisions/002-postgres-as-the-first-queue.md) |
| 2 | An advisory try-lock per conversation, not a row lock | Order within a conversation without holding a transaction across the AI call | One dedicated connection per busy worker | [003](decisions/003-advisory-locks-per-conversation.md) |
| 3 | An opt-out is recorded when the message is saved, not when its job runs | It stops every reply not yet sent, including those queued ahead of it | The webhook depends on the opt-out matching; one more insert per opt-out | [005](decisions/005-record-opt-outs-when-the-message-is-saved.md) |
| 4 | The queue interface is claim, done and release; a release can hold the job back for a delay; jobs are written only through the outbox | A locked conversation's job is handed back without blocking, and held back so one slow conversation doesn't stall the others; a worker whose lease ran out can't finish a job another holds | A broker version must map claim and release onto partitions and offsets, where releasing one job holds back its partition, support a delayed hand-back, and needs an outbox relay | [004](decisions/004-queue-interface-claim-done-release.md), [006](decisions/006-a-released-job-comes-back-after-a-delay.md) |
| 5 | Go for the services | Single binaries, standard-library HTTP and testing, race detector for concurrent code | $0 | [001](decisions/001-go-for-the-services.md) |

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
