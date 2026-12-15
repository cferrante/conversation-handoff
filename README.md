# conversation-handoff

Two-way customer messaging where an AI agent answers first and hands the conversation to a person, without losing or duplicating a message.

## Status

- **Built:** nothing usable yet.
- **In progress:** [step 001, thin path](docs/steps/001-thin-path/): one inbound text to one
  reply, with no lost message, no duplicate reply and no AI reply after a handoff.
- **Planned:** the milestones in [docs/roadmap.md](docs/roadmap.md).

## Getting started

### Once per machine

You need [mise](https://mise.jdx.dev) and PostgreSQL. The tests reach Postgres over the local
socket as your user, so give that user a role that can create databases:

```sh
sudo apt install postgresql
sudo -u postgres createuser --createdb "$USER"
```

### Once per clone

```sh
make setup
```

It installs the pinned tools, Go included, and ends with `setup: done`.

### Check everything

```sh
make verify
```

It ends with `verify: all checks passed`.

### More

- How work is done here: [CONTRIBUTING.md](CONTRIBUTING.md)
- Milestones and steps: [docs/roadmap.md](docs/roadmap.md)
