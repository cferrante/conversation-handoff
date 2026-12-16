# 001. Go for the services

Date: 2026-12-15

## Status

Accepted

## Decision

The webhook API, worker, sender and fake SMS provider are written in Go.

## Why

| Driver | What it means for this decision |
|---|---|
| Few moving parts | Each service builds to one static binary; nothing to install beside it at run time |
| Concurrency is the hard part | Two workers, leases and locks are tested in-process with goroutines and the race detector (`go test -race`) |
| Run from a fresh clone | `make run` needs only the Go toolchain and Postgres; no interpreter, virtual environment or package manager step |
| Small dependency surface | HTTP, HMAC signing, JSON and testing come from the standard library; the modules are a Postgres driver and a UUID library, for ids made in Go |
| No ecosystem pull elsewhere | Nothing in this system needs a library only another language has; the AI is a stub behind an interface |

## Cost

| Item | Cost |
|---|---|
| Money | $0: the Go toolchain is open source |
| Install | `make setup` installs the pinned Go 1.27.1 once per clone, through mise |
| People's time | None beyond writing the code; no second language to keep up |

## Options rejected

| Option | Why it lost |
|---|---|
| Python | Needs an interpreter and a virtual environment on every machine that runs it; weaker tooling for testing concurrent code; this system needs no library that only Python has |
| Rust | Stronger guarantees, but slower to build and to write for a service whose risk is in the database, not in memory safety |
| TypeScript on Node.js | A runtime and a package tree to install; a larger dependency surface for the same work |

## Revisit when

A part needs a library only another ecosystem has (for example, self-hosted model inference
beside the worker), in which case that part alone is written in that language behind its
interface.
