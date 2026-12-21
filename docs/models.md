# Answering with a model

Optional: `make run`, `make verify` and the tests need no model; a stub replies. A model behind
any API of the OpenAI chat shape can answer instead, chosen by settings:

| Setting | What it is |
|---|---|
| `MODEL_URL` | The API's address, up to and including `/v1` |
| `MODEL_NAME` | The model's name at that API |
| `MODEL_API_KEY` | Its key, if it needs one. Read from the environment only, and sent to `MODEL_URL` only |

Only local models, run through Ollama, have been measured. A hosted API hasn't been tried yet.

## On your own computer, with Ollama

Running a model on your own computer is the only reason to install
[Ollama](https://ollama.com/download) and download a model. The suggested model is `gemma3:12b`:
an 8.2 GB download, and about 9 GB of memory while it is loaded. Of the models measured, it is the
only one that answered as it should ([the evaluation](evaluation.md)). On 8 x86-64 cores with no
GPU, its answers took 14 s at the median and up to 59 s.

```sh
ollama pull gemma3:12b
MODEL_URL=http://127.0.0.1:11434/v1 MODEL_NAME=gemma3:12b make run
```

Before anything starts, `make run` asks the model twice. The first answer may take 5 minutes, while
the model loads; the second must come within the 60 s a customer's question gets. From one run, on
2026-12-20:

```text
make run: building
make run: checking the model gemma3:12b, which can take a minute to load
make run: the replies come from the model gemma3:12b at http://127.0.0.1:11434/v1
make run: starting the fake provider on 8092, the API on 8091, and the worker

Sample conversation: a customer at +15557281003 texts Sample Brand at +15550199

  customer -> What are your hours?
             saved, and its job queued
  customer -> What are your hours?   (the provider retries the webhook)
             dropped: this message is already saved
  brand    <- We're open Monday to Friday 9 am to 6 pm, and Saturday 10 am to 4 pm. We're closed on Sunday.
              Helpful bot. Need a human? Text AGENT.
             the reply of the model gemma3:12b, sent once
  customer -> agent
             handed to a person: the conversation is now waiting
  customer -> hello? is anyone there?
             saved; the AI stays quiet while the conversation waits for a person

A second customer, at +15551232785

  customer -> please stop texting me
             held for a person: it may be an opt-out, so the AI doesn't answer

A third customer, at +15551943763

  customer -> Do you sell gift cards?
             saved; the brand's facts don't say
             handed to a person: the model gemma3:12b had no answer in the brand's facts

The provider sent 1 message in all: nothing after "agent", and nothing to the second customer.
To see who waits for a person, and why: make waiting
```

### Keep it loaded

Ollama unloads a model after 5 minutes without a request, and the next answer waits for it to load
again: 43 s for `gemma3:12b`. To keep it loaded on Linux, where Ollama runs as a systemd service,
open its settings, add `Environment="OLLAMA_KEEP_ALIVE=-1"` under `[Service]`, then restart it:

```sh
sudo systemctl edit ollama.service
sudo systemctl daemon-reload
sudo systemctl restart ollama
```

`ollama ps` then shows the model loaded `Forever`. To undo it:

```sh
sudo systemctl revert ollama.service
sudo systemctl restart ollama
```

On a Mac, with the Ollama app, run this, then quit and reopen Ollama. Unlike the Linux commands,
it hasn't been tried yet:

```sh
launchctl setenv OLLAMA_KEEP_ALIVE -1
```

### Measure a model

To measure a model, this one again or another, and add its results to
[the evaluation](evaluation.md), set `MODEL_NAME` to it:

```sh
MODEL_URL=http://127.0.0.1:11434/v1 MODEL_NAME=gemma3:12b make eval
```

`EVAL_CASES=heldout` asks ten cases kept apart from tuning instead, to confirm a model that meets
the bar.
