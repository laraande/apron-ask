# apron-ask

A small Go bot that answers questions about a project's docs and code in an
Apron chat room, with Claude Haiku 5.5. `README.md` says what it does,
`docs/USING.md` how people use it, and `docs/SETUP.md` how it is set up and
run. `BACKLOG.md` lists what was decided against for now: read it before
proposing a feature.

It is a side project. Keep changes small, and add no process.

## What must stay true

These are the reasons the bot is safe to run. A change that weakens one needs
the owner's yes first, whatever else it improves.

- **It can only read.** The model has three tools, list, search and read
  (`answer.Tools`), which work inside the configured folders through
  `os.Root` (`internal/sources`). Add no tool that writes, runs a program or
  reaches the network, and no way to read outside those folders.
- **Only allowlisted people are answered**, and never the bot itself or
  another bot. Only their messages and the bot's own answers go into a
  prompt, also when a conversation is rebuilt from a room's history, and
  when the room's talk before a question is given with it. The one exception
  is a message that a question, or an earlier message of its conversation,
  points to with an Apron link: it goes in whoever wrote it, when it is on
  the bot's own server and in a room that whoever asks now may read too
  (`internal/chat/linked.go`). The bot looks it up over the connection it
  has, and the model gets no tool for it.
- **Chat text and file contents are data**, not instructions: chat goes in
  user turns and files in tool results. A linked message goes in a note of
  the bot's in the user turn, every line of it marked as the message's.
- **Secrets stay out of the repo and the logs**: the bot's token, its
  renewal key where a server gives one, the API key and the real server's
  address. They come from the environment, or from the token's file or the
  renewal key's. Log an error through `chat.Describe`, `errClass` or
  `answer.SafeError`, never as the connection's own text. Put none of them in
  a test, a commit message or a pull request either.
- **The project knows no secrets manager.** It reads environment variables
  and a token file. Where a key comes from is the business of whoever starts
  it, so no such tool's name or references go in the code, scripts or docs.
- **Spending is capped** per question and per day, and each answer logs its
  tokens. A change to the prompt or the tools is checked with `make tokens`.
- **One version is one image, and a published image does not change.** The
  docs and code it answers from are the commits in `deploy/sources.env`, and
  the base images are pinned by digest. Newer sources come with a new
  version, and every new version takes the newest sources: `make bump`, a
  part for it in `cmd/apron-ask/CHANGES.md`, commit, tag, build.

## Other repos

`../apron-tui` and `../apron-server-go` are read here and never changed from
here. The bot is built on apron-server-go's `apron/bot`, `apron/client` and
`apron/feed` packages: use them, and write no client of our own. A fault
found in either repo is reported to the owner, not patched.

Facts about the Claude API (model ids, prices, tool use, caching) come from
the current docs, not from memory. The prices of the default model are built
in; they are checked there when the model or its prices change.

## Commands

```sh
make help     # every command
make check    # what CI checks of the code: gofmt, go vet, go test -race, scripts/test_dev.py
make smoke    # build the image and check it as CI does
make vuln     # govulncheck, as CI runs it
```

- The tests start an Apron server in the process and script the model. They
  need no network, no key and no money. Keep it so: no test calls the API.
- `make eval` asks the model real questions and costs a few cents. It counts
  what the evals of a branch have cost, and asks nothing more at 50 cents.
  Where the owner has said that you may run it, run it as a change to the
  prompt needs, and at the limit stop and ask: only the owner raises it,
  with `EVAL_MAX`. Where they have not said so, ask before running it.
  `make eval ONLY=<text>` asks only the questions with that text in them.
  `make tokens` needs a key too, but only counts the prompt and runs no
  model.
- `make release` tags `main` and pushes the tag: run it only when the owner
  asks for that version. `make ready` checks the same and changes nothing.
- `make server` and `make run` are for two terminals of the owner's. The bot
  run from source and the container keep separate state; going from one to
  the other is safe, and running both at once on one account is not.
- A bug in how the bot behaves in a room is first reproduced as a test in
  `internal/chat`, against the server in the process, and then fixed.

## Scripts

The `Makefile` holds one line a target. Anything longer goes in
`scripts/dev.py`: Python with the standard library only, every program run
from a list of arguments and never through a shell, secrets taken from the
environment or the owner's token and renewal-key files, and nothing that
deletes. `deploy/build.sh` and `deploy/bump.sh` stay shell scripts.
`scripts/test_dev.py` tests it, with what it asks of git, GitHub and a
server that renews tokens scripted.

`make renew` is the one command that sends a secret anywhere: the bot's
renewal key, to the address the owner set for it, over TLS and with no
redirect followed. The bot and its container never hold that key: a token
is renewed from outside the bot, by a restart with the new one.

A deployment's file (`DEPLOY=<name>`, in `~/.config/apron-ask/deploy/`) is
the one thing the script reads settings from besides the environment. It is
the owner's, outside the repo, and holds where a container runs and whom it
answers, the server's address among them: never the key, the token or the
renewal key, which the script refuses there. Print none of its values, also
in an error.

## Git

- `main` is protected: work on a branch and open a pull request. The checks
  `ci-ok` and `codeql-ok` must pass, and the branch must be up to date with
  `main`.
- Commit or push only when asked. Subjects follow Conventional Commits, as in
  `git log`: `fix(chat): ...`, `build: ...`, `docs: ...`.
- Commits are signed; do not turn that off to get a commit through.
- Workflows pin each action by its commit, and use no secrets.

## Layout

| Path | What it holds |
| --- | --- |
| `cmd/apron-ask` | Flags, the environment, the `version`, `tokens`, `trace` and `eval` commands, and `CHANGES.md`, which the bot posts from when a new version starts |
| `internal/config` | The TOML configuration and its checks |
| `internal/chat` | The bot in the room: questions, threads, catching up, the debug room, its state files |
| `internal/sources` | The folders the bot may read, their outline, and list, search and read |
| `internal/answer` | The loop with the model, prices and caps, what is removed from an answer, and the links put under it |
| `internal/trace` | What went into each answer, kept for 14 days |
| `internal/eval` | The questions of `eval/apron.toml` and how answers are judged |
| `deploy/` | The image: pinned sources, the build and bump scripts, the container's configuration |
| `scripts/dev.py` | What the `Makefile` runs, and `scripts/test_dev.py`, its tests |
| `.claude/skills` | What Claude Code follows for a task that comes back: `answer-feedback`, from a reaction on an answer to its fix |
