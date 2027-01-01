package chat

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/apron-chat/apron-server-go/apron"
	"github.com/apron-chat/apron-server-go/apron/bot"

	"github.com/laraande/apron-ask/internal/answer"
)

// In a room where the people the bot answers also talk to each other
// (Options.Addressed), a message of theirs in the ask room is one of
// three things:
//
//   - Spoken to the bot (spokenTo): it mentions the bot, speaks to it by
//     name, or replies to a message of its own. The bot answers it.
//   - Maybe for the bot: it names the bot without speaking to it (named),
//     or its writer is the one the bot answered last, a short while ago
//     (carried). The model is asked, and may pass (answer.Request.Unsure):
//     "Then what does F3 do?" is a question, and "That's good news" is
//     not.
//   - Neither: people talking to each other. It goes to no model.
//
// With a message it answers or weighs, the bot gives the model what was
// said in the room before it (around), so that "Bot, what do you think?"
// has what it is about.

const (
	// aroundMost is how many of the room's messages before a message go
	// to the model with it, and aroundAge how old the oldest may be.
	aroundMost = 12
	aroundAge  = time.Hour
)

// spokenTo reports whether m speaks to the bot: it mentions it (§3.5.5),
// its text addresses it as people do in plain text (bot.Addresses), by
// its name, its user_id or as "bot", or it replies to a message of the
// bot's.
func (s *Service) spokenTo(ctx context.Context, m apron.Message) bool {
	self := s.bot.Identity()
	if slices.Contains(m.Body.Mentions, self.UserID) {
		return true
	}
	for _, name := range []string{self.Name, self.UserID, "bot"} {
		if bot.Addresses(m.Body.Text, name) {
			return true
		}
	}
	to, ok := s.message(ctx, m.ReplyTo.MessageID)
	return ok && to.From.UserID == self.UserID
}

// named reports whether text has the bot in it, by its name, its user_id
// or as "bot", as a word of its own: "maybe the bot knows", and neither
// "bots" nor "robot".
func (s *Service) named(text string) bool {
	self := s.bot.Identity()
	return hasWord(text, "bot") || hasWord(text, self.Name) || hasWord(text, self.UserID)
}

// hasWord reports whether text has word in it, whatever its case, with
// nothing that could be part of a word or a name on either side.
func hasWord(text, word string) bool {
	text, word = strings.ToLower(text), strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return false
	}
	inWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' }
	for from := 0; ; {
		at := strings.Index(text[from:], word)
		if at < 0 {
			return false
		}
		at += from
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[at+len(word):])
		if !inWord(before) && !inWord(after) {
			return true
		}
		from = at + len(word)
	}
}

// around returns what was said in the ask room before m, oldest first,
// for the model to read m against: the latest messages there of the
// people the bot answers and of the bot, and of no one else. It leaves
// out what the earlier turns hold already, requests for the debug log
// and the links they got, and what is older than aroundAge.
func (s *Service) around(ctx context.Context, room []apron.Message, m apron.Message, prior []answer.Turn) []answer.Said {
	self := s.bot.UserID()
	given := map[string]bool{}
	for _, turn := range prior {
		given[turn.Text] = true
	}
	room = slices.Clone(room)
	slices.SortFunc(room, func(a, b apron.Message) int { return cmp.Compare(a.MessageID, b.MessageID) })
	debug := map[apron.LogID]bool{}
	for _, x := range room {
		if x.From.UserID != self && debugRequest(x.Body.Text) {
			debug[x.MessageID] = true
		}
	}
	var said []answer.Said
	for _, x := range room {
		mine := x.From.UserID == self
		switch {
		case x.MessageID >= m.MessageID, m.Created().Sub(x.Created()) > aroundAge:
		case given[x.Body.Text], debug[x.MessageID], mine && debug[x.ReplyTo.MessageID]:
		case !mine && !s.allowed(ctx, x):
		default:
			said = append(said, answer.Said{By: x.From.UserID, Bot: mine, Text: x.Body.Text})
		}
	}
	if len(said) > aroundMost {
		said = said[len(said)-aroundMost:]
	}
	return said
}
