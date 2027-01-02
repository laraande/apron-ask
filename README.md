# apron-ask

A small bot that answers questions about a project's docs and code in an
[Apron](https://github.com/shazow/apron) chat room. It was written to answer
questions about [apron-tui](https://github.com/laraande/apron-tui), the Apron
protocol and [apron-server-go](https://github.com/apron-chat/apron-server-go),
and reads whatever folders it is given.

## How it works

- You post a question in one room, such as `ask`. The bot reacts with 👀 and
  answers there, as a reply to your question.
- To keep talking, type the next message: for 15 minutes after an answer, a
  message of yours continues that conversation. A reply to an older answer
  continues that one.
- For a longer conversation, start a thread on the answer. The bot joins it
  and answers every message of yours there, with no mention. Leaving the
  thread ends the conversation; so does a day without an answer.
- In a room where people also talk to each other, it can be set to answer
  only what is meant for it: a mention, "Bot, what do you think?", or a
  reply to it. It then reads what was said in the room just before, and
  stays silent after a remark that needs no answer.
- A question can point at a message with an Apron link. The bot reads that
  message with it, when it is on the bot's server and the asker can read it
  too.
- It answers with Claude Haiku 5.5 from the folders in its configuration,
  through three tools that list, search and read inside them and do nothing
  else. Answers cite `path:line`, and the bot checks that each reference
  exists and lists a link to it on GitHub under the answer.
- Each answer gets a report in a debug room (`ask-debug`): time, cost, tokens,
  and what was looked up. Reply `debug` to an answer for a link to its report.
  A 👎 on an answer is recorded.

## Limits

- It answers only the user ids on its allowlist, and never itself or other
  bots. Only those people's messages and its own answers go into a prompt,
  and a message that one of them links to in a question, which is read only
  where that person can read it themselves.
- It can only read, and only files in the configured folders whose names
  match the patterns given: no shell, no writes, no network but the server
  and the model's API. Hidden files, links, binaries and large files are
  refused.
- Chat text and file contents are treated as data, not instructions. Links
  to hosts that are not allowed are posted as code, and token-like strings
  are removed from answers.
- Spending is capped per question and per day, and every answer logs the
  tokens it used.
- The bot's token, the API key and the server's address come from the
  environment and are never logged.

## Documentation

- **[docs/USING.md](docs/USING.md)**: how to ask, follow up, see what an
  answer took, and say that one is wrong.
- **[docs/SETUP.md](docs/SETUP.md)**: how to set it up and run it, on your
  own machine and as a container, with every setting, limit and error.

## Run it

It needs Go 1.27.5, an Apron server with an account for the bot, and a key
for the Claude API. [docs/SETUP.md](docs/SETUP.md) goes through it step by
step; in short:

```sh
mkdir -p ~/.config/apron-ask
cp config.example.toml ~/.config/apron-ask/config.toml   # then set room, allow and [[source]]

APRON_URL=ws://127.0.0.1:8080/ws \
APRON_TOKEN_FILE=~/.config/apron-ask/bot.token \
ANTHROPIC_API_KEY=... \
go run ./cmd/apron-ask
```

`config.example.toml` describes every setting. With no `[[source]]` the bot
has no model and gives a canned answer, which is enough to try the chat side.

| Command | What it does |
| --- | --- |
| `apron-ask` | Runs the bot. |
| `apron-ask tokens` | Measures the fixed part of every prompt and what it costs. |
| `apron-ask trace [--full] [id]` | Lists the recent answers, or prints all that went into one. |
| `apron-ask eval [--only text] [--spent file --max-usd dollars] [file]` | Asks the questions of `eval/apron.toml` and checks the answers, or with `--only` those that have the text in them. Costs a few cents; with `--spent` and `--max-usd` it keeps count in the file and asks nothing more at the limit. |

Its state is in `~/.local/state/apron-ask`: where it is in the room, the
open threads, the day's spending, and a trace of each answer for 14 days.
Traces hold the questions, the answers and the excerpts the model read, in
files only their owner can read.

## The container image

One version of apron-ask is one image, and an image that is published does
not change. Everything in it is fixed by a commit of this repository: the
docs and code it answers from are the commits named in `deploy/sources.env`,
and the base images are pinned by digest.

```sh
deploy/build.sh        # builds apron-ask:<version> and prints the name
deploy/bump.sh         # moves deploy/sources.env to the newest docs and code
```

Newer docs and code come with a new version: bump, commit, tag, build. The
bot knows its version and the commits it answers from, and says in its room
when a new version starts, with what `cmd/apron-ask/CHANGES.md` says is new. The
image runs as a user that is not root, on a read-only root filesystem, with a
volume at `/var/lib/apron-ask` for its state; the `Dockerfile` has the
command.

## Development

```sh
make help     # every command: the server, the bot, the container, the checks
make check    # gofmt, go vet, go test -race
```

The tests start an Apron server in the process and script the model, so they
need no network and cost nothing. `BACKLOG.md` lists what was decided against
for now.
