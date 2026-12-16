# 006. A released job comes back after a delay

Date: 2026-12-15

## Status

Accepted

## Decision

`Release` takes a delay, `Release(job, after)`: the job can't be claimed again until it
passes, and with no delay it can be claimed again at once; a worker that can't take a
conversation's lock releases the job for `ReleaseDelay`, one second, a constant beside the
lease in the code that wires the worker.

This refines [004](004-queue-interface-claim-done-release.md), whose `Release` handed a job
back to be claimed again at once. The rest of that interface stands.

## Why

| Driver | What it means for this decision |
|---|---|
| One slow conversation mustn't hold up the others | When a job's lease runs out while its handler still runs, other workers claim it and find its conversation locked. Released at once, it is still the oldest ready job, so they claim it again in a tight loop. Measured on this branch with two workers, a 100 ms lease and a 1.5 s handler: the job was claimed 173 times in 3 s, and a second conversation's job, queued at 0.3 s, waited until 1.52 s. Released for a while, the job is skipped and the other conversations' jobs are claimed |
| A worker that finds the lock taken must never wait on it | Decision [003](003-advisory-locks-per-conversation.md) has workers move on rather than block. The delay keeps that true: the worker moves on, and the queue holds the job back |
| One contract for every queue version | The delay is part of the interface, so the contract suite tests it for every version, rather than a setting of the Postgres queue alone |

## Cost

| Item | Cost |
|---|---|
| Money | $0 |
| The delay's value | One second is a starting value, not a measured one: long enough that a job is claimed about once a second instead of in a loop, short against the 30 s lease. It is a constant, like the lease, because the two are tuned together and there are no real handler times to tune them against yet |
| Latency | A job whose conversation is locked waits up to one second after the lock is freed before it is claimed again. That happens only when a lease runs out while its handler still runs |
| A job handled twice | Not prevented: the slow worker's claim is stale once another worker has claimed the job, so its `Done` fails and the job runs again. The second run is harmless: a handoff and an opt-out change nothing the second time, and the AI isn't asked again once a reply to the message is recorded |
| A broker version | Must support handing a message back with a delay |
| People's time | One more contract case and a change to the worker's call |

## Options rejected

| Option | Why it lost |
|---|---|
| Keep `Release` at once, and give the Postgres queue a delay setting | The queue would quietly break the contract it is tested against, and another queue version could loop again |
| The claim skips jobs whose conversation lock is held | The queue would need the worker's lock key and to read Postgres's lock table, tying the two together; harder to test |
| Renew the lease while the handler runs | The best fix for a slow handler, but a heartbeat adds a goroutine and a write per job per renewal. It stays the choice for when slow handlers are common |
| Hand the claim's token back on release, so the slow worker's `Done` still counts | Stops the second run, but a token value would be handed out again, so a repeated release or done could act on a later claim; the stale-claim rule holds only because tokens never go back. A broker's generation can't go back either. And with the AI not asked again once a reply is recorded, the second run changes nothing |

## Revisit when

Handlers often run longer than their lease, such as a real model that answers slowly:
renew the lease while the handler runs, so a job is rarely claimed while it is held. Or the
lease becomes a setting: the release delay becomes one with it, measured against real
handler times.
