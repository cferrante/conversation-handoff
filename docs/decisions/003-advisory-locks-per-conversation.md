# 003. Advisory locks per conversation, not row locks

Date: 2026-12-15

## Status

Accepted

## Decision

A worker takes a Postgres advisory try-lock keyed by the conversation id before handling a
job, and, if another worker holds the lock, hands the job back to the queue unprocessed,
instead of locking the conversation row with `SELECT ... FOR UPDATE`.

## Why

| Driver | What it means for this decision |
|---|---|
| One worker per conversation | Only one worker handles a conversation at a time, even when a lease runs out while its handler still runs. The order of its messages comes from the queue's claim, which hands out a conversation's next job only after its earlier one is done ([004](004-queue-interface-claim-done-release.md)); the lock keeps two workers from overlapping |
| No long transactions | Handling a job includes a slow call to the AI; a row lock would hold a transaction open for that whole call, keeping old row versions alive and holding a connection idle in a transaction |
| A lease can expire while its worker still runs | A second worker that claims the same job can't take the lock while the first worker's connection holds it, so the two never handle the conversation at once |
| Never wait | `pg_try_advisory_lock` returns at once; a worker that can't take the lock moves on to other conversations instead of blocking |
| Released on crash | A session advisory lock ends with its connection, so a worker that dies frees the conversation without a timeout to tune |

## Cost

| Item | Cost |
|---|---|
| Money | $0: built into Postgres |
| Connections | Each worker holds one dedicated connection for as long as it holds a lock, so a pooled connection can't be handed back mid-job |
| People's time | The lock key must be derived from the conversation id the same way everywhere; tests cover two workers on one conversation |

## Options rejected

| Option | Why it lost |
|---|---|
| `SELECT ... FOR UPDATE` on the conversation row | Holds a transaction open across the AI call; a second worker blocks on the row instead of moving on |
| `FOR UPDATE SKIP LOCKED` on the conversation row | Doesn't block, but still holds a transaction open across the AI call |
| A "locked by, until" column on the conversation | Works, but adds a second lease with its own expiry to tune and test, where the advisory lock is freed by the connection closing |

## Revisit when

The queue moves to a broker that already delivers one key to one consumer at a time, or the
number of workers nears the database's connection limit.
