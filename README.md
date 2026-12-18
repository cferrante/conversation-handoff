# conversation-handoff

Two-way customer messaging where an AI agent answers first and hands the conversation to a person, without losing or duplicating a message.

## Status

- **Built:** [step 001, thin path](docs/steps/001-thin-path/): one inbound text to one
  reply, with no lost message, no duplicate reply and no AI reply after a handoff, behind a
  signed webhook, with opt-outs and a handoff to a person. The SMS provider is a local fake
  and the AI a stub; `make run` plays a sample conversation.
- **Built:** [step 002, Mac support](docs/steps/002-mac-support/): the same setup and checks on
  an Apple-chip Mac.
- **In progress:** nothing yet; step 003 is next.
- **Planned:** the next steps and milestones in [docs/roadmap.md](docs/roadmap.md).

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
make run: starting the fake provider on 8092, the API on 8091, and the worker

Sample conversation: a customer at +15551383827 texts Sample Brand at +15550199

  customer -> What are your hours?
             saved, and its job queued
  customer -> What are your hours?   (the provider retries the webhook)
             dropped: this message is already saved
  brand    <- Thanks for your message. This is the automated assistant; a person can help if you reply AGENT.
             the AI's reply, sent once
  customer -> agent
             handed to a person: the conversation is now waiting
  customer -> hello? is anyone there?
             saved; the AI stays quiet while the conversation waits for a person

The provider sent 1 message in all, and nothing after "agent".
```

The settings, each an environment variable:

| Setting | Default |
|---|---|
| `API_PORT` | `8091` |
| `FAKE_PROVIDER_PORT` | `8092` |
| `DATABASE_URL` | `dbname=conversation_handoff`, over the local socket |

If Go or PostgreSQL is missing or Postgres isn't running, `make run` stops and names the
command that fixes it.

### Check everything

```sh
make verify
```

It ends with `verify: all checks passed`. A pull request runs it on Linux, and on a Mac unless
only documents changed; both must pass before a merge.

### More

- How work is done here: [CONTRIBUTING.md](CONTRIBUTING.md)
- Milestones and steps: [docs/roadmap.md](docs/roadmap.md)
