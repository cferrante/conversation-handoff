# Decisions

The parts of the system, the ten decisions that shape it most, and every decision record.
Each choice between real options has its own record in [decisions/](decisions/), written from
[the template](decisions/000-template.md) with the spec of the step that needs it.

## Architecture

```mermaid
%% One box per part, top to bottom; parts outside the system are dashed. Update this diagram
%% in the same commit as a decision that adds a part or changes how data flows.
flowchart TB
    phone["Phone"] -.-> prov["1 SMS provider"]
    prov --> api["2 Webhook API"]
    api --> db[("3 Postgres")]
    db --> worker["4 Worker"]
    worker --> ai["5 AI"]
    ai --> send["6 Sender"]
    send --> prov
    classDef outside stroke-dasharray: 5 5
    class phone,prov outside
```

Each number matches a box in the diagram.

| # | Part | What it does |
|---|---|---|
| 1 | SMS provider | • outside the system; a local fake for now<br>• signs and posts each inbound text to the webhook<br>• sends the replies it is given |
| 2 | Webhook API | • checks the signature<br>• saves the message and its job in one transaction<br>• answers "OK" only after the commit<br>• drops a repeated provider message id |
| 3 | Postgres | • messages, conversations and opt-outs<br>• the jobs table, which is the queue ([002](decisions/002-postgres-as-the-first-queue.md)) |
| 4 | Worker | • claims a job with a lease<br>• takes the conversation's advisory lock, so its messages stay in order ([003](decisions/003-advisory-locks-per-conversation.md))<br>• applies the STOP and handoff rules<br>• asks the AI only while the conversation is in state `ai` |
| 5 | AI | • behind an interface; a stub for now |
| 6 | Sender | • every reply leaves through it<br>• re-checks the opt-out list and the conversation state just before sending<br>• keys each reply by the inbound message id, so a redelivered job sends nothing new |

## Top ten

The decisions a new reader most needs, most important first. Each links its record.

| # | Decision | Why | Cost | Record |
|---|---|---|---|---|
| 1 | Postgres is the first job queue, behind a queue interface | Message and job saved in one transaction, so none is lost; one system to run | $0; throughput bounded by one database | [002](decisions/002-postgres-as-the-first-queue.md) |
| 2 | An advisory try-lock per conversation, not a row lock | Order within a conversation without holding a transaction across the AI call | One dedicated connection per busy worker | [003](decisions/003-advisory-locks-per-conversation.md) |
| 3 | Go for the services | Single binaries, standard-library HTTP and testing, race detector for concurrent code | $0 | [001](decisions/001-go-for-the-services.md) |

## Appendix: every decision

Every record in number order, including those superseded.

| # | Decision | Status | Record |
|---|---|---|---|
| 001 | Go for the services | Accepted | [001](decisions/001-go-for-the-services.md) |
| 002 | Postgres as the first queue | Accepted | [002](decisions/002-postgres-as-the-first-queue.md) |
| 003 | Advisory locks per conversation, not row locks | Accepted | [003](decisions/003-advisory-locks-per-conversation.md) |
