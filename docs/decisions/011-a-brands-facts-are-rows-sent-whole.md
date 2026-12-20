# 011. A brand's facts are rows in the database, all sent with each request

Date: 2026-12-20

## Status

Accepted

## Context

The AI may answer only from what a brand has said about itself. Those facts differ by brand and
change without a release, and each answer has to be traceable to the ones it used.

## Decision

Each fact is a row in `brand_facts`, with a short name unique in its brand, and all of a brand's
facts, at most 2,000 characters, are sent to the model with each request.

## Why

| Driver | What it means for this decision |
|---|---|
| An answer must point to what it used | A row with a name can be named in the answer and checked by code ([013](013-the-model-answers-in-a-fixed-format.md)); a block of text can't |
| One brand's facts must never reach another's customers | Each row carries its brand, as every table here does, and one query by brand reads them |
| Facts change without a release | They are data, like a brand's handoff words |
| Nothing relevant should be missed | With all the facts sent, no search step can pick the wrong ones |
| A request that is too long fails silently | Measured with 22,216 characters of facts: the model's server cut the top of the list and gave no error ([012](012-a-model-is-chosen-by-settings.md)). So the total is checked before the call, and too much is an error, never a partial list |

## Cost

| Item | Cost |
|---|---|
| Money | $0; an online API may charge for the facts again with each request |
| Size | 2,000 characters is a set value, a few short paragraphs. A brand with more to say can't use the AI until facts are searched for |
| The database | One table, and one small query for each question asked of the model |
| People's time | Facts are added in the database by hand; there is no page for it |

## Options rejected

| Option | Why it lost |
|---|---|
| One text column on the brand | The simplest, but an answer can't name which part it used, and later changes such as an expiry date or a search need rows anyway |
| A file in the repo for each brand | Every change of opening hours would be a release, and customers' data would sit in the code |
| Search for the relevant facts, by words or by meaning | Needed once the facts outgrow one request. Until then it adds a part that can miss the right fact, and has to be measured too |

## Revisit when

A brand needs more than 2,000 characters, or people who don't use the database have to edit facts.
