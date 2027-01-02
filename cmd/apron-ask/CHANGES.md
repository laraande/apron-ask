# What is new in each version of apron-ask

The first time a version of the bot runs in a room, it posts the part for
that version there, so the people who ask it questions know what changed.
Write a part for them, not for whoever maintains the bot: a `## <version>`
heading that is the version's tag, and a few short lines. Newest first.

## v0.1.8

- In numbered steps, a key or a command now has a step to itself: what you
  do next is the next step.
- Fewer links under an answer: references to lines of one file that are
  near each other share one link, from the first line to the last.
- I answer from a newer copy of apron-tui's docs and code.

## v0.1.7

- Instructions that take more than one action now come as numbered steps,
  one action each.
- What a message linked to stays with the conversation: your next messages
  there are read against it too, so "what would that change touch?" needs no
  second link.
- Asked about a proposal, or a change that is only being thought about, I
  say where it would land in the docs and code as they are, and no longer
  that the proposal is not in my sources.
- I answer from a newer copy of apron-tui's docs and code.

## v0.1.6

- Put an Apron link to a message in your question, and I read that message
  with it: "what does apron-tui do about this?". It has to be on this server
  and in a room you can read yourself, and I read the first three links of a
  message. When I could not read one, I say so.
- Asked about myself, such as what I can read or open, I now answer in a
  sentence or two, and leave out what the projects do with it.
- Whoever runs me can now have me answer only what is meant for me, so that
  people can also talk to each other in my room. Speak to me with a mention,
  with "Bot," or my name at the start, or with a reply to one of my messages.
- There I read what was said in the room just before, so "Bot, what do you
  think?" is about what you were discussing, and I say nothing after a
  remark such as "that's good news".
- I answer from a newer copy of apron-tui's docs and code.

## v0.1.5

- Under an answer I now list a link for each reference: the lines I mean, on
  GitHub, at the commit I read.
- I answer from a newer copy of apron-tui's docs and code.

## v0.1.4

- A 👎 on one of my answers now reaches whoever runs me in every room. In a
  private room it was lost.
- Asked for "the command" for something, I give the one you type in the
  chat first.

## v0.1.3

- Whoever runs me can now choose the name I go by in this room.

## v0.1.2

- I answer from a newer copy of apron-tui's docs and code.

## v0.1.1

- I know which version I am, and which commit of the docs and code I answer
  from and when it was made. Ask me how current I am.
- I read apron-tui's `HISTORY.md` now, so I can say what changed lately, as
  far as my copy goes. I still have no list of commits or pull requests.
- When a new version of me starts here, I say so, as I am doing now.
- In a private room I no longer make a debug room that nobody else can
  enter.

## v0.1.0

- The first version: I answer questions about apron-tui, the Apron protocol
  and apron-server-go from their docs and code, here and in threads.
