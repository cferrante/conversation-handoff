# 014. Unanswered messages get one reply together

Date: 2026-12-20

## Status

Accepted

Updated 2026-12-21: the first reason in "Why" said the model is told that later messages can
correct earlier ones. Its instructions don't say that; they say to answer what the customer asked
last. The reason now says what the model is told.

## Context

People often send one thought as several texts, and the last can correct or complete the first:
"Can I return this?", then "sorry, I meant exchange". A model takes seconds to answer, so the next
text often arrives while it works. Answering each message alone gives replies the customer no
longer wants.

## Decision

Only the newest message of a conversation is answered, with every message still unanswered passed
to the model in order, and a reply not yet recorded for sending is dropped when a newer message has
been saved.

## Why

| Driver | What it means for this decision |
|---|---|
| The last message can change what was asked | The model sees the whole group, each message apart and in order, and is told to answer what the customer asked last |
| A request for a person should stop the AI | The word rules still run first, on each message's own turn. Today `agent`, sent while an earlier question is with the model, waits behind it and the question is answered first. Now that answer is dropped, and then `agent` hands off |
| Nothing new has to be kept in step | A message is unanswered if it was saved after the last one that got a reply or went to a person. The tables already say so |
| The last check can't be slipped past | Saving a message and recording a reply both lock the conversation's row, so the sender either sees the newer message or recorded the reply before it was saved |
| A reply the provider may already have isn't taken back | One that is recorded but unconfirmed is sent again as it was, whatever has arrived since |

### Left for a later step: the conversation's history

The model sees unanswered messages only. Messages that were already answered, and the replies to
them, aren't sent to it. "And on Sunday?", texted after a reply about opening hours, is read alone
and may go to a person. History is a later step because it needs its own limits on size and age,
makes each request longer and so slower, and has to be measured with its own cases.

## Cost

| Item | Cost |
|---|---|
| Money | $0 with a local model. With an online API, a dropped reply has still been paid for |
| Model time | Each dropped reply is a wasted call |
| The customer's wait | Someone who keeps texting gets no reply until they pause for as long as the model takes. There is no upper limit |
| Failures | A newer message starts with its own five tries, so a group can take longer to reach a person |
| The person who takes over | The handoff names only the newest message as its cause, though the earlier ones may hold the question |
| The database | One more lookup before the model is asked and one before sending; not measured |

## Options rejected

| Option | Why it lost |
|---|---|
| Answer each message alone, in order | Sends answers to questions the customer has taken back, and hands off texts that only make sense with the one before |
| Answer only the newest message and ignore the rest | Loses a first question that the second didn't replace |
| Wait a few seconds for more texts before asking | Delays every reply, and any length chosen is too short for some and too long for most |
| Stop the model's call when a newer message arrives | Saves some model time, but the worker would have to watch for messages while it waits. The check before sending gives the customer the same result |
| Send the whole conversation each time | The history, above |

## Revisit when

Customers are seen waiting because they keep texting, follow-ups to answered messages make up many
of the handoffs, or a person can hand a conversation back to the AI: then the messages they dealt
with must not count as unanswered.
