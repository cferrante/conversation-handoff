# Changelog

What changed for someone running the system, newest version first. The layout is
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versions follow
[Semantic Versioning](https://semver.org/).

<!-- One line an entry, under Added, Changed, Deprecated, Removed, Fixed or Security: the area in
bold, what is different for the person running it, and the pull request. Work they wouldn't
notice (refactors, tests, notes) stays out; the git log has it.

### Fixed

- **Worker:** a message that keeps failing stops after five tries instead of blocking the rest (#12)
-->

## [Unreleased]

## [0.2.0] - 2026-12-19

### Added

- **Handoff:** each conversation that waits for a person keeps since when, and every reason with its message (#3)
- **Trying it:** `make waiting` lists who waits for a person and why, longest wait first (#3)
- **Setup:** `make setup`, `make verify` and `make run` work on a Mac with an Apple chip and macOS 26, with setup steps in the README (#2)

### Changed

- **Opt-outs:** a message that may be an opt-out, such as `please stop texting me` or `OPTOUT`, waits for a person instead of getting an AI reply (#3)
- **Customer numbers:** a message from a number that isn't in E.164 format (`+15550100`) gets `422` and isn't saved (#3)
- **Upgrading:** the new version doesn't start, and changes nothing, if a stored customer number isn't in E.164 format; correct those numbers first (#3)
- **Trying it:** the sample conversation has a second customer, whose possible opt-out is held for a person (#3)

### Fixed

- **Worker:** a message that keeps failing goes to a person after five tries, about 3 to 4 minutes, instead of blocking its conversation without end (#3)
- **Replies:** a redirect from the SMS provider counts as a failed try, not as a sent message (#3)
- **Messages:** one that holds a zero byte is saved, with `�` in its place, instead of being refused each time the provider sends it (#3)
- **Trying it:** `make run` stops when it can't check a port, instead of taking the port as free, and when both services are given the same port (#2)

### Security

- **Logs:** they no longer hold the SMS provider's answer, which can repeat a customer's text (#3)

## [0.1.0] - 2026-12-15

### Added

- **Messaging:** an inbound text gets one automated reply; the same text delivered twice is answered once (#1)
- **Handoff:** a customer who sends one of the brand's handoff words, by default `agent` or `human`, waits for a person, and the AI stays quiet (#1)
- **Opt-outs:** a customer who replies `STOP`, or another of the seven opt-out words, gets nothing more from that brand (#1)
- **Trying it:** `make run` starts everything with a local stand-in for the SMS provider and plays a sample conversation (#1)
