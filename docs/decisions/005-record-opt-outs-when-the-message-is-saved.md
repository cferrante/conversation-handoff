# 005. Record an opt-out when the message is saved, not when its job runs

Date: 2026-12-15

## Status

Accepted

Updated 2026-12-19: changed in part by
[008](008-hold-a-possible-opt-out-when-it-is-saved.md): a possible opt-out is handed off when the
message is saved, not by the worker.

## Decision

The webhook classifies each inbound message and, when it is an opt-out, records the opt-out
in the same transaction that saves the message and its job, before it answers "OK"; handoffs
stay with the worker.

## Why

| Driver | What it means for this decision |
|---|---|
| An opt-out takes effect when it is received | Nothing more may be sent to that number from the brand, including replies already queued or in flight. Recorded by the worker, a `STOP` waits behind its conversation's earlier jobs, so a reply to an earlier question is sent after the customer has opted out, and while the provider is down the `STOP` waits for every retry of the job ahead of it |
| The sender already re-checks the opt-out list | Every reply's last check before it leaves reads the opt-out list under a row lock. Recording the opt-out before the "OK" means that check sees it for every reply not yet sent, with no change to the sender |
| The opt-out rule needs only the message text | Matching is a pure function of the text and the seven fixed words, so it runs inside the webhook's transaction with no extra query unless the message is an opt-out |
| A handoff keeps its place in the conversation | A reply to a question asked before `agent` is still wanted, so a handoff stays in order with the conversation's other messages, in the worker |

## Cost

| Item | Cost |
|---|---|
| Money | $0 |
| The webhook's transaction | One more insert, only for a message that is an opt-out; every other message costs the classification alone, a pure function on its text with no query |
| Coupling | The webhook now depends on the intent rules' opt-out matching. The worker still classifies the same message for handoffs, so the rule is called in two places, from one function |
| People's time | One test that queues a question and then `STOP` and expects nothing sent; the worker keeps recording an opt-out too, harmlessly, since the insert ignores one already there |

## Options rejected

| Option | Why it lost |
|---|---|
| Record it in the worker, as first planned | A `STOP` queued behind an earlier message is recorded only after that message's reply has gone out, which breaks the rule that an opt-out stops replies already queued |
| The sender looks for an opt-out among the conversation's later messages before each send | The matching runs again on every send, the sender takes on the intent rules, and the opt-out still isn't recorded until its own job runs |
| Handle an opt-out's job ahead of the conversation's earlier jobs | Breaks the order the queue keeps within a conversation, for one kind of message, and still records nothing while the provider is down and the worker retries |

## Revisit when

Opt-out matching needs more than the message text, such as a model that recognises an
opt-out written as a sentence: that can't run inside the webhook's transaction, so choose
again which part records which kind of opt-out.
