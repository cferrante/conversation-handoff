# 009. After five failures a message goes to a person, not to a dead letter queue

Date: 2026-12-19

## Status

Accepted

## Context

A message whose handling always fails is tried again without end, and every later message in its
conversation waits behind it. Retries have to stop at some point, and behind that message a
customer is waiting for an answer.

## Decision

After the fifth failed try, one transaction saves a `failed` row in `handoffs`
([007](007-a-handoff-is-a-row-per-message.md)) and moves the conversation to `waiting`; then the
job is marked done. There is no dead letter queue and no failed job status.

## Why

| Driver | What it means for this decision |
|---|---|
| The customer needs an answer, not only the job a resting place | A dead letter queue holds a message for an operator. Here the conversation goes to the people who answer customers, in the same list as every other reason |
| The AI must not carry on without the failed message | With only the job set aside, the conversation would stay with the AI, which would answer the next message as if the failed one had never come |
| The message is already safe | It is in Postgres with its conversation, and the row adds the error, so a second copy in another queue would hold nothing new |
| A crash in between must be harmless | If the worker stops after the transaction and before the job is marked done, the job runs again, finds its row and stops |
| The queue knows nothing about conversations | It only sees the job finish, so this works the same on a broker |

## Cost

| Item | Cost |
|---|---|
| Money | $0 |
| A long outage | Each conversation with a message in that time goes to a person and stays there. A dead letter queue could be replayed once the outage ends; this can't |
| The limit and the waits | Five tries, with waits of 5 s, 15 s, 45 s and 2 min 15 s, are set values, not measured: long enough for a short outage, short enough that a person has the message in about 3 to 4 minutes. They are one list in the code that wires the worker, and the limit follows from its length, so tuning them is one change and a release |
| A broker version | Its own delivery limit and dead letter queue have to be off, or set above five. A broker that set the message aside first would skip the handoff |

## Options rejected

| Option | Why it lost |
|---|---|
| A dead letter queue, or table | A second place to look, for operators rather than the people who answer, while the customer still waits and the AI carries on. It would need a handoff as well, and then holds nothing the row doesn't |
| A `failed` status on the job | The same thing inside the jobs table: two places to look, and two updates to keep in step |
| Skip the message and go on | The customer is never answered and nobody knows |
| Retry without a limit, with longer waits | Every later message in the conversation, a request for a person included, stays blocked |

## Revisit when

Outages send more conversations to people than they can answer: then pause handling while the AI
or the provider is down, or replay failed messages. Or a job appears that has no conversation
behind it, so there is no one to hand it to: that job would need a dead letter queue. Or real failures show
the limit or the waits are wrong, or someone running the system has to change them without a
release: then they become settings.
