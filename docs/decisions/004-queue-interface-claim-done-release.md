# 004. The queue interface: claim, done and release

Date: 2026-12-15

## Status

Accepted

Updated 2026-12-19: changed in part by [010](010-the-queue-counts-failed-tries.md), which adds
reporting a failed try.

## Decision

The queue interface is `Claim(lease)`, `Done(job)` and `Release(job)`, where each claim carries
its attempt number as a token; jobs are written only through the outbox, in the same
transaction as the message they belong to, never through the interface.

This refines [002](002-postgres-as-the-first-queue.md): the queue is still a Postgres table
behind an interface that a broker version can implement, and this record says what that
interface is and what a broker version must do to implement it.

## Why

| Driver | What it means for this decision |
|---|---|
| No lost message | The job is written in the message's own transaction, so the queue never holds a job without its message or a message without its job; a separate publish call could fail between the two |
| A conversation is handled by one worker at a time | A worker that finds the conversation locked by another worker must hand the job back unfinished, at once; `Release` does that, where a single `Consume` loop could only fail the job and wait for its lease to run out |
| A lease can expire while its worker still runs | The attempt number rises on every claim; `Done` and `Release` act only when it still matches, so a worker whose lease ran out can't finish or release a job another worker now holds |
| One contract for every version | The interface is small enough for one contract test suite, which every queue version must pass before it takes traffic |

## Cost

| Item | Cost |
|---|---|
| Money | $0 |
| A broker version | More work than a plain consume loop. On a log-based broker such as Kafka, `Claim` reads the next record of an assigned partition, `Done` commits its offset, `Release` seeks back to it without committing, the lease is the consumer's session timeout, and the token is the consumer group's generation. Per-job `Release` holds back the rest of that partition, where Postgres holds back only that conversation |
| The outbox | A broker version also needs a relay that reads new job rows and publishes them, since jobs are still written to Postgres in the message's transaction |
| People's time | The contract suite is written once and run against every version |

## Options rejected

| Option | Why it lost |
|---|---|
| `Publish(key, job)` and `Consume(handler)`, as first planned | Publishing outside the message's transaction can lose a job; `Consume` gives no way to hand a job back at once or to refuse a stale worker |
| A handler that returns "busy" inside `Consume` | Works, but hides the claim and its token inside the loop, so the worker can't check its lease before sending a reply |
| One stream per conversation | Order comes for free, but the number of streams grows with conversations; brokers and Postgres both handle many keys in few partitions or one table far better |

## Revisit when

A broker version is built: if mapping `Release` onto it costs more than the ordering it
protects, choose again between this interface and a per-partition consume loop.
