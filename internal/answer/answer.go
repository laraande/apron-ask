// Package answer makes the text of an answer: with a model that reads the
// sources (Claude), or the same for every message, with no model (Canned).
package answer

import (
	"context"
	"strings"

	"github.com/laraande/apron-ask/internal/trace"
)

// Request is one message to answer.
type Request struct {
	// Room is the room_id the message is in: the ask room, or the thread
	// of a conversation.
	Room string
	// Asker is the user_id of who wrote the message.
	Asker string
	// Text is the message's text. It is untrusted.
	Text string
	// Prior are the earlier turns of the conversation, oldest first: what
	// the people the bot answers wrote, and what it answered.
	Prior []Turn
	// Around is what was said in the room before the message, oldest
	// first, that is no part of Prior: by the people the bot answers, to
	// each other or to it, and by the bot. It is given where people also
	// talk to each other in the room, so that a message such as "what do
	// you think?" has what it is about. It is untrusted.
	Around []Said
	// Linked are the messages that the Apron links in the message point
	// to, in the order of the links: what each says, or why it was not
	// read. After them come those that earlier messages of the
	// conversation linked to. They are untrusted.
	Linked []Linked
	// Unsure is set for a message that may not be meant for the bot. The
	// model may then pass on it: see Result.Pass.
	Unsure bool
}

// Said is one message of a room.
type Said struct {
	// By is the user_id of who wrote it, and Bot is set for one of the
	// bot's own.
	By   string
	Bot  bool
	Text string
}

// Turn is one earlier message of a conversation.
type Turn struct {
	// Assistant is set for an answer of the bot's, and not for a message
	// of someone it answers.
	Assistant bool
	Text      string
}

// Result is an answer, and how it was made.
type Result struct {
	// Text is the answer, as markdown.
	Text string
	// Pass is set when there is no answer to post: the message may not
	// have been for the bot (Request.Unsure), and the model took it for
	// one that was not, or a cap kept it from the model. Text is then
	// empty.
	Pass bool
	// Report says what making it took; nil when nothing is known.
	Report *Report
	// Trace is all that went into it, for whoever keeps traces: the
	// caller says where it was asked and what was posted. Nil when there
	// is nothing to keep.
	Trace *trace.Record
}

// Report is what one answer took: for the debug log.
type Report struct {
	Model  string
	Effort string
	// Calls are the requests made to the model, Usage their tokens, and
	// USD their cost; DayUSD is what the day has cost with them, of
	// DayCapUSD.
	Calls     int
	Usage     Usage
	USD       float64
	DayUSD    float64
	DayCapUSD float64
	// Steps are what the model looked up, in order.
	Steps []Step
	// Stop is why the model's last request ended, such as end_turn.
	Stop string
	// Note says what else happened, such as a cap that was reached.
	Note string
}

// Step is one thing the model looked up.
type Step struct {
	// Call is the request, counted from 1, that asked for it.
	Call int
	// Tool is the tool, and Detail what it was asked, such as a pattern
	// or a path.
	Tool   string
	Detail string
	// Lines is how many lines came back, and Failed that it was refused.
	Lines  int
	Failed bool
}

// Answerer answers a message.
type Answerer interface {
	Answer(ctx context.Context, r Request) (Result, error)
}

// Canned answers every message the same way, with no model: it shows that
// the bot saw the message, and which one.
type Canned struct{}

// Answer returns the canned answer.
func (Canned) Answer(_ context.Context, r Request) (Result, error) {
	first, _, _ := strings.Cut(strings.TrimSpace(r.Text), "\n")
	return Result{Text: "No model is connected yet, so this is a canned answer to:\n\n> " + first}, nil
}
