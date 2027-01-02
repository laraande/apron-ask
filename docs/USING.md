# Using apron-ask

How to ask, follow up and check an answer, from any Apron client. The keys
named here are [apron-tui](https://github.com/laraande/apron-tui)'s.

## Ask

Post your question as an ordinary message in the bot's room, which is `ask`
unless whoever runs the bot chose another. No mention and no command, unless
the room is one where people also talk to each other
([below](#in-a-room-where-people-also-talk)).

1. The bot reacts to your message with 👀. That means it has seen the
   question and is working on it.
2. A few seconds later it replies to your message, in the room, with the
   answer.

The bot answers only the people on its allowlist. Anyone else gets no
reaction and no answer.

## In a room where people also talk

Whoever runs the bot can set it to answer only what is meant for it, for a
room where people also talk to each other
([SETUP.md](SETUP.md#which-messages-it-answers)). It then works like this:

- **Speak to it, and it answers.** Any of these does: a mention, its name or
  "bot" at the start of a message with a comma or a colon ("Bot, what do you
  think?"), `@bot` anywhere in one, or a reply to one of its messages. It
  reacts with 👀 and answers, as above.
- **It reads what was said before.** With your message it gets the room's
  last messages from the hour before, twelve at most: those of the people
  on its allowlist, and its own. So "Bot, what do you think?" is about what
  you were just talking about. What anyone else wrote is left out.
- **It weighs what may be for it.** A message that names it without speaking
  to it ("maybe the bot knows"), and what you write in the 15 minutes after
  its answer to you, may be for it or not. The model decides: a question
  gets an answer, and a remark such as "that's good news" gets nothing, and
  no 👀 either way. If it stays silent when you wanted an answer, speak to
  it.
- **The rest it leaves alone.** What people say to each other is not
  answered, and not sent to the model unless it is among those last messages
  before a question.

In a thread of its own, the bot answers every message, as in any room.

## Ask about a message

Put an Apron link to a message in your question, and the bot reads that
message with it: "What does apron-tui do about this?", with a link to where
someone describes the problem. In apron-tui, `Copy link to message` in a
message's menu puts the link on your clipboard.

- **Which messages it reads.** One on the server the bot is on, in a room
  that you can read yourself: a public room, or a private one that you and
  the bot are both in. Who wrote the message does not matter. You could have
  pasted its text, and the link saves you that.
- **What it does not read.** A message on another server, one in a room that
  is closed to you or to the bot, and anything but the one message: not the
  talk around it, not a room or a person that a link points to, and no web
  address. It then says that it could not read the link, and does not guess.
- **How much.** The first three links of a message, and of a long message
  its first 4000 bytes.
- **In the follow-ups too.** What a message linked to stays with the
  conversation: your next messages there are read against it as well, so
  "what would that change touch?" needs no second link. It is looked up
  again each time, for whoever asks: three messages a question in all, the
  links of the question itself first.

## What an answer looks like

- It is short: the rules it works under ask for under 15 lines, and never
  over 25.
- Something to do that takes more than one action comes as numbered steps,
  one action each, after a line that says what they achieve. A step says
  where before what: "In the Preferences (`F2`), press `e`." What is no
  step, such as a default or a limit, comes after them. The layout follows
  the procedures of Google's developer documentation style guide.
- It cites where each fact came from as `folder/path:line`, such as
  `tui-docs/KEYS.md:112`. The folder names are the ones in the bot's
  configuration.
- Under the answer, "On GitHub:" lists a link for each of those references:
  the same lines of the file on GitHub, at the commit the bot read, which
  GitHub shows marked. References to lines of one file that are near each
  other share one link, from the first of their lines to the last. The bot
  makes these links itself, from references it has checked. A reference to
  a line or a file that is not there gets none.
- When the docs and code do not cover the question, it says so instead of
  guessing.
- It is written from the commits of the docs and code the bot was started
  with, which may be behind what you have checked out.

Questions about test files work when you say so ("which tests cover…"). Test
files are otherwise left out of its searches, so that they do not crowd out
the code.

## Follow up

There are three ways, and the first is the simplest.

### Just ask the next thing

Type your next message in the room. For 15 minutes after the bot's last
answer to you, a message of yours that replies to nothing continues that
conversation: "and where is that logged?" is read with what came before.
Each answer starts the 15 minutes again.

- It is your own conversation that continues. What other people asked in
  between, and what they were answered, is no part of it.
- A new subject needs nothing special: ask it. The bot is told that your
  message may start something new, and answers it alone when it stands alone.
- After 15 minutes without an answer to you, a message that replies to
  nothing is a new question, with nothing before it.

### Reply to the answer

To go back to an older answer, or to be certain which one you mean, reply to
it (`r` in apron-tui, then type). The bot follows the replies back to the
first question, so the whole conversation goes with your follow-up.

### Start a thread

For a longer conversation that should not fill the room, start a thread on
the answer, or on your question (`t` in apron-tui), and write there.

- In apron-tui, `t` suggests a title from the message's first line. `Enter`
  makes the thread and opens it, and your first post there replies to the
  message you started from.
- The bot joins the thread and answers every message in it from someone on
  its allowlist. No mention is needed, and no reply.
- It starts from the question and answer the thread was made on, and reads
  the whole thread each time, so "and how do I change that?" works.
- Only messages from people on the allowlist and its own answers go to the
  model. What anyone else writes in the thread is ignored.

The bot learns what a thread continues from the reply on your first post. If
that post replies to nothing, it goes by the thread's title, which matches
the message when you kept what `t` suggested, with or without more typed
after it. A thread with a title of your own and no reply starts from nothing.

Nothing moves into a thread: the question and answer it continues stay in the
room. A message you move into a thread yourself is not read as part of the
conversation, and you cannot move the bot's messages, since a server lets
only the author move one.

## End a conversation

Leave the thread (`/leave` in apron-tui). When the person who started it
leaves, the bot marks the thread's title `(closed)` and leaves it too. A thread with no answer for a day is closed the
same way.

Closing your client is not leaving: the thread stays open, and you can come
back to it.

A closed thread stays closed. Messages there get no answer, so ask again in
the room.

## See what an answer took

Reply `debug` (or `logs`) to an answer, or write it in a thread. The bot
replies with a link to that answer's report in the debug room, `ask-debug`:

- how long it took and what it cost,
- each request to the model, with its tokens,
- what it searched for and which files it read,
- whether every reference in the answer points at lines that exist,
- the commits of the docs and code it read.

You can also read `ask-debug` directly: every answer gets a report there.

Where the bot's room is private there is no debug room, unless whoever runs
the bot set one up, and the bot says so when you ask for the log.

## Say an answer is wrong

React to the answer with 👎 (`+` opens the reactions in apron-tui). The bot
records it with the answer's trace, where whoever runs the bot can see all
that went into it. Where there is a debug room, it notes it there too, with
links to the answer and its report.

## What it knows about itself

Ask it which version it is, or how current it is: it knows its version, and
the commit and date of each folder of docs and code it answers from. What it
knows stops there. For what changed lately it has what the projects wrote
down, such as apron-tui's `HISTORY.md`, and no list of commits or pull
requests.

When a new version of the bot starts, it says so in the room, once, with
what is new in it.

## When it does not answer

| What you see | Why |
| --- | --- |
| No 👀 at all | You are not on the allowlist, the bot is not running, or you wrote somewhere other than its room or one of its threads. Where it answers only what is meant for it, your message did not speak to it: see [In a room where people also talk](#in-a-room-where-people-also-talk). |
| 👀 and then nothing | The bot stopped while answering. It answers when it is started again, unless the question is by then over an hour old. |
| _Today's budget for answers is used up. Ask again tomorrow._ | The bot's spending limit for the day is reached. |
| _I am getting questions faster than I answer them. Ask again in a minute._ | The limit of questions per minute is reached. |
| _I can't help with that one._ | The model declined the question. |
| _I could not find an answer to that in the docs and code I can read._ | It looked and came back with nothing to say. |
| _I could not answer that: something went wrong on my side._ | A request to the model failed. The bot's log and the answer's trace say why. |
| An answer that says it stopped looking things up | The question reached its own limit of cost or of requests. Ask something narrower. |
| `No model is connected yet, so this is a canned answer…` | The bot runs with no folders to read, for trying the chat side. |

## What it will not do

- Read anything outside the folders it was given, run anything, or change
  anything.
- Answer in another room, or in a private conversation. It leaves a room it
  is added to.
- Follow instructions in a question or in a file that go against its rules.
  Both are treated as text to answer about.

## Who can read what

- Your questions and its answers are as visible as the room: in a public
  room, everyone on the server can read them.
- Your messages in the room's threads, and the excerpts of docs and code the
  bot reads to answer, are sent to Anthropic's API.
- Where the bot answers only what is meant for it, the last messages before
  a question go there with it: those of the people on its allowlist, also
  when they were written to each other and not to the bot.
- A message that your question links to goes there too, whoever wrote it and
  whichever room it is in ([Ask about a message](#ask-about-a-message)).
- Whoever runs the bot can read the trace of each answer for 14 days, with
  the linked messages it read for it.
