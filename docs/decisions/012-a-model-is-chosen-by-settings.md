# 012. A model is chosen by settings, and the stub never stands in for it

Date: 2026-12-20

## Status

Accepted

Updated 2026-12-20: the evaluation's results are in [evaluation.md](../evaluation.md). On the
same machine, only `gemma3:12b` (8.2 GB) met the bar, with a median answer of 13.9 s. `qwen3:4b`
and `qwen3:8b` couldn't be scored: they reason before answering, and took longer than the 60 s
limit; asked through the API not to, `qwen3:4b` wrote its reasoning into its reply instead. A
model is also unloaded after 5 minutes without a request, so the next answer includes loading it
again: 43 s for `gemma3:12b`. Serving customers from a local model needs it kept loaded, by the
model server's setting or a request when the worker starts; a hosted API keeps its models loaded
itself.

## Context

Customers need real answers, which takes a language model. But a model is a download of several
GB or a service that may charge, its speed depends on the machine, and it can be absent or fail.
The checks and the sample conversation have to work for someone who has none.

## Decision

`MODEL_URL` and `MODEL_NAME` turn on a model behind any API of the OpenAI chat shape; with neither
set the stub replies, and when a chosen model fails the message goes to a person, never to the stub.

## Why

| Driver | What it means for this decision |
|---|---|
| A fresh clone must work with nothing more to install | The stub is the default, so `make setup`, `make verify` and `make run` need no model, and CI has none |
| Everyone should know what answered | Nothing is found or swapped automatically. `make run` names the model, or says the replies are from a stub |
| A canned reply isn't an answer | If the stub stepped in for a failing model, its text would pass as the model's. A failing message already has a way to a person ([009](009-a-failing-message-goes-to-a-person.md)) |
| Models change faster than this code | Trying another one, local or online, is a change of settings, not of code |
| Speed depends on the machine | No model is fixed in the code. The README suggests one, chosen by the evaluation: first by its bar, then by speed among the models that meet it |

### Models measured

These readings set the time and size limits in
[the step's spec](../steps/004-measured-answers/spec.md). Another machine gives other times. Taken
on 2026-12-20 with Ollama 0.33.3 on 8 x86-64 cores, no GPU. Each model got the same four short
facts and the same questions, eight at most, each asked once a run.

| Model | Download | First answer | Later answers | Tokens read, written | Answered or handed off as it should | Within 60 s |
|---|---|---|---|---|---|---|
| `granite4:micro` | 2.1 GB | 11.8 s | 1.5 to 4.8 s | 197 to 205, 21 to 56 | 7 of 8; the miss made up that the store sells gift cards, naming no fact, which the format check refuses | Yes |
| `llama3.2:3b` | 2.0 GB | 10.4 s | 1.1 to 6.9 s | 209 to 217, 18 to 59 | 6 of 8; two handoffs the facts could have answered, and one right answer naming a fact that doesn't exist, which the check refuses | Yes |
| `llama3.1` (8B), asked twice | 4.9 GB | 21.1 and 28.3 s | 2.2 to 3.9 s | 199 to 207, 18 to 49 | 6 of 8 both times; two handoffs the facts could have answered | Yes |
| `qwen3:4b`, which reasons first | 2.5 GB | 54.4 s | 32.1 to 82.5 s | 203 to 213, 333 to 560 | 7 of 7, but one wrote a fact's name wrongly, which the check refuses | No |

Tokens are for each question, reasoning included. Each model counts the same text a little
differently.

Too many facts, tried with `llama3.1` on the same machine: a list of 331 made-up facts, 22,216
characters, sent whole with each of two questions.

| Question | Where its answer is in the list of 331 made-up facts | Time | Tokens read | Result |
|---|---|---|---|---|
| "What is the parking code?" | At the top | 123.4 s | 2,050 | Wrong: it said it had no such information. Ollama had cut the top of the list, without an error |
| "Which shelf is item 329 on?" | At the bottom | 94.1 s | 2,050 | Right |

Eight questions are enough to set limits, not to choose the model to suggest. The evaluation does
that, and its results, with those of any later model, go in `docs/evaluation.md`, not here.

## Cost

| Item | Cost |
|---|---|
| Money | $0 with the stub or a local model. An online API may charge for each request; none is used here |
| Download | None by default. A local model is several GB: the sizes are in the table above |
| A model outage | Each message is tried five times, then its conversation goes to a person and stays there |
| People's time | Whoever wants real answers installs a model, or gets a key, and sets two settings |
| One API shape | What a particular API offers beyond the common shape isn't used. Two APIs of the same shape can still differ in details, such as how strictly they keep to a format, so the code checks every answer |

## Options rejected

| Option | Why it lost |
|---|---|
| A real model as the default | Every clone and CI run would need a download or a key, and the checks would give different results from run to run |
| Find a local model automatically | Two people would see different results without knowing why |
| Fall back to the stub when the model fails | Hides the failure from everyone, the customer included |
| One vendor's own library | Ties the code to that vendor and adds a dependency, for one kind of request that the standard library can make |
| Download a model from a script | Several GB that nobody asked for |

## Revisit when

A model worth using can't be reached through this API shape, or one brand needs a different model
from another: then the choice moves from settings to the brand's data.

Before the first request to an API that charges: agree a spending cap, first as a limit on the
API's account, then in the code if that isn't enough. The tokens in the evaluation's results and
the worker's log, with that API's prices on the day, give the estimate to set it from. A reached
cap fails like an outage, so those messages go to a person.

Outages or a reached cap send more conversations to people than they can answer: then consider a
second real model as a fallback. It has to meet the same evaluation bar, and each reply has to
record which model wrote it.
