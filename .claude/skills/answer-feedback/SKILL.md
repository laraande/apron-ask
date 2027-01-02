---
name: answer-feedback
description: Review the reactions people gave the bot's answers (a 👍, a 👎, any emoji), find from each answer's trace what went wrong or right, say where the fix belongs (the sources, the rules, the chat code, the eval) and draft it with an eval question that catches it. Use whenever the owner says they gave an answer a thumbs down or a thumbs up, that an answer was wrong, too long, badly laid out or should not have been given, asks what feedback has come in, or types /answer-feedback, even when they do not say "feedback". Not for a bot that does not start or connect (docs/SETUP.md, "When it does not start").
---

# answer-feedback: from a reaction to a fix

The owner reacts to the bot's answers in the room, and each reaction is
kept with the trace of its answer. What they say about it is often one
line ("step 2 has three things in it"). The rest comes from the trace:
what was asked, what the bot looked up, and what it posted.

## 1. Find the answers

Which bot: a deployment, or the bot run from source. If the owner did not
say and there is more than one deployment, ask. The deployments are the
files in `~/.config/apron-ask/deploy/`; list their names and print nothing
that is in them.

```sh
make -s ctrace DEPLOY=<name>                      # a container's answers, newest first
make -s ctrace DEPLOY=<name> ARGS=<id>            # one answer
make -s ctrace DEPLOY=<name> ARGS="--full <id>"   # and what the model was sent
make -s trace                                     # the same for the bot run from source
```

A line of the list is the answer's id, when, who asked, the requests, the
cost, the reaction, and how the question starts. `[passed on]` is a message
the bot judged not to be meant for it.

A trace is long. Write it to the scratch folder and read its parts: the
question, each request with what it looked up, and the answer posted. When
the question is a follow-up, read the answer before it too: the fault is
often there.

## 2. Keep the trace out of the repo

A trace holds people's words, their ids and the room. None of it goes into
a file of the repo, a commit message or a pull request. Write the eval
question afresh, about the same thing, and use the protocol's example id
where an Apron link is needed.

## 3. Say what you found before changing anything

For each answer with a reaction: what was asked, what the answer did, and
what is wrong with it, in a line. Hold that against what the owner said.
When they gave no reason and the trace does not make one plain, ask: a 👎
has been for an answer's length when its facts were right.

Then say where the fix belongs:

| What the trace shows | Where the fix belongs |
| --- | --- |
| The answer says what the docs say, and the docs are wrong or misleading | The other repo. Tell the owner; it is not patched from here. A new version takes the fix in: `make bump`. |
| Right for the commit the bot reads, and the thing asked about is newer | A new version, with `make bump`. |
| What was asked is in the sources and the bot did not find it | How it looks things up: the outline, the tools' descriptions, the rules on searching (`internal/sources`, `internal/answer`). |
| The facts are right, and the wording, length, layout or hedging is not | The rules, in `internal/answer/claude.go`. |
| It answered what was not meant for it, kept silent when asked, or lost the conversation | `internal/chat`: reproduce it as a test there first, as CLAUDE.md says. |
| A 👍 | Say in a line what was good. It is worth an eval question when the eval has none of its kind, and no other change. |

Read `BACKLOG.md` before proposing anything that is more a feature than a
fix.

## 4. Draft the fix

On a branch, as CLAUDE.md says of git.

- **An eval question first**, in `eval/apron.toml`, that fails on the
  answer as it was given. Try its patterns on the lines of the real answer
  in the scratch folder, and on a good answer as you would write it: a
  pattern that cannot fail proves nothing, and one that fails a good
  answer sends the owner after a fault that is not there.
- **A rule says what to do**, and gives the shape of it. A list of what
  not to say is read as a list of phrases: the model took "your copy" from
  a rule that told it not to speak of its copy.
- **Look at the rules next to it.** A new rule can tip another answer: a
  rule on layout once changed how a different kind of answer began.
- `make check`.

## 5. Ask the model

`make tokens` and `make eval` need the key, and the eval costs money. Run
them yourself where the owner has said that you may, and otherwise give
the owner the commands. `make eval` counts what the evals of the branch
have cost and stops at a limit. When it does, stop too and ask the owner:
only they raise it.

1. `make tokens`, when the rules or the tools changed.
2. `make eval ONLY="<text of the new question>"`, three times. Answers
   differ from run to run, so one pass proves little.
3. `make eval` once, whole: a rule can change answers that it was not
   written for.

When a question fails, the answer is printed under it. Read it before
deciding whether the rule or the check is wrong.

## 6. Finish

- A line in the next version's part of `cmd/apron-ask/CHANGES.md` when the
  people in the room will notice the change. That part is what the bot
  posts there.
- Commit, push and open a pull request only when the owner asks.
- A fix is live after a release and a restart, not after a merge.
  `make status DEPLOY=<name>` says which version runs.

## What to tell the owner

Keep it short. For each answer: the question in a few words, the reaction,
what went wrong, where the fix belongs, and what you changed. Then the
commands for them to run, and last the one question you need answered.
