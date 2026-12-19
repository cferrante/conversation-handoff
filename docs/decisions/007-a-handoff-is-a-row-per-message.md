# 007. A handoff is a row per message, not a reason on the conversation

Date: 2026-12-19

## Status

Accepted

Updated 2026-12-19: when the wait started is kept on the conversation, in `waiting_since`. The
rows can't give it: a conversation that was waiting before they existed has none for its start,
and its customer's next request would pass for it. The reasons stay one row per message.

## Context

A waiting conversation has only a state, so nothing says why it waits. A conversation can wait
for several reasons, and the job of a message that caused one can run again after a person has
handed the conversation back to the AI.

## Decision

Each message that sends its conversation to a person gets one row in `handoffs`, unique by
message, holding the reason and any error, saved in the transaction that moves the conversation
to `waiting`; a message that has a row is never answered by the AI and never hands off again.

## Why

| Driver | What it means for this decision |
|---|---|
| A conversation can have several reasons | A possible opt-out that arrives while the conversation already waits is kept, not lost or written over the first reason |
| Jobs are delivered at least once | Tried on 2026-12-18 against a throwaway database, with the hand-back imitated by an update: when the job of `agent` ran again, one old message took the conversation from the AI a second time. The message's row stops that |
| A reason can't be recovered later | It is saved from the first step that has reasons, before there is a page to show them |
| Later states and channels | The row links to the conversation and the message by id, so neither a state for a person replying nor a channel without phone numbers changes it |

## Cost

| Item | Cost |
|---|---|
| Money | $0 |
| Storage | One small row per message that hands off; none for other messages |
| The worker, every message | One more indexed lookup, inside the query that already reads the message; not measured |
| The worker, a message that hands off | One statement that adds the row and changes the state, instead of one that only changes the state |
| Conversations already waiting | They have no row, and the list says so. Their message can't be known for certain, so none is made up |

## Options rejected

| Option | Why it lost |
|---|---|
| A reason column on the conversation | Holds one reason, and can't say which message caused it, so it can't stop an old job |
| A reason column on the message | Most messages would leave it empty, along with the error and time beside it, and closing a handoff later would mean changing the customer's message |
| A log of every change of state | Answers more questions than are asked today, and still needs a unique row per message to stop a repeated job |

## Revisit when

A conversation has to go to a person for a reason no message caused, such as a person taking it
over or a timer.
