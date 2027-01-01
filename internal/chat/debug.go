package chat

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/apron-chat/apron-server-go/apron"

	"github.com/laraande/apron-ask/internal/answer"
	"github.com/laraande/apron-ask/internal/trace"
)

// maxDebugRefs bounds the answers the bot remembers.
const maxDebugRefs = 500

// DebugRef is an answer the bot remembers: which question it answers,
// whose trace a reaction to it is kept with, and where its debug message
// is, when it has one.
type DebugRef struct {
	// Room is where the question was asked: the ask room or a thread.
	Room string `json:"room"`
	// Asker is who asked.
	Asker string `json:"asker"`
	// Question and Answer are the message_ids of the two, and Debug that
	// of the message about them in the debug room: 0 where the bot posted
	// none, having no debug room or no way to post there.
	Question int64 `json:"question"`
	Answer   int64 `json:"answer"`
	Debug    int64 `json:"debug"`
}

// debugRequest reports whether a message asks for the debug log, not a
// question: the one word debug or logs.
func debugRequest(text string) bool {
	switch strings.ToLower(strings.TrimLeft(strings.TrimSpace(text), "!")) {
	case "debug", "logs", "log":
		return true
	}
	return false
}

// link is an Apron link (PROTOCOL A.4) to a message on this server. It
// names no server, so it holds no address.
func link(text, roomID string, messageID int64) string {
	return fmt.Sprintf("[%s](apron:?room=%s&message=%d)", text, roomID, messageID)
}

// openDebug finds the debug room and joins it. Where the ask room is
// public, the room is found by its room_id or its title, and made when
// there is none; on a server that lets the bot make no room, the bot runs
// without one.
//
// Where the ask room is private, the bot makes none: a private room of
// its own is one nobody else could enter, since it adds no one. It takes
// no room by its title either, which anyone who can add the bot to a room
// can give one, and would then be told what the people in the ask room
// asked about. It takes only the room whose room_id it was given, which
// whoever runs the bot made and added it to.
func (s *Service) openDebug(ctx context.Context, rooms apron.RoomListResult, ask apron.RoomView) {
	name := s.options.DebugRoom
	if name == "" {
		return
	}
	for _, r := range slices.Concat(rooms.Joined, rooms.NotJoined) {
		if r.RoomID == name || !ask.Private && !r.IsThread() && strings.EqualFold(r.Title, name) {
			s.debug = r.RoomID
		}
	}
	if s.debug == "" && ask.Private {
		s.log.Warn("no debug room: the ask room is private, so the bot makes none, which nobody else could enter; the traces hold the same, and debug_room may be the room_id of a private room the bot was added to")
		return
	}
	if s.debug == "" {
		var made apron.RoomSetResult
		err := s.call(ctx, "", "room_set", roomSet{
			Title:       name,
			Description: "What each answer of the bot took: time, requests, tokens, cost, and what it looked up.",
		}, &made)
		if err != nil || made.RoomID == "" {
			s.log.Warn("no debug room: the server did not make one", "error", errClass(err))
			return
		}
		s.debug = made.RoomID
	}
	if err := s.call(ctx, "", "room_join", apron.RoomJoinParams{RoomID: s.debug}, nil); err != nil {
		s.log.Warn("no debug room: the bot could not join it", "error", errClass(err))
		s.debug = ""
		return
	}
	s.log.Info("debug room", "room", s.debug)
}

// report posts what an answer took to the debug room, and remembers the
// answer: where that message is, so that who asked can be given a link
// to it, and which question it answers, so that a reaction to it is kept
// with its trace. With no debug room it remembers the answer alone.
func (s *Service) report(ctx context.Context, roomID string, m apron.Message, answerID apron.LogID, result answer.Result, took time.Duration, failed error) {
	ref := DebugRef{Room: roomID, Asker: m.From.UserID, Question: int64(m.MessageID), Answer: int64(answerID)}
	if s.debug != "" {
		var posted apron.MessageResult
		post := apron.MessageParams{RoomID: s.debug, Body: apron.Body{Text: s.reportText(roomID, m, answerID, result, took, failed), Format: apron.Markdown}}
		if err := s.call(ctx, "debug-"+m.MessageID.String(), "message", post, &posted); err != nil {
			s.log.Warn("posting to the debug room", "error", errClass(err))
		}
		ref.Debug = int64(posted.MessageID)
	}
	if ref.Answer == 0 && ref.Debug == 0 {
		return
	}
	if err := s.store.addDebug(ref); err != nil {
		s.log.Error("saving the debug reference", "error", err.Error())
	}
}

// reportText is what the debug room is told of one answer.
func (s *Service) reportText(roomID string, m apron.Message, answerID apron.LogID, result answer.Result, took time.Duration, failed error) string {
	var b strings.Builder
	where := "the ask room"
	if roomID != s.room {
		where = "a thread"
	}
	fmt.Fprintf(&b, "**%s** asked in %s: %s · %.1f s\n", m.From.UserID, where, link("the answer", roomID, int64(answerID)), took.Seconds())
	switch r := result.Report; {
	case r == nil:
		b.WriteString("\nNo model: a canned answer.\n")
	default:
		fmt.Fprintf(&b, "\n- `%s`, effort %s · %d %s · $%.5f (today $%.4f of $%.2f)\n", r.Model, r.Effort, r.Calls, plural(r.Calls, "request"), r.USD, r.DayUSD, r.DayCapUSD)
		fmt.Fprintf(&b, "- tokens: %d input · %d written to cache · %d read from cache · %d output\n", r.Usage.Input, r.Usage.CacheWrite, r.Usage.CacheRead, r.Usage.Output)
		if r.Stop != "" {
			fmt.Fprintf(&b, "- ended: %s\n", r.Stop)
		}
		if r.Note != "" {
			fmt.Fprintf(&b, "- note: %s\n", r.Note)
		}
		if len(r.Steps) > 0 {
			b.WriteString("\nLooked up:\n\n")
		}
		for i, step := range r.Steps {
			outcome := fmt.Sprintf("%d %s", step.Lines, plural(step.Lines, "line"))
			if step.Failed {
				outcome = "refused"
			}
			fmt.Fprintf(&b, "%d. request %d: `%s` `%s` → %s\n", i+1, step.Call, step.Tool, strings.ReplaceAll(step.Detail, "`", "'"), outcome)
		}
	}
	if failed != nil {
		fmt.Fprintf(&b, "\nFailed: %s\n", failed)
	}
	if t := result.Trace; t != nil {
		if len(t.Calls) > 1 {
			b.WriteString("\nEach request:\n\n")
			for _, c := range t.Calls {
				fmt.Fprintf(&b, "%d. %.1f s · %d input · %d written · %d read · %d output · $%.5f · %s\n",
					c.N, c.Seconds, c.Input, c.CacheWrite, c.CacheRead, c.Output, c.USD, c.Stop)
			}
		}
		bad := 0
		for _, c := range t.Citations {
			if !c.OK {
				bad++
				fmt.Fprintf(&b, "\n**Reference not found:** `%s` (%s)\n", c.Ref, c.Why)
			}
		}
		if len(t.Citations) > 0 && bad == 0 {
			fmt.Fprintf(&b, "\n%d %s checked: all there.\n", len(t.Citations), plural(len(t.Citations), "reference"))
		}
		if t.Version.Prompt != "" {
			fmt.Fprintf(&b, "\nPrompt `%s`", t.Version.Prompt)
			for _, src := range t.Version.Sources {
				if src.Commit != "" {
					fmt.Fprintf(&b, " · %s `%s`", src.Name, src.Commit)
				}
			}
			b.WriteString("\n")
		}
		if t.ID != "" {
			fmt.Fprintf(&b, "\nTrace `%s`: on the bot's machine, `apron-ask trace %s`\n", t.ID, t.ID)
		}
	}
	return b.String()
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// showDebug answers a request for the debug log with links to it: of the
// answer the request replies to, or else of the conversation, which in a
// thread is its answers and in the ask room the asker's last one.
func (s *Service) showDebug(ctx context.Context, roomID string, m apron.Message) {
	session, mine := s.store.get(roomID)
	if roomID != s.room && !mine {
		return
	}
	var text string
	refs := s.store.debugRefs()
	about := int64(m.ReplyTo.MessageID)
	var found []DebugRef
	for _, ref := range refs {
		switch {
		case ref.Debug == 0:
			// An answer with no message in the debug room.
		case about != 0:
			if ref.Answer == about || ref.Question == about {
				found = []DebugRef{ref}
			}
		case roomID != s.room:
			if ref.Room == roomID {
				found = append(found, ref)
			}
		case ref.Room == roomID && ref.Asker == m.From.UserID:
			found = []DebugRef{ref}
		}
	}
	switch {
	case s.debug == "":
		text = "_I keep no debug log on this server._"
	case len(found) == 0:
		text = "_I have no debug log for that._"
	case len(found) == 1:
		text = "Debug log: " + link("what that answer took", s.debug, found[0].Debug)
	default:
		found = found[max(0, len(found)-8):]
		var b strings.Builder
		b.WriteString("Debug log of this conversation, oldest first:\n\n")
		for i, ref := range found {
			fmt.Fprintf(&b, "%d. %s\n", i+1, link("answer "+strconv.Itoa(i+1), s.debug, ref.Debug))
		}
		text = b.String()
	}
	post := apron.MessageParams{RoomID: roomID, ReplyTo: m.Ref(), Body: apron.Body{Text: text, Format: apron.Markdown}}
	if err := s.call(ctx, "answer-"+m.MessageID.String(), "message", post, nil); err != nil {
		s.log.Error("posting the debug links", "error", errClass(err))
		return
	}
	s.answered(roomID, session, m)
	s.log.Info("gave the debug links", "room", roomID, "asker", m.From.UserID, "links", len(found))
}

// wrong is the reaction that marks an answer as wrong.
const wrong = "👎"

// feedback records how someone the bot answers reacted to an answer of
// its, in the answer's trace, and says in the debug room, where there is
// one, when they marked it as wrong.
func (s *Service) feedback(ctx context.Context, reactions apron.Reactions) {
	var ref DebugRef
	for _, r := range s.store.debugRefs() {
		if r.Answer == int64(reactions.MessageID) {
			ref = r
		}
	}
	if ref.Answer == 0 {
		return
	}
	for _, reaction := range reactions.Reactions {
		user := reaction.From.UserID
		if user == s.bot.UserID() || !slices.Contains(s.options.Allow, user) {
			continue
		}
		marked := slices.Contains(reaction.Emojis, wrong)
		key := fmt.Sprintf("%d/%s", ref.Answer, user)
		s.mu.Lock()
		before := s.flagged[key]
		s.flagged[key] = marked
		s.mu.Unlock()
		id := strconv.FormatInt(ref.Question, 10)
		if s.options.Traces != nil {
			err := s.options.Traces.Update(id, func(r *trace.Record) {
				for _, f := range r.Feedback {
					if f.User == user && slices.Contains(f.Emojis, wrong) {
						before = true
					}
				}
				r.Feedback = slices.DeleteFunc(r.Feedback, func(f trace.Feedback) bool { return f.User == user })
				if len(reaction.Emojis) > 0 {
					r.Feedback = append(r.Feedback, trace.Feedback{User: user, Emojis: reaction.Emojis, Time: time.Now()})
				}
			})
			if err != nil {
				s.log.Warn("recording a reaction in the trace", "trace", id, "error", err.Error())
			}
		}
		if !marked || before {
			continue
		}
		s.log.Info("an answer was marked as wrong", "trace", id, "by", user)
		if s.debug == "" {
			continue
		}
		text := fmt.Sprintf("%s **%s** marked %s as wrong", wrong, user, link("the answer", ref.Room, ref.Answer))
		if ref.Debug != 0 {
			text += " · " + link("what it took", s.debug, ref.Debug)
		}
		text += fmt.Sprintf(" · trace `%s`", id)
		post := apron.MessageParams{RoomID: s.debug, Body: apron.Body{Text: text, Format: apron.Markdown}}
		if err := s.call(ctx, "", "message", post, nil); err != nil {
			s.log.Warn("posting to the debug room", "error", errClass(err))
		}
	}
}
