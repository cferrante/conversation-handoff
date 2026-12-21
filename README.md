# conversation-handoff

Two-way customer messaging where an AI agent answers first and hands the conversation to a person, without losing or duplicating a message.

## Status

Works today, on Linux and Apple-chip Macs: one inbound text gets one reply, with opt-outs. A
customer who asks for a person, may be opting out, or whose message keeps failing is held for a
person, with the reason. `make run` plays a sample conversation. A stub replies unless a model is
chosen, which then answers from the brand's facts or hands the conversation to a person; how often
a model answers as it should is measured in [docs/evaluation.md](docs/evaluation.md). Not real yet: the SMS provider is a local fake, and there is no page for the person who takes over.

What is done, in progress and next: [docs/roadmap.md](docs/roadmap.md).

## Getting started

### Once per machine

You need [mise](https://mise.jdx.dev) and PostgreSQL. The tests reach Postgres over the local
socket as your user, with a role that can create databases. On Linux:

```sh
sudo apt install postgresql
sudo -u postgres createuser --createdb "$USER"
```

On a Mac with an Apple chip and macOS 26 (add the `export` line to `~/.zshrc` to keep it):

```sh
brew install make bash jq postgresql@18
export PATH="$(brew --prefix)/opt/postgresql@18/bin:$(brew --prefix)/opt/make/libexec/gnubin:$(brew --prefix)/bin:$PATH"
brew services start postgresql@18
```

### Once per clone

```sh
make setup
```

It installs the pinned tools, Go included, and ends with `setup: done`.

### Try it yourself

```sh
make run
```

It builds and starts the fake SMS provider, the API and the worker, plays a short
conversation against them, prints it, then stops everything it started. The first run
creates the database `conversation_handoff`; later runs reuse it. From one run:

```text
make run: created the database conversation_handoff
make run: building
make run: the replies come from a stub, not a model: every message gets the same reply (MODEL_URL and MODEL_NAME choose a model)
make run: starting the fake provider on 8092, the API on 8091, and the worker

Sample conversation: a customer at +15551383827 texts Sample Brand at +15550199

  customer -> What are your hours?
             saved, and its job queued
  customer -> What are your hours?   (the provider retries the webhook)
             dropped: this message is already saved
  brand    <- Thanks for your message. This is the automated assistant; a person can help if you reply AGENT.
             a stub's reply, sent once
  customer -> agent
             handed to a person: the conversation is now waiting
  customer -> hello? is anyone there?
             saved; the AI stays quiet while the conversation waits for a person

A second customer, at +15551383828

  customer -> please stop texting me
             held for a person: it may be an opt-out, so the AI doesn't answer

The provider sent 1 message in all: nothing after "agent", and nothing to the second customer.
To see who waits for a person, and why: make waiting
```

Then list who waits for a person. After one run:

```text
$ make waiting
2 conversations wait for a person, the longest wait first.

1. +15551383827, Sample Brand, waiting since 2026-12-19 14:55
   2026-12-19 14:55  asked for a person: "agent"
2. +15551383828, Sample Brand, waiting since 2026-12-19 14:55
   2026-12-19 14:55  may be an opt-out: "please stop texting me"
```

The settings, each an environment variable:

| Setting | Default |
|---|---|
| `API_PORT` | `8091` |
| `FAKE_PROVIDER_PORT` | `8092` |
| `DATABASE_URL` | `dbname=conversation_handoff`, over the local socket; `make waiting` reads it too |
| `MODEL_URL`, `MODEL_NAME`, `MODEL_API_KEY` | None: a stub replies. They choose a model, below |

If Go or PostgreSQL is missing or Postgres isn't running, `make run` stops and names the
command that fixes it.

### Answer with a model

Optional: everything above works without a model, and the stub replies. A model behind any API of
the OpenAI chat shape can answer instead; `MODEL_URL` and `MODEL_NAME` choose it, and
`MODEL_API_KEY` holds its key if it needs one. To run one on your own computer, the suggested model
is `gemma3:12b`, an 8.2 GB download: how to install it, keep it loaded and measure it is in
[docs/models.md](docs/models.md), and how each model measured is in
[docs/evaluation.md](docs/evaluation.md).

### Check everything

```sh
make verify
```

It ends with `verify: all checks passed`. A pull request runs it on Linux, and on a Mac unless
only documents changed; both must pass before a merge.

### More

- How work is done here: [CONTRIBUTING.md](CONTRIBUTING.md)
- Milestones and steps: [docs/roadmap.md](docs/roadmap.md)
