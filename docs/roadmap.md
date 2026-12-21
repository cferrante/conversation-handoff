# Roadmap

Where the work stands. Each milestone is an outcome; only the current one is broken into
steps. Each step has a folder in [steps/](steps/) holding its plan and, when it builds
something, the spec approved before any code. This page and the step folders must agree; review checks them.

## Milestones

| # | Milestone | Outcome | Status |
|---|---|---|---|
| M1 | Thin path | One inbound text reaches one reply with no lost message, no duplicate reply and no AI reply after a handoff, runnable from a fresh clone | Done |
| M2 | Safe failure | A message the system can't handle reaches a person with the reason, instead of being retried forever; it runs from a fresh clone on Linux or an Apple-chip Mac | Done |
| M3 | Measured answers | Customers get answers drawn only from the brand's own facts, or a person; how often that is right is measured and published | In progress |
| M4 | A person answers | A person sees who is waiting and why, replies, and closes the conversation, so the AI answers the customer's next message | Not started |
| M5 | Ready for real traffic | A hosted model answers customers, measured as the local ones are, under terms on customer data that were checked before any was sent | Not started |

## Steps

| Step | Milestone | Title | Status |
|---|---|---|---|
| 001 | M1 | [Thin path](steps/001-thin-path/) | Done |
| 002 | M2 | [Mac support](steps/002-mac-support/) | Done |
| 003 | M2 | [Failures reach a person](steps/003-failures-reach-a-person/) | Done |
| 004 | M3 | [Measured answers](steps/004-measured-answers/) | In progress |

## Next

- **005 (M4):** a person sees who is waiting and why, replies, and closes the conversation, so the
  AI answers the customer's next message.
- **006 (M5):** a hosted model's answers are measured on a free tier: the evaluation keeps within the
  API's rate limits, and the provider's terms on customer data are checked before any is sent.
