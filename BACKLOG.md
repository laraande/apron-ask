# Backlog

Things decided against for now, with what each would take.

## Answer in a private room

Asked 2026-12-30. Decided: answering in public, in the ask room and its
threads, is right for now.

**What it is.** Someone on the allowlist makes a private room with the bot
and asks there, so the question and the answer are visible only to them.
Apron has no direct messages; a private room is the nearest thing.

**Today.** The bot leaves every room it is added to but the ask room, the
debug room and threads of the ask room. That rule came from the security
review: any member of a server can add the bot to a room.

**What it would take.**

- Take up a room the bot is added to when it is private and every member
  but the bot is on the allowlist; leave it when someone else joins.
- Treat the room as one conversation, as a thread is: answer each message
  without a mention, end the session when the asker leaves or after
  `session_idle`.
- A token for the bot that is not limited to the ask room and its threads,
  which is more than the plan asks the real server's owner for.
- Tests: a private room of an allowed user is answered; one with anyone
  else in it is left; a public room is left as now.

**Not wanted.** Answering a mention in another room: the bot would have to
join that room and receive everything said there.

## A debug room beside a private ask room

Found 2026-12-31, on the first run against a server where the ask room had
to be private.

**Today.** In a private ask room the bot makes no debug room, and takes one
only by its room_id (`debug_room`), which means a configuration file of
one's own: the container's has none, and no environment variable sets it.
The traces hold the same, and more.

**Why not by its title.** Anyone who can add the bot to a room can give
that room the title, and would then get what the people in the private room
asked about.

**What it would take.**

- `APRON_ASK_DEBUG_ROOM` beside `APRON_ASK_ROOM`, for a container.
- Taking the room up when the bot is added to it while it runs. Today it
  leaves a room it is added to, so the bot is stopped, added, and started.

## The bot reading its token file again when it signs in

Built and set aside 2027-01-01, for a server that gives a bot tokens of a
day or a week and a renewal key.

**What it is.** With `APRON_TOKEN_FILE`, the bot reads the file at each
sign-in, and after a refusal waits a moment for another token there.
Whoever renews the token writes the file, and the bot goes on without a
restart.

**Why not.** A container would have to see the file change. Where a
container gets its secrets from the environment when it starts, as with
`make start` and on ECS, a new token reaches it only by a restart. So a
restart is the renewal everywhere: `make renew` gets the token, keeps it,
and restarts the container, and the bot stays as it is.

**What it would take.** The sign-in itself is small (the token read in the
dialer, one more try after a refusal, then the end as today). The work is
in getting a file into a running container that something outside can
write: a volume shared with whatever renews, on each place it runs.
