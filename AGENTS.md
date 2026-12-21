# Repository guide

Two-way customer messaging where an AI agent answers first and hands the conversation to a person, without losing or duplicating a message.

How work is done here: [CONTRIBUTING.md](CONTRIBUTING.md).

## Commands

- `make setup`: once per clone; needs mise. Installs the tools `mise.toml` pins, from
  `mise.lock` (a tool change: edit `mise.toml`, run
  `mise lock --platform linux-x64,macos-arm64`, commit both).
- `make verify-fast`: lint and the repo's own shell tests, `TEST_JOBS` at once (default one
  per core). Run it before each commit; it must pass.
- `make verify`: `verify-fast`, the full-history secret scan, workflow lint and any check
  `repo.mk` adds to `verify`. CI runs it; run it before a pull request. Checks this repo
  adds to `verify` are listed in their own bullet below.
- `make run` plays a sample conversation; `make waiting` then lists who waits for a person.
  `MODEL_URL` and `MODEL_NAME` choose a model to answer; with neither, a stub does. Without a
  model at hand, `go run ./cmd/fakemodel` stands in for one.
- `make eval` measures how often the chosen model answers as it should and writes
  `docs/evaluation.md`. No check runs it. Its cases are in `internal/eval/cases.json`; changing
  one after a model was measured on it is a deviation in the step's plan. `EVAL_CASES=heldout`
  asks the cases in `internal/eval/heldout.json` instead, kept for confirming a tuned model.
- This repo's own targets go in `repo.mk` (`REPO_CHECKS += <target>` adds one to
  `verify-fast`, `REPO_SHELL_FILES += <path>` lints another script); the `Makefile` holds
  only the common targets and isn't edited.

## Where things are

- `docs/roadmap.md`: milestones, every step and its status, and at most two next steps.
- `docs/steps/`: a folder per step: its spec, approved before any code, and its
  plan with checks, deviations and review outcomes.
- `docs/decisions/`: one record per decision, never renumbered.
- `docs/data-model.md`: the tables and how they link.
- `.claude/rules/`: rules for some files only: `go.md` for Go code, `migrations.md` for the
  schema's migrations.

## Invariants

<!-- Rules that must hold in this system that no hook enforces, one row each, with the test
     or review that checks it. -->

| Rule | How it is checked |
|---|---|
| Every webhook carries a valid signature; with no secret set, every one is refused | `webhook`: `TestUnsignedOrMissignedRequestsAreRefused`, `TestNoSecretRefusesEverything` |
| The webhook answers "OK" only after the message and its job are committed | `webhook`: `TestAFailedCommitAnswers5xxAndSavesNothing` |
| A message is stored once per provider message id, and gets one job | `webhook`: `TestARepeatedMessageIsStoredOnce`, `TestCopiesArrivingAtOnceAreStoredOnce` |
| A conversation's jobs are handled one at a time, in the order its messages were saved | `queue` contract suite; `worker`: `TestTwoWorkersKeepEachConversationInOrder`, `TestAnExpiredLeaseDoesNotLetASecondWorkerIn`; `webhook`: `TestASaveWaitsForAnEarlierUncommittedSaveOfTheSameConversation` |
| An opt-out is recorded before the webhook answers; after it nothing is sent to that number from any of the brand's numbers | `webhook`: `TestAnOptOutIsRecordedBeforeTheWebhookAnswers`; `sender`: `TestNothingIsSentToAnOptedOutNumberFromAnyOfTheBrandsNumbers`, `TestAnOptOutSavedWhileTheReplyIsCheckedStopsIt`; `app`: `TestAStopStopsTheReplyToAQuestionQueuedAheadOfIt` |
| The list of who waits for a person says which of them have opted out, whenever they did | `waiting`: `TestACustomerWhoOptedOutIsListedAndMarked`, `TestAnOptOutSavedDuringAHandoffIsMarked`; `app`: `TestTheWaitingListSaysWhoOptedOut` |
| A message that may be an opt-out is held for a person before the webhook answers; the AI answers neither it nor a question queued ahead of it | `webhook`: `TestAPossibleOptOutIsHeldBeforeTheWebhookAnswers`; `app`: `TestAPossibleOptOutIsNeverAnsweredByTheAI` |
| The AI never replies once a conversation is handed off | `sender`: `TestAReplyInFlightDuringAHandoffIsDropped`, `TestAReplyIsDroppedWheneverTheStateIsNotAI`; `app`: `TestADuplicateAQuestionThenAgentGetExactlyOneAIReply`, `TestARequestForAPersonStopsTheReplyToAQuestionQueuedAheadOfIt` |
| A message sends its conversation to a person at most once, with the reason saved, and the AI never answers that message | `handoff`: `TestSavingTheSameMessageAgainChangesNothing`; `conversation`: `TestAHandoffIsSavedWholeOrNotAtAll`, `TestAMessageThatHandedOffIsLeftAloneAfterwards`, `TestAQuestionThatFailedIsNotAnsweredLater` |
| Messages still unanswered get one reply together, on the newest one's turn; a reply not yet recorded is dropped once a newer message is saved, and a recorded one is sent as it was | `conversation`: `TestUnansweredMessagesAreAnsweredTogetherOnTheNewestsTurn`, `TestAnsweredMessagesAreNotGivenToTheAIAgain`, `TestARecordedReplyIsPassedOnThoughANewerMessageWaits`; `sender`: `TestAReplyIsDroppedOnceANewerMessageIsSaved`, `TestARecordedReplyIsSentThoughANewerMessageWaits`; `app`: `TestAMessageSentWhileTheAIWorks` |
| Each inbound message gets at most one reply, and once it is recorded the AI isn't asked again | `sender`: `TestARedeliveredReplyIsNotSentAgain`, `TestAFailedProviderCallIsRetriedAndSentOnce`; `conversation`: `TestARecordedReplyIsPassedOnWithoutAskingTheAIAgain` |
| A message that keeps failing is tried five times, then goes to a person with the error; a crash counts as a failure, a hand-back or an ordinary stop doesn't | `worker`: `TestAMessageThatAlwaysFailsIsGivenUpAfterItsWaits`, `TestAMessageThatCrashesTheWorkerIsGivenUpUnhandled`, `TestAnOrdinaryStopIsNotAFailure`; `queue` contract suite; `app`: `TestAMessageThatAlwaysFailsGoesToAPerson` |
| A model's answer is sent only if it names facts the brand has and quotes whole sentences of them; one that can't be accepted is a failed try, and the stub never replaces a chosen model | `ai`: `TestAnAnswerThatCantBeAcceptedIsAFailedTry`, `TestAQuoteIsOneOrMoreWholeSentencesOfANamedFact`; `app`: `TestAModelThatKeepsFailingGoesToAPerson`, `TestAChosenModelAnswersAndIsNamed` |
| A model is sent one brand's facts and no other's | `facts`: `TestABrandsFactsAreAllReadAndNoOthers`; `app`: `TestAQuestionIsAnsweredByTheModel` |
| A job's lease outlasts the model's and the provider's time limits together | `app`: `TestTheLeaseOutlastsTheModelAndTheProvider` |
| The logs never hold a message's text, a reply, or what the provider or a model's API answered | `app`: `TestAFailedSendLogsNoCustomerText`, `TestAMessageThatAlwaysFailsGoesToAPerson`, `TestAQuestionIsAnsweredByTheModel`, `TestAModelThatKeepsFailingGoesToAPerson` |
| The signing secret and the model's key come from the environment only, never a flag | `config`: `TestSecretComesFromTheEnvironmentOnly`, `TestTheModelsKeyHasNoFlag` |
| The model's key goes to its own address only, and is in no log or saved error | `ai`: `TestARedirectIsNotFollowedAndTheKeyStays`, `TestAnApisErrorKeepsItsTextApartAndLosesTheKey`; `app`: `TestAModelThatKeepsFailingGoesToAPerson` |

## Gotchas

- The Go tests need a running Postgres and a role with `CREATEDB`; each `testdb.New` call gets its
  own throwaway database from `internal/testdb`. `TEST_DATABASE_URL` sets the server
  (default: the local Unix socket, database `postgres`).
