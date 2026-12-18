# Roadmap

Where the work stands. Each milestone is an outcome; only the current one is broken into
steps. Each step has a folder in [steps/](steps/) holding its plan and, when it builds
something, the spec approved before any code. This page and the step folders must agree; review checks them.

## Milestones

| # | Milestone | Outcome | Status |
|---|---|---|---|
| M1 | Thin path | One inbound text reaches one reply with no lost message, no duplicate reply and no AI reply after a handoff, runnable from a fresh clone | Done |
| M2 | Safe failure | A message the system can't handle reaches a person with the reason, instead of being retried forever; it runs from a fresh clone on Linux or an Apple-chip Mac | In progress |
| M3 | Measured answers | Customers get answers drawn only from the brand's own facts, or a person; how often that is right is measured and published | Not started |
| M4 | A person answers | A person sees who is waiting and why, replies, and hands the conversation back to the AI | Not started |

## Steps

| Step | Milestone | Title | Status |
|---|---|---|---|
| 001 | M1 | [Thin path](steps/001-thin-path/) | Done |
| 002 | M2 | [Mac support](steps/002-mac-support/) | In progress |

## Next

- **003 (M2):** a message that keeps failing, or that may be an opt-out written in a sentence,
  moves its conversation to a person with the reason saved.
- **004 (M3):** customers get answers drawn only from the brand's own facts, or a person, and
  how often that is right is measured.
