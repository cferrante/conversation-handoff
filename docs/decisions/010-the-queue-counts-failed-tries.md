# 010. The queue counts failed tries, apart from claims

Date: 2026-12-19

## Status

Accepted

## Context

A limit on failures needs a count of them. The count the queue has, `attempts`, rises on every
claim, including when a job is handed back because its conversation was locked, and a worker that
crashes can't report anything.

## Decision

The queue interface gains `Fail(job, after)`, which records a failed try and holds the job back
for a while; `Claim` counts a lease that ran out as a failed try and returns the job's number of
failures. `Release` counts nothing.

This changes [004](004-queue-interface-claim-done-release.md) in part, by adding to it. The delay
on `Release` ([006](006-a-released-job-comes-back-after-a-delay.md)) stays.

## Why

| Driver | What it means for this decision |
|---|---|
| A busy conversation isn't a failing message | Record 006 measured one job claimed 173 times in 3 s while its conversation was locked. A limit on claims would have handed it to a person |
| A crash must count | A message that crashes its worker never reaches the code that reports failures, so the next claim counts it from the lease that ran out |
| Each try counts once | A worker that fails after its lease ran out no longer holds the claim, so its `Fail` is refused; the claim that followed has already counted that try |
| The queue counts, the worker acts | The queue returns how many times a job has failed and has no limit of its own. The worker compares that with its limit and hands the message to a person ([009](009-a-failing-message-goes-to-a-person.md)), so the queue needs to know nothing about conversations |

## Cost

| Item | Cost |
|---|---|
| Money | $0 |
| The jobs table | Two columns: `failures`, and `held_until` for a hold that isn't a lease. Until now a hold was stored as a lease, so one that ended would look like a crash |
| A slow handler | A try that outlasts its lease counts as failed even if it succeeds later; the queue can't tell slow from crashed |
| A broker version | It has to store the failure count itself, probably in a small Postgres table, and note when each try starts so a crash still counts. A broker's own delivery count can't be assumed to work: it may include jobs handed back without failing |

## Options rejected

| Option | Why it lost |
|---|---|
| A limit on `attempts` | Counts hand-backs as failures |
| Count every claim as a failure and take it back on release | One column fewer, but the number is wrong while a job runs, and a release that is lost leaves it wrong |
| The worker keeps the count in memory | Lost when the worker crashes, which is a case it has to count |
| A row for each failed try | Keeps each error, at the cost of a table nothing reads; the last error goes to the handoff and each failure is logged |

## Revisit when

A broker version is built, or handlers often outlast their lease: then renew the lease while the
handler runs, as 006 says.
