# 002. Postgres as the first queue

Date: 2026-12-15

## Status

Accepted

## Decision

The job queue is a Postgres table, claimed with `SELECT ... FOR UPDATE SKIP LOCKED` and a
lease per job, behind a small queue interface that a broker-backed version can implement
later.

## Why

| Driver | What it means for this decision |
|---|---|
| No lost message | The message and its job are written in one transaction before the webhook answers; with the queue in the same database there is no moment when one is saved without the other |
| One system to run | Messages, conversations, opt-outs and jobs live in one Postgres: one thing to start, back up and reason about |
| Concurrent workers | `SKIP LOCKED` lets several workers claim different jobs without waiting on each other; a lease frees a job whose worker died |
| A seam for growth | The interface promises only what a log-based broker also gives: order within a key (the conversation id) and delivery at least once. No caller depends on querying or deleting jobs by id |
| One set of tests | A contract test suite runs against every queue version; a later version must pass it before it takes traffic |

## Cost

| Item | Cost |
|---|---|
| Money | $0: PostgreSQL is open source and runs locally |
| Install | Once per machine, `sudo apt install postgresql`; built and tested with PostgreSQL 18.7 |
| Throughput | Bounded by one database's write rate; not measured yet. A step that needs more measures it before choosing a broker |
| People's time | Lease expiry and redelivery are code this repo owns and tests, where a broker would provide them |

## Options rejected

| Option | Why it lost |
|---|---|
| A log-based broker (Kafka or similar) | A second system to install, run and keep consistent with the database; the outbox and relay it needs are work this step doesn't need for its load |
| Redis lists or streams | A second store, so the message and its job can't be written in one transaction; a crash between the two writes loses or orphans a job |
| A message broker such as RabbitMQ or NATS | Same two-system problem as Redis, plus another service to install natively |
| In-process channels | Jobs are lost when the process stops; can't share work between workers |

## Revisit when

Measured job throughput or queue latency nears what one Postgres can sustain, or job rows
start to slow message queries; then a broker-backed version of the same interface is built,
passes the contract tests, and takes traffic tenant by tenant.
