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
