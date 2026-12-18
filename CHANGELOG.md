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

## [0.1.0] - 2026-12-15

### Added

- **Messaging:** an inbound text gets one automated reply; the same text delivered twice is answered once (#1)
- **Handoff:** a customer who sends one of the brand's handoff words, by default `agent` or `human`, waits for a person, and the AI stays quiet (#1)
- **Opt-outs:** a customer who replies `STOP`, or another of the seven opt-out words, gets nothing more from that brand (#1)
- **Trying it:** `make run` starts everything with a local stand-in for the SMS provider and plays a sample conversation (#1)
