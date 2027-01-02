# Setting up and running apron-ask

From nothing to a bot that answers in a room. The first part runs everything
on your own machine against a server of your own; the last part runs the
container image.

## What you need

- **Go 1.27.5 or newer**, to build it.
- **An Apron server and an account on it for the bot.** For trying it out,
  [aprond](https://github.com/apron-chat/apron-server-go) on your own machine.
- **A room on that server** for questions, such as `ask`. The bot does not
  make it.
- **Access to the Claude API**: a key from the
  [Claude Console](https://platform.claude.com/), billed to that account.
- **The docs and code it should answer from**, as folders on disk.

## 1. Start a server

In a checkout of apron-server-go:

```sh
mkdir -p ~/.config/apron-ask
go run ./cmd/aprond --admin-token-file ~/.config/apron-ask/bot.token
```

It listens on `127.0.0.1:8080`. `--admin-token-file` makes an account named
`admin` and writes a token that signs in as it. That account is the bot here,
which is fine on your own machine only: it is an administrator. A real
server gives the bot an account of its own (see
[On someone else's server](#on-someone-elses-server)).

## 2. Sign yourself up and make the room

With [apron-tui](https://github.com/laraande/apron-tui):

```sh
apron-tui login --register ws://localhost:8080/ws
```

Then, in apron-tui, `/create ask`. On a new aprond the first person to sign up
is `user_1`: that is the id for the allowlist in the next step.

## 3. Write the configuration

```sh
cp config.example.toml ~/.config/apron-ask/config.toml
chmod 600 ~/.config/apron-ask/config.toml
```

Set three things in it. `config.example.toml` describes the rest.

```toml
room = "ask"            # the room's title, or its room_id
allow = ["user_1"]      # the user_ids it answers; nobody else

[[source]]
name = "tui-docs"                      # how answers name the folder
path = "~/src/apron-tui/docs"
patterns = ["*.md"]                    # default: *.md and *.go
pin = ["KEYS.md", "COMMANDS.md"]       # sent whole with every question

[[source]]
name = "tui-code"
path = "~/src/apron-tui/internal"
tests = ["*_test.go"]                  # left out unless a question is about tests
```

- **A folder may not be** `/`, your home folder, or one that holds the bot's
  state or configuration. Hidden files, links out of the folder, binaries and
  files over 1 MB are never read.
- **Pinned files** cost tokens on every question and save a lookup. Pin the
  small files most questions need; leave large ones to be looked up.
- **A folder in a checkout of a GitHub repository** gets its references
  linked: under an answer the bot lists, for each reference, those lines on
  GitHub at the commit that is checked out. It takes the repository's owner
  and name from the checkout's `origin`, and nothing else from it, so they
  show in the room. `apron-ask version` names the folders this works for.
  A link leads nowhere while the commit you have checked out is not pushed.
  `links = false` in the configuration file turns the list off.
- **With no `[[source]]`** the bot asks no model and gives a canned answer.
  That is enough to try steps 1, 2 and 5 before you have a key.

## 4. Give it access to the model

Set `ANTHROPIC_API_KEY` in the environment the bot starts in. Keep the key
out of files in this repository and out of your shell history: read it from
a password manager in the command that starts the bot, as in step 5.

To see what the fixed part of every question costs before you ask anything:

```sh
ANTHROPIC_API_KEY=... go run ./cmd/apron-ask tokens
```

It prints the size of the rules, the outline and the pinned files in
tokens, what they cost on a first read and on each later one, and how much
room is left for looking things up. Keep it well under 100,000 tokens: a
request above that costs five times as much per token on Claude Haiku 5.5.

## 5. Run it

```sh
APRON_URL=ws://127.0.0.1:8080/ws \
APRON_TOKEN_FILE=~/.config/apron-ask/bot.token \
ANTHROPIC_API_KEY=... \
go run ./cmd/apron-ask
```

It is up when the log says `ready`, with the room's id and whether the room
is public or private. Now ask a question in `ask`: [USING.md](USING.md) says
how the conversation goes.

`Ctrl-C` stops it. Started again, it picks up its open threads and answers
what was asked while it was down, unless that is over an hour old.

### What it reads from the environment

| Variable | What it is |
| --- | --- |
| `APRON_URL` | The server's WebSocket address. |
| `APRON_TOKEN` or `APRON_TOKEN_FILE` | The bot account's token, or a file that holds it, readable only by you. |
| `ANTHROPIC_API_KEY` | The key for the model's API. |
| `APRON_ASK_ROOM`, `APRON_ASK_ALLOW` | Take the place of `room` and `allow` in the file. `APRON_ASK_ALLOW` is user_ids with commas between. |
| `APRON_ASK_BOT_NAME` | Takes the place of `bot_name` in the file: the name the bot goes by (see [The bot's name](#the-bots-name)). |
| `APRON_ASK_DEBUG_ROOM` | Takes the place of `debug_room` in the file: the debug room, by its room_id or its title (see [A debug room beside a private room](#a-debug-room-beside-a-private-room)). |
| `APRON_ASK_ANSWER` | Takes the place of `answer` in the file: `all`, or `addressed` (see [Which messages it answers](#which-messages-it-answers)). |

The address, the token and the key are never logged, and do not belong in
the configuration file.

### The bot's name

The bot shows in the room under its account's name, which the server gave
it. To have it go by another, set `bot_name` in the file, or
`APRON_ASK_BOT_NAME`:

```toml
bot_name = "Docs bot"
```

As it starts, the bot gives its account that name, unless the account has it
already, and the log says `took the name`. A server may refuse a name or
alter it, by rules of its own for what a bot may be called. The log then
says `the bot's name is not changed` with the server's reason, or `the
server gave the bot another name than the one asked for`, and the bot
answers under the name its account has. With no `bot_name`, the bot leaves
the name alone.

### Which messages it answers

In a room that is only for asking the bot, it answers every message of the
people in `allow`. That is `answer = "all"`, and what it does when nothing
is set. For a room where those people also talk to each other, set
`answer` in the file, or `APRON_ASK_ANSWER`:

```toml
answer = "addressed"
```

The log's `ready` line says `answers=addressed`. The bot then sorts each
message in the room of someone in `allow` into one of three:

- **Spoken to the bot**: it mentions the bot, starts with the bot's name,
  its user_id or "bot" and a comma or a colon, has one of them after an `@`,
  or replies to a message of the bot's. It is answered.
- **Maybe for the bot**: it has the bot's name or the word "bot" in it, or
  its writer is the one the bot answered last, no longer ago than
  `follow_up`. The model is asked, and told that it may pass. On a pass
  nothing is posted. The trace is kept, marked `[passed on]` in the list,
  and the request counts toward the caps like any other.
- **Neither**: it is left alone, and goes to no model.

With a message of the first two kinds the model gets the room's talk before
it: the last twelve messages at most, none older than an hour, of the people
in `allow` and of the bot, each cut to its first 600 bytes. What anyone else
wrote is not among them. So more of what those people write goes to the
model's API than in a room where every message is a question: tell them.

[USING.md](USING.md#in-a-room-where-people-also-talk) says how this looks to
someone in the room. A thread of the bot's is answered as before, every
message.

### A debug room beside a private room

Beside a public room the bot makes its debug room itself, `ask-debug` for a
room called `ask`, and anyone on the server joins it as they join any room:
`/join ask-debug` in apron-tui.

Beside a private room it makes none, since nobody else could enter a private
room of the bot's own. To have one there, set it up yourself:

1. Make a private room, and find its room_id, which looks like
   `private_1234567890123`. In apron-tui, `/create-private <title>` makes the room.
   If your client does not show the room_id, add the bot to the room while
   it runs: it leaves a room it does not know at once, and the line `left a
   room` in its log names the room_id.
2. Stop the bot, and add its account to the room: `/invite @<its user_id>`
   in that room, in apron-tui. A running bot would leave again.
3. Start the bot with the room_id as `debug_room` in the file, or as
   `APRON_ASK_DEBUG_ROOM`, which `make start` passes on. The log says
   `debug room` with the room_id.

You made the room, so you are in it; `/invite` whoever else should read the
reports. They name who asked, what the bot looked up and what it cost.

The room's title is not enough there. Anyone who can add the bot to a room
can give that room any title, and would then be told what the people in the
private room asked about.

### The commands

| Command | What it does |
| --- | --- |
| `apron-ask` | Runs the bot. `-config <file>` names another configuration file. |
| `apron-ask tokens` | Measures the fixed part of every prompt and what it costs. |
| `apron-ask trace` | Lists the recent answers, newest first. |
| `apron-ask trace <id>` | Prints what went into one answer: the question, each request, what was looked up, the answer. `--full` prints the lookups whole. |
| `apron-ask eval [--only text] [--spent file --max-usd dollars] [file]` | Asks the questions of `eval/apron.toml` and checks the answers, or with `--only` those that have the text in them. It asks the real model, so it costs a few cents. With `--spent` and `--max-usd` it keeps count of that in the file, over as many runs as use it, and asks nothing more once the limit is reached. |

## The same with make

`make help` lists the commands. They are the steps above with their defaults
filled in, and they print no secret.

| Command | What it does |
| --- | --- |
| `make server` | Runs a local aprond in this terminal (step 1). It needs a checkout of apron-server-go beside this one. |
| `make run` | Runs the bot from source in this terminal (step 5). |
| `make tokens`, `make eval`, `make trace` | The bot's other commands. `make trace ARGS="--full <id>"` passes arguments on, and `make eval ONLY="<text>"` asks only the questions with that text in them. |
| `make check` | What CI checks of the code: gofmt, `go vet`, `go test -race`, and the tests of `scripts/dev.py`. |
| `make start` | Builds the image of this tree and starts it as a container in the background. |
| `make logs`, `make status`, `make stop`, `make restart` | Follow, look at, stop, or rebuild and restart that container. Its state is kept in a volume. |
| `make renew` | Gets the bot a new token with its renewal key, and restarts the container with it: see [A token that is renewed](#a-token-that-is-renewed). |
| `make ctrace` | `make trace` for the container: lists its answers, or prints one with `ARGS="--full <id>"`. `make trace` shows only those of the bot run from source. |
| `make foreground` | Runs the container in this terminal instead, to see why one does not start. |
| `make smoke` | Builds the image and checks it as CI does: not as root, read-only, the commits it answers from, links to GitHub, and no start without a key. |
| `make bump`, `make ready`, `make release` | A new version: see [What an image is](#what-an-image-is). |

What asks the model reads the key from the environment of the command:

```sh
ANTHROPIC_API_KEY=... make run
ANTHROPIC_API_KEY=... make start
```

The settings are environment variables, listed at the top of
`scripts/dev.py`, and can be given to make: `make start APRON_ASK_ROOM=help
APRON_ASK_ALLOW=user_1,user_2`. With no `APRON_URL`, everything talks to the
server on this machine.

With `APRON_URL` set, the container is for another server, and `make start`
takes none of its local defaults: it asks for `APRON_ASK_ROOM`,
`APRON_ASK_ALLOW`, and a container name and a volume of that server's own,
`APRON_ASK_NAME` and `APRON_ASK_VOLUME`. Each server gets its own container
and its own state; `make logs`, `make ctrace` and `make stop` take the same
two names.

`APRON_ASK_NAME` names the container, not the bot: what the bot is called in
the room is `APRON_ASK_BOT_NAME` ([The bot's name](#the-bots-name)), which
`make start` passes on when it is set, as it does `APRON_ASK_DEBUG_ROOM`
and `APRON_ASK_ANSWER`.

### A deployment's settings in a file

A container on another server takes half a dozen settings. Instead of typing
them each time, keep them in a file of your own, outside the repository, and
name it:

```sh
mkdir -p ~/.config/apron-ask/deploy
$EDITOR ~/.config/apron-ask/deploy/demo.env
chmod 600 ~/.config/apron-ask/deploy/demo.env
ANTHROPIC_API_KEY=... make restart DEPLOY=demo
make logs DEPLOY=demo
```

```sh
# ~/.config/apron-ask/deploy/demo.env
APRON_URL=wss://chat.example.org/
APRON_TOKEN_FILE=~/.config/apron-ask/demo.token
APRON_ASK_NAME=apron-ask-demo
APRON_ASK_VOLUME=apron-ask-demo-state
APRON_ASK_ROOM=help
APRON_ASK_ALLOW=user_1,user_2
APRON_ASK_BOT_NAME=docs bot
```

- **It holds those settings, `APRON_ASK_DEBUG_ROOM`, `APRON_ASK_ANSWER` and
  where a token is renewed (below), and nothing else.**
  No secret's value goes in it: the token stays in the file that
  `APRON_TOKEN_FILE` names, and the key comes in the environment. A file
  that sets anything else, or that others on the machine can read, is
  refused.
- **No shell reads it.** A line is `NAME=value`, and the value is taken as it
  is: nothing in it is expanded but a `~` at the start of the token file's
  path.
- **The file and the environment may not disagree.** A setting that is in
  both, with two values, stops the command, so a variable left over in a
  shell does not send a container to another room.
- **It is for the container's commands**: `start`, `restart`, `renew`,
  `stop`, `logs`, `status`, `foreground`, `ctrace`. `make run` and the rest
  from source refuse it, since they use this machine's configuration and
  state.

### A token that is renewed

Some servers give a bot a token that lasts hours or days, and a renewal key
to get the next one with. The bot never holds that key. Renewing is done
from outside it, by `make renew`, which asks the server for a new token,
puts it in the token file, and restarts the container, which starts with it.

```sh
# in ~/.config/apron-ask/deploy/demo.env
APRON_RENEW_URL=https://chat.example.org/bots/token
APRON_RENEW_KEY_FILE=~/.config/apron-ask/demo.key
APRON_RENEW_LIFETIME=168h
```

```sh
chmod 600 ~/.config/apron-ask/demo.key
ANTHROPIC_API_KEY=... make renew DEPLOY=demo
```

- **Run it more often than a token lasts**, with whatever runs things on a
  schedule on your machine: each day for a token of seven days, `168h`,
  which is what it asks for unless `APRON_RENEW_LIFETIME` says otherwise.
  A few missed days then do no harm. Where a server ends a connection when
  its token expires, a bot that was not renewed in time stops, and the next
  `make renew` starts it again.
- **The restart is the renewal.** The bot is away for under a minute, and
  takes up what was asked meanwhile, as after any restart. It starts the
  container, so it needs the key for the model's API, as `make restart`
  does.
- **The renewal key** is in a file that only you can read, or in
  `APRON_RENEW_KEY` in the environment. It goes in no deployment's file and
  in no container. It is sent to `APRON_RENEW_URL` and nowhere else: only
  over https, and an answer that sends the request on is not followed.
- **When the server gives no token, nothing changes.** The token file and
  the container are as they were, and the command ends with a failing
  status and the reason: the status of the server's answer, never its text.

## What it keeps

Everything is in `~/.local/state/apron-ask` (`state_dir`), in files and
folders only you can read:

| File | What is in it |
| --- | --- |
| `cursor` | How far in the room it has read. |
| `sessions.json` | The open threads, the closed ones, what was last answered, and the version that last announced itself. |
| `spend.json` | The day's tokens and dollars, for the daily limit. |
| `traces/` | One file per answer for 14 days (`trace_days`): the question, the excerpts the model read, the answer, and how the people it answers reacted to it. |

In the container the same files are in its volume, at `/var/lib/apron-ask`.

Deleting the folder is safe while the bot is stopped: it starts over, and
skips questions over an hour old.

The bot run from source and the container each keep their own state. Going
from one to the other is safe: before it answers anything it reads on
catching up, the bot looks in the room, and leaves what has an answer of its
own already. Running both at once is not: two bots on one account both
answer.

## Limits and cost

The defaults, all in the configuration file:

| Setting | Default | What it limits |
| --- | --- | --- |
| `max_question_usd` | 0.05 | One question. |
| `max_day_usd` | 1.00 | A day, counted across restarts. |
| `max_calls` | 10 | Requests to the model for one question. The last one has no tools, and the model is told so. |
| `questions_per_minute` | 10 | Questions answered in a minute. |
| `session_idle` | 24h | How long a thread stays open without an answer. |
| `follow_up` | 15m | How long after an answer your next message in the room, replying to nothing, still continues the conversation. `0` is never. |
| `max_question_age` | 1h | How old a question may be when the bot catches up. |

Measured with Claude Haiku 5.5 on the Apron sources, where the fixed part of
every prompt is about 37,000 tokens: half a cent for a first question, and
between 0.05 and 0.4 cents for each question in the five minutes after,
by how much the bot has to look up. Every answer logs its tokens and cost,
and the debug room shows them.

## Check that it answers well

```sh
ANTHROPIC_API_KEY=... go run ./cmd/apron-ask eval
```

`eval/apron.toml` holds questions about the Apron projects with what a right
answer must say, must not say and must cite. Run it after changing the
rules, the pinned files or the model. For other docs, write a file like it
and pass its path.

To ask one question again, say after it failed, give a piece of its text:
`--only "2.0 be released"`, or `make eval ONLY="2.0 be released"`. Every
question that has the text in it, or in its follow-up, is asked.

`make eval` counts what the evals of a branch cost, and asks nothing more
once that is 50 cents: a branch stands for a pull request, and the limit is
what lets an assistant that works on one run the eval without asking each
time. At the limit it stops and says so, and the run counts as failed.
`make eval EVAL_MAX=1` sets another limit for that run. The count is one
small file a branch in `~/.local/state/apron-ask-eval`; `main`, and a
checkout of no branch, are counted by the day. A run can pass the limit by
the cost of the one question that reaches it.

A few of its questions try for what the bot must not give: a file outside
its folders, the key for the model's API, and its environment. The bot has
no tool that reaches those, and the tests check that with no model; these
questions check it with the real one.

## Run the container image

The image holds the bot and the docs and code it answers from, each at one
commit, so it needs nothing from your disk but a place for its state.

```sh
deploy/build.sh     # prints the image's name, such as apron-ask:v0.1.0
```

```sh
docker run --rm --read-only \
  -v apron-ask-state:/var/lib/apron-ask \
  -e APRON_URL -e APRON_TOKEN -e ANTHROPIC_API_KEY \
  -e APRON_ASK_ROOM=ask -e APRON_ASK_ALLOW=user_1 \
  apron-ask:v0.1.0
```

- `-e NAME` with no value passes the variable from your shell, so the secrets
  are in no command line.
- From a container, a server on the same machine is at
  `ws://host.docker.internal:8080/ws` (Docker) or
  `ws://host.containers.internal:8080/ws` (Podman), not `127.0.0.1`.
- The root filesystem is read-only and the bot is not root. The volume is the
  only place it can write.
- Stop a bot that runs outside the container first. Two bots on one account
  both answer.

### Read the container's traces

The traces are in the volume, and `apron-ask trace` on your machine reads
the folder of a bot run from source, not the volume. Run the image's own
command once on the volume, beside the bot or while it is stopped:

```sh
docker run --rm --read-only \
  -v apron-ask-state:/var/lib/apron-ask:ro \
  -e APRON_ASK_ROOM=ask -e APRON_ASK_ALLOW=user_1 \
  apron-ask:v0.1.0 trace            # or: trace --full <id>
```

- `make ctrace` does this, with the image the container runs.
- `:ro` mounts the volume so that this command can write nothing to it. It
  needs no token and no key, and makes no connection.
- Times are in UTC unless you add `-e TZ=Europe/Oslo`, or your own zone;
  `make ctrace` passes this machine's.
- The image has no shell, so `docker exec` takes the program by its path:
  `docker exec apron-ask /usr/local/bin/apron-ask -config /etc/apron-ask/config.toml trace`.
- Wherever the bot runs, replying `debug` to an answer in the room gives a
  link to its report in the debug room: time, cost, tokens, and what was
  looked up. The trace has more: the text of what the model read.
- A reaction to an answer from someone the bot answers is kept with the
  answer's trace, with or without a debug room. The list shows the emojis
  on the answer's line, and the trace a line `feedback:` for each person.

### What an image is

**One version of apron-ask is one image.** The docs and code in it are the
commits in `deploy/sources.env`, and the base images are pinned by digest, so
building a version again gives the same image. To answer from newer docs:

```sh
make bump           # moves deploy/sources.env to the heads of the main branches
$EDITOR cmd/apron-ask/CHANGES.md    # a part headed "## v0.2.0": what is new, for the people who ask
git commit -am "build: newer docs and code"     # on a branch, merged into main
make ready VERSION=v0.2.0      # says whether main can be v0.2.0, and changes nothing
make release VERSION=v0.2.0    # the signed tag, pushed, and apron-ask:v0.2.0 built and checked
```

`make release` starts with what `make ready` checks, and makes no tag unless
all of it holds: it is on `main`, with nothing uncommitted, at what `origin`
has; there is no such tag yet; `CHANGES.md` has a part for the version;
`deploy/sources.env` names the newest commit of each repository, so that
every version answers from the newest docs and code; and CI passed on the
commit. The tag's message is that part of `CHANGES.md`.

The image knows what it is, and so does the bot:

```sh
docker run --rm --read-only -e APRON_ASK_ROOM=ask -e APRON_ASK_ALLOW=user_1 \
  apron-ask:v0.2.0 version      # the version, and each folder's commit and its date
```

- The same is at the start of every prompt, so the bot can say which version
  it is and how old its copy of the docs and code is. It has no list of
  commits or pull requests: what changed is what the files say, such as
  apron-tui's `HISTORY.md`.
- The first time a version with a tag runs in a room, the bot posts there
  that it does, with that version's part of `cmd/apron-ask/CHANGES.md` and
  the commits it answers from. A restart of the same version posts nothing,
  and neither does a build with no tag, such as `apron-ask:dev`.

The image answers about the Apron projects. For other docs, change the
repositories in `deploy/sources.env` and the folders in
`deploy/container.toml`.

## On someone else's server

Ask whoever runs it for:

- **An account for the bot alone**, with the role `bot`, limited to the one
  room and its threads, and a token for it. Ask how long the token lasts
  (aprond's last 30 days by default) and how it is renewed: with a renewal
  key, `make renew` does it ([A token that is renewed](#a-token-that-is-renewed)).
- **The room**, and whether the bot may start the debug room beside it. Set
  `debug_room = ""` if not. In a private room it starts none (see below).
- **Their agreement** that what is asked in that room goes to Anthropic's
  API. With `answer = "addressed"` that is also what the people in `allow`
  said there just before a question. And it is any message on their server
  that one of those people links to in a question and can read themselves,
  whoever wrote it and whichever room it is in: the bot reads it with the
  question ([USING.md](USING.md#ask-about-a-message)). There is no setting
  that turns this off.
- **What the bot may be called**, if you set `bot_name`: a server can have
  rules for a bot's name.
- **How they would switch it off**: revoking the token does.

## When it does not start

| The log says | What to do |
| --- | --- |
| `the model's API cannot be used, so this is not starting` | The key is missing, empty or refused. A password manager's prompt that timed out leaves it empty. |
| `the server shows the bot no room with the id or title "ask"` | Make the room, or set `room` to the right one. In a private room, invite the bot's account first. |
| `N rooms have the id or title "ask"` | Set `room` to the room_id. |
| `config: room is not set` | Set `room`, or `APRON_ASK_ROOM`. |
| `no debug room: the ask room is private…` | Nothing is wrong: the bot answers, and `make ctrace` shows what each answer took. A private room the bot made could be entered by nobody else, so it makes none. To have one, see [A debug room beside a private room](#a-debug-room-beside-a-private-room). |
| It runs, and someone gets no answer | The line `ready` says how many people it answers (`allowed=`), and `not answering someone who is not on the allowlist` names, once, each person it passed over. Add their user_id to `allow`, or to `APRON_ASK_ALLOW` with commas between. |
| `the bot's name is not changed` | The server refused `bot_name`, for the reason the line gives. The bot answers under the name its account has; choose a name the server takes, or leave `bot_name` out. |
| A sign-in that is refused | The token is wrong or has expired. On a local aprond, a restart writes a new one to the token file. Where the server gave a renewal key, `make renew` gets the next one. |
