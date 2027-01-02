package chat

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/apron-chat/apron-server-go/apron"

	"github.com/laraande/apron-ask/internal/answer"
)

// A question can point at a message with an Apron link (PROTOCOL.md,
// A.4): "what does apron-tui do about this?", with a link to where the
// problem is described. The bot reads that message and gives it to the
// model with the question (answer.Request.Linked). It is the bot that
// looks it up, over the connection it has, and never the model, which has
// no tool for it.
//
// What it reads is narrow. Only a link to a message, on the bot's own
// server: it connects nowhere else. And only a message that the asker may
// read too, as the server decides that (§4.2.4), since the bot is in rooms
// that an asker is not, and would otherwise read those out. Who wrote the
// message is not looked at: the asker, whom the bot answers, could paste
// the same text, and chose to put it before the bot.

const (
	// linkedMost is how many links the bot looks up for one message: its
	// own first, and then those of the conversation's earlier messages.
	linkedMost = 3
	// roomsUp is how many rooms the bot goes up from a thread, looking
	// for a private one, before it takes the room for one it cannot judge.
	roomsUp = 8
)

// Why a linked message was not read, as the model is told. One reason
// stands for a room the asker may not see, one the bot may not see, and
// one that is not there: which of them it is says something about a room
// to someone who may not be in it.
const (
	unreadServer = "it points to another chat server, and apron-ask reads only the one it is on"
	unreadRoom   = "it is in a room that is not open to both the asker and apron-ask, or that is not there"
	unreadNone   = "there is no message with that id in that room"
)

// An apronLink is an Apron link to a message: the room it is in and its
// message_id, and the server the link names, if it names one.
type apronLink struct {
	server, room string
	message      apron.LogID
}

// linkText finds an Apron link in text: one of the two forms, up to what
// ends an address in a sentence or in markdown.
var linkText = regexp.MustCompile("(?:https://link\\.apron\\.chat/#|apron:\\?)[^\\s<>()\\[\\]\"'`]+")

// apronLinks are the Apron links to a message in text, in their order and
// each once. A link to a room, a person or a server is none, and neither
// is one that carries a token: an invite or a sign-in.
func apronLinks(text string) []apronLink {
	var links []apronLink
	for _, found := range linkText.FindAllString(text, -1) {
		_, pairs, _ := strings.Cut(found, "#")
		if rest, ok := strings.CutPrefix(found, "apron:?"); ok {
			pairs = rest
		}
		// The keys are form pairs, and the first value of a key counts.
		values, err := url.ParseQuery(strings.TrimRight(pairs, ".,;:!?"))
		if err != nil || values.Has("token") || values.Get("room") == "" {
			continue
		}
		id, err := apron.ParseLogID(values.Get("message"))
		if err != nil || id <= 0 {
			continue
		}
		link := apronLink{server: values.Get("server"), room: values.Get("room"), message: id}
		if !slices.Contains(links, link) {
			links = append(links, link)
		}
	}
	return links
}

// sameServer reports whether the server a link names is the bot's own:
// the same scheme, host and port, and the same path but for a slash at
// its end. Two names of one server are two servers here, and a link is
// then left unread.
func sameServer(link, own string) bool {
	a, err := url.Parse(link)
	if err != nil || a.Host == "" || a.User != nil {
		return false
	}
	b, err := url.Parse(own)
	if err != nil || b.Host == "" {
		return false
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host) &&
		strings.TrimSuffix(a.Path, "/") == strings.TrimSuffix(b.Path, "/")
}

// linked looks up the messages that the Apron links in m point to, for
// the model to read with m: the first linkedMost of them. A later message
// of a conversation is still about what an earlier one linked to, so while
// fewer than linkedMost were looked up, the links of the earlier messages
// in prior are looked up too, from the newest back. They are looked up for
// who wrote m, as its own are: what they could not read is not given to
// them, whoever linked it. Of those, one that is not read is left out: it
// was said to be unread when it was asked with.
func (s *Service) linked(ctx context.Context, m apron.Message, prior []answer.Turn) []answer.Linked {
	var found []answer.Linked
	var looked []apronLink
	read := 0
	for i, link := range s.here(apronLinks(m.Body.Text)) {
		if i == linkedMost {
			found = append(found, answer.Linked{Unread: fmt.Sprintf("apron-ask reads the first %d links of a message", linkedMost)})
			break
		}
		looked = append(looked, link)
		one := s.read(ctx, link, m.From.UserID)
		if one.Unread == "" {
			read++
		}
		found = append(found, one)
	}
	for i := len(prior) - 1; i >= 0; i-- {
		if prior[i].Assistant {
			continue
		}
		for _, link := range s.here(apronLinks(prior[i].Text)) {
			if len(looked) >= linkedMost {
				break
			}
			if slices.Contains(looked, link) {
				continue
			}
			looked = append(looked, link)
			if one := s.read(ctx, link, m.From.UserID); one.Unread == "" {
				one.Earlier = true
				found = append(found, one)
				read++
			}
		}
	}
	if len(found) > 0 {
		s.log.Info("looked up the messages a question links to", "message", m.MessageID, "links", len(found), "read", read)
	}
	return found
}

// here gives links with the server left out of those that name the bot's
// own, each once: a message is linked to with its server and without.
func (s *Service) here(links []apronLink) []apronLink {
	var once []apronLink
	for _, link := range links {
		if link.server != "" && sameServer(link.server, s.options.Server) {
			link.server = ""
		}
		if !slices.Contains(once, link) {
			once = append(once, link)
		}
	}
	return once
}

// read reads the message a link points to, for a message of asker's.
func (s *Service) read(ctx context.Context, link apronLink, asker string) answer.Linked {
	switch {
	case link.server != "" && !sameServer(link.server, s.options.Server):
		return answer.Linked{Unread: unreadServer}
	case !s.openTo(ctx, link.room, asker):
		return answer.Linked{Unread: unreadRoom}
	}
	found, ok := s.messageIn(ctx, link.room, link.message)
	if !ok {
		return answer.Linked{Unread: unreadNone}
	}
	return answer.Linked{By: found.From.UserID, Bot: found.From.UserID == s.bot.UserID(), Text: found.Body.Text}
}

// openTo reports whether a room is one that the bot sees and that userID
// may see as well, as a server decides it (§4.2.4): they are in every
// private room on the way up from it, the room included. A room that the
// bot does not see is in no list it is given, and is not open.
func (s *Service) openTo(ctx context.Context, roomID, userID string) bool {
	for range roomsUp {
		var rooms apron.RoomListResult
		if err := s.call(ctx, "", "room_list", apron.RoomListParams{RoomID: roomID, Members: true, UserID: userID}, &rooms); err != nil {
			return false
		}
		all := slices.Concat(rooms.Joined, rooms.NotJoined)
		i := slices.IndexFunc(all, func(r apron.RoomView) bool { return r.RoomID == roomID })
		if i < 0 {
			return false
		}
		room := all[i]
		if room.Private && !slices.ContainsFunc(room.Members, func(u apron.CurrentUser) bool { return u.UserID == userID }) {
			return false
		}
		if room.ParentRoomID == "" {
			return true
		}
		roomID = room.ParentRoomID
	}
	return false
}
