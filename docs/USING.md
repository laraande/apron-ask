# Using apron-ask

How to ask, follow up and check an answer, from any Apron client. The keys
named here are [apron-tui](https://github.com/laraande/apron-tui)'s.

## Ask

Post your question as an ordinary message in the bot's room, which is `ask`
unless whoever runs the bot chose another. No mention and no command.

1. The bot reacts to your message with 👀. That means it has seen the
   question and is working on it.
2. A few seconds later it replies to your message, in the room, with the
   answer.

The bot answers only the people on its allowlist. Anyone else gets no
reaction and no answer.

## What an answer looks like

- It is short: the rules it works under ask for under 15 lines, and never
  over 25.
- It cites where each fact came from as `folder/path:line`, such as
  `tui-docs/KEYS.md:112`. The folder names are the ones in the bot's
  configuration.
- When the docs and code do not cover the question, it says so instead of
  guessing.
- It is written from the commits of the docs and code the bot was started
  with, which may be behind what you have checked out.

Questions about test files work when you say so ("which tests cover…"). Test
files are otherwise left out of its searches, so that they do not crowd out
the code.

## Follow up

To keep talking about an answer, start a thread on it (`t` in apron-tui) and
write there.

- The bot joins the thread and answers every message in it from someone on
  its allowlist. No mention is needed.
- It reads the whole thread each time, so "and how do I change that?" works.
- Only messages from people on the allowlist and its own answers go to the
  model. What anyone else writes in the thread is ignored.

A new, unrelated question is better asked in the room: a long thread costs
more per answer.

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

## Say an answer is wrong

React to the answer with 👎 (`+` opens the reactions in apron-tui). The bot
notes it in the debug room with links to the answer and its report, and
records it with the answer's trace, where whoever runs the bot can see all
that went into it.

## When it does not answer

| What you see | Why |
| --- | --- |
| No 👀 at all | You are not on the allowlist, the bot is not running, or you wrote somewhere other than its room or one of its threads. |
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
- Whoever runs the bot can read the trace of each answer for 14 days.
