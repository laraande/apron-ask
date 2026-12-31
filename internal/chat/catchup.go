package chat

import (
	"context"
	"sync"

	"github.com/apron-chat/apron-server-go/apron"
)

// catchUpLook is how many of a room's latest messages are looked through
// for the bot's answers, when it catches up on the room.
const catchUpLook = 200

// answers is what a room showed of the bot's answers when the bot caught
// up on it: the messages that had one already.
type answers struct {
	mu      sync.Mutex
	replied map[string]map[apron.LogID]bool // by room_id
}

// forget drops what was seen, as a new connection does: what it catches
// up on may have been answered since.
func (a *answers) forget() {
	a.mu.Lock()
	a.replied = nil
	a.mu.Unlock()
}

// answeredBefore reports whether m, a message the bot reads as it catches
// up, has an answer of the bot's in its room already.
//
// What the bot has answered is in its state folder, and the bot may have
// run with another one meanwhile: from source and as a container, or
// after its state was lost. That run's answers are in the room and not in
// this one's state, so the room is asked. A room that cannot be read
// counts as showing none, and is asked again for the next message.
func (s *Service) answeredBefore(ctx context.Context, m apron.Message) bool {
	s.seen.mu.Lock()
	defer s.seen.mu.Unlock()
	replied, ok := s.seen.replied[m.RoomID]
	if !ok {
		var history apron.HistoryResult
		if err := s.call(ctx, "", "history", apron.HistoryParams{RoomID: m.RoomID, Limit: catchUpLook}, &history); err != nil {
			s.log.Warn("looking for what has an answer", "room", m.RoomID, "error", errClass(err))
			return false
		}
		replied = map[apron.LogID]bool{}
		self := s.bot.UserID()
		for _, old := range history.Messages {
			if old.From.UserID == self && old.ReplyTo.MessageID != 0 {
				replied[old.ReplyTo.MessageID] = true
			}
		}
		if s.seen.replied == nil {
			s.seen.replied = map[string]map[apron.LogID]bool{}
		}
		s.seen.replied[m.RoomID] = replied
	}
	if replied[m.MessageID] {
		s.log.Info("not answering again what has an answer", "room", m.RoomID, "message", m.MessageID.String())
	}
	return replied[m.MessageID]
}
