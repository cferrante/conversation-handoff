# 008. Hold a possible opt-out for a person when the message is saved

Date: 2026-12-19

## Status

Accepted

Updated 2026-12-19: `optout` and `stopall`, written as one word, are held too. They aren't added to
the seven words that opt a customer out, which come from the order and stay as they are.

## Context

"Please stop texting me" isn't one of the seven opt-out words alone, so the AI answers it. The
same words appear in ordinary questions ("when do you stop serving?"), so matching a word can't
tell which was meant.

## Decision

A message that contains an opt-out word as whole words, without being only that word, moves its
conversation to a person in the transaction that saves it, and isn't recorded as an opt-out.

This changes [005](005-record-opt-outs-when-the-message-is-saved.md) in part: that record left
every handoff to the worker. Handoff words stay there.

## Why

| Driver | What it means for this decision |
|---|---|
| Writing to someone who asked to stop is the worse mistake | When in doubt the AI stays quiet and a person decides |
| Replies queued ahead of it must stop too | The same reason as 005: handled by the worker, the message would wait behind earlier jobs whose replies would still go out |
| The rule needs only the message's text | It runs in the webhook's transaction, with no query for an ordinary message |

## Cost

| Item | Cost |
|---|---|
| Money | $0 |
| People's time | Ordinary messages that hold one of the words also wait for a person: "cancel my order", "by the end of the day". How often isn't measured; there is no real traffic to measure |
| The customer | A question already queued gets no AI reply, and nothing tells the customer that a person has the conversation |
| Missed opt-outs | One that uses none of the words ("don't text me again") is still answered by the AI |

## Options rejected

| Option | Why it lost |
|---|---|
| Record it as an opt-out | The brand could no longer write to a customer who only asked about closing time or a cancelled order |
| Hold it in the worker, with the handoff words | Replies to messages queued ahead of it would still be sent |
| A longer list of phrases ("stop texting", "stop messaging") | Misses every wording not on the list, and each miss is a message to someone who asked to stop |
| Ask a model | There is none yet, and its call can't run inside the webhook's transaction |

## Revisit when

There is a model that can be measured on telling the two apart, or ordinary messages make up
most of the possible opt-outs people see.
