# 013. The model answers in a fixed format and names its facts, or hands off

Date: 2026-12-20

## Status

Accepted

Updated 2026-12-20: the format sent to the model must not list the names that exist. Held to a list,
`llama3.2:3b` put real names on an invented "Yes, we sell gift cards", which the check then accepted;
left free, it named `gift cards`, which the check refuses. `granite4:micro` named real facts for the
same invented answer both ways, so this check catches some made-up answers, not all.

Updated 2026-12-20: an answer must also quote the fact that answers the question, or it is refused.
Naming a real fact wasn't enough: "Closed on Sunday" was accepted as the answer to "Are you open on
New Year's Day?". The quote raised one model's score and lowered two: it refuses invented answers,
but also right ones a model quoted badly. A refused answer is tried again and then goes to a person;
an invented one reaches the customer. Each number is how many of the
[evaluation](../evaluation.md)'s 28 cases a model passed. A case is one customer's message or
messages and the result they should get, asked three times; it passes only if all three runs are
right:

| Model | Without a quote | With a quote |
|---|---|---|
| `llama3.1` | 23 | 26 |
| `granite4:micro` | 24 | 23 |
| `llama3.2:3b` | 23 | 17 |

Updated 2026-12-21: the quote must be one or more whole sentences of a fact the answer names. Until
then any text of a named fact passed, even one letter, so a made-up reply could still get through.
`gemma3:12b` was measured again: 28 of 28 cases and 10 of 10 held out, and the rule refused none of
its answers.

## Context

A model returns text, and text alone doesn't say whether it came from the brand's facts, is a
guess, or means "I don't know". The system has to decide, by code, whether to send it.

## Decision

The model must return either an answer that names the facts it used or a handoff, in a fixed JSON
format; a handoff goes to a person at once, and anything the code can't accept is a failed try and
is never sent.

## Why

| Driver | What it means for this decision |
|---|---|
| A made-up answer is the worst result | An answer that names no fact, or one the brand doesn't have, is refused. Of 39 answers from four models on 2026-12-20, this would have refused 3, one of them an invented "Yes, we do sell gift cards" |
| Having no answer must be a real choice | A handoff is one of two allowed results, not a phrase to look for in a reply. It is a signal to the code; the customer is sent nothing |
| The check must give the same result each time | It compares names, lengths and quoted sentences, so it can be tested without a model |
| One way to fail | An unreadable answer is treated like an outage: five tries, then a person ([009](009-a-failing-message-goes-to-a-person.md)) |
| A customer may try to steer the model | The model can only answer that customer or hand off. It can't change anything or see another brand's facts |

## Cost

| Item | Cost |
|---|---|
| Money | $0 |
| What it doesn't catch | An answer that quotes a real fact but gets it wrong still reaches the customer. Only the evaluation shows how often that happens |
| Good answers refused | Two of the 3 refused were right but named their fact wrongly |
| Time | A model that makes the same mistake on every try holds its conversation for the tries and 3 min 20 s of waits before a person has it |
| Models | One that can't keep to a format can't be used |

## Options rejected

| Option | Why it lost |
|---|---|
| Plain text, with a phrase that means "hand off" | A phrase can be missed or turn up in a real answer, and nothing says which facts were used |
| A second model that checks the first | Doubles the time of each reply, and is another model whose mistakes have to be measured |
| Hand off at once when the answer can't be accepted | Faster, but a person gets a message that a second try might have answered |
| Correct small mistakes, such as a fact's name in brackets | Each correction is a guess at what was meant. Better instructions are tried first, and the evaluation shows whether they are enough |

## Revisit when

The evaluation, or real use, shows wrong answers that name a real fact, or many messages that fail
all five tries because of their format.
