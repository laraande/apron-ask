package chat_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"encoding/json/jsontext"

	"github.com/apron-chat/apron-server-go/apron"
	"github.com/apron-chat/apron-server-go/aprond/aprondtest"

	"github.com/laraande/apron-ask/internal/answer"
)

// linked is what a request holds of the messages its links point to, one
// line each.
func linked(request answer.Request) []string {
	var lines []string
	for _, l := range request.Linked {
		switch {
		case l.Unread != "":
			lines = append(lines, "unread: "+l.Unread)
		case l.Bot:
			first, _, _ := strings.Cut(l.Text, "\n")
			lines = append(lines, "you: "+first)
		default:
			lines = append(lines, l.By+": "+l.Text)
		}
	}
	return lines
}

// elsewhere is a room that who makes, with a message of theirs in it:
// the room, and the message.
func elsewhere(t *testing.T, who *aprondtest.Client, title string, private bool, text string) (string, apron.LogID) {
	t.Helper()
	room, err := who.CreateRoom(title, private)
	if err != nil {
		t.Fatalf("creating %s: %v", title, err)
	}
	id, err := who.Post(room, text)
	if err != nil {
		t.Fatalf("posting in %s: %v", title, err)
	}
	return room, id
}

// The message an Apron link in a question points to is read with the
// question, whoever wrote it: on the bot's own server, and where the
// asker may read it too.
func TestLinkedMessageIsReadWithTheQuestion(t *testing.T) {
	w := newWorld(t)
	rec := &recorder{}
	w.answerer = rec
	mallory := w.server.Member("mallory") // whom the bot does not answer
	open, first := elsewhere(t, mallory, "protocol", false, "History cannot be asked for around a message.\nOnly before or after one.")
	w.start()
	ask := func(text string) answer.Request {
		t.Helper()
		before := w.answersIn(w.room)
		if _, err := w.lars.Post(w.room, text); err != nil {
			t.Fatal(err)
		}
		eventually(t, "an answer to "+text, func() bool { return w.answersIn(w.room) > before })
		return rec.last()
	}
	url := w.server.WebSocketURL()

	// A public room the bot is not in, and a message by someone it does
	// not answer: the asker can read it, and chose to put it there.
	text := fmt.Sprintf("https://link.apron.chat/#server=%s&room=%s&message=%s What does apron-tui do about this?", url, open, first)
	got := ask(text)
	if want := "mallory: History cannot be asked for around a message.\nOnly before or after one."; strings.Join(linked(got), "|") != want {
		t.Errorf("linked = %q, want %q", linked(got), want)
	}
	if got.Text != text {
		t.Errorf("the message was changed: %q", got.Text)
	}

	// The other form, with no server: this one. And an answer of the bot's own.
	var mine apron.LogID
	var history apron.HistoryResult
	if err := w.lars.Call("history", apron.HistoryParams{RoomID: w.room, Limit: 200}, &history); err != nil {
		t.Fatal(err)
	}
	for _, m := range history.Messages {
		if m.IsNew() && m.From.UserID == botID {
			mine = m.MessageID
		}
	}
	got = ask(fmt.Sprintf("apron:?room=%s&message=%s and apron:?room=%s&message=%s", open, first, w.room, mine))
	if lines := linked(got); len(lines) != 2 || !strings.HasPrefix(lines[0], "mallory: History") || !strings.HasPrefix(lines[1], "you: ") {
		t.Errorf("linked = %q", lines)
	}

	// A message with no link has none, and so has one whose link is to a room alone.
	if got = ask("apron:?room=" + open + " what is this room for?"); len(got.Linked) != 0 {
		t.Errorf("linked = %q for a link to a room", linked(got))
	}
	if strings.Contains(w.logs.String(), "History cannot") || strings.Contains(w.logs.String(), url) {
		t.Errorf("the log holds what a linked message says, or the server's address: %s", w.logs.String())
	}
}

// stays is a connection of a bot that leaves no room: the bot leaves every
// room but its own, so it is in no private room that an asker is not in,
// unless a server keeps it there, or the room is its debug room.
type stays struct{ apron.Conn }

func (c stays) Call(ctx context.Context, method string, params any) (jsontext.Value, error) {
	if method == "room_leave" {
		return jsontext.Value("{}"), nil
	}
	return c.Conn.Call(ctx, method, params)
}

// What the asker could not read themselves is not read for them, and the
// bot looks nowhere but on its own server.
func TestLinkedMessageIsNotReadForWhoCouldNotReadIt(t *testing.T) {
	w := newWorld(t)
	rec := &recorder{}
	w.answerer = rec
	w.wrap = func(c apron.Conn) apron.Conn { return stays{c} }
	mallory := w.server.Member("mallory")
	// A private room the bot is in and the asker is not, and a thread of
	// it that is not private itself: who is not in the room above it does
	// not see it either (§4.2.4).
	secret, hidden := elsewhere(t, mallory, "secret", true, "The launch code is 0000.")
	if err := mallory.Call("room_join", apron.RoomJoinParams{RoomID: secret, UserID: botID}, nil); err != nil {
		t.Fatal(err)
	}
	var made struct {
		RoomID string `json:"room_id"`
	}
	if err := mallory.Call("room_set", map[string]any{"parent_room_id": secret, "title": "more", "private": false}, &made); err != nil {
		t.Fatal(err)
	}
	deeper, err := mallory.Post(made.RoomID, "And the other one is 1111.")
	if err != nil {
		t.Fatal(err)
	}
	if err := mallory.Call("room_join", apron.RoomJoinParams{RoomID: made.RoomID, UserID: botID}, nil); err != nil {
		t.Fatal(err)
	}
	// A private room that neither is in, and a public one.
	apart, unseen := elsewhere(t, mallory, "apart", true, "Nobody else reads this.")
	open, first := elsewhere(t, mallory, "protocol", false, "One.")
	var more []apron.LogID
	for _, text := range []string{"Two.", "Three.", "Four."} {
		id, err := mallory.Post(open, text)
		if err != nil {
			t.Fatal(err)
		}
		more = append(more, id)
	}
	w.start()
	ask := func(text string) []string {
		t.Helper()
		before := w.answersIn(w.room)
		if _, err := w.lars.Post(w.room, text); err != nil {
			t.Fatal(err)
		}
		eventually(t, "an answer to "+text, func() bool { return w.answersIn(w.room) > before })
		return linked(rec.last())
	}
	const closed = "unread: it is in a room that is not open to both the asker and apron-ask, or that is not there"
	for what, text := range map[string]string{
		"a private room the asker is not in":            fmt.Sprintf("apron:?room=%s&message=%s what is the code?", secret, hidden),
		"a thread of a private room":                    fmt.Sprintf("apron:?room=%s&message=%s and this?", made.RoomID, deeper),
		"a private room the bot is not in":              fmt.Sprintf("apron:?room=%s&message=%s and this?", apart, unseen),
		"a room that is not there":                      "apron:?room=nowhere&message=12 and this?",
		"a message of a private room, named in another": fmt.Sprintf("apron:?room=%s&message=%s and this?", open, hidden),
	} {
		got := ask(text)
		want := closed
		if strings.HasPrefix(what, "a message of a private room") {
			want = "unread: there is no message with that id in that room"
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%s: linked = %q, want %q", what, got, want)
		}
	}
	// Once the asker is in the private room, its message and its thread's
	// are theirs to read: nothing else about the links changed.
	if err := mallory.Call("room_join", apron.RoomJoinParams{RoomID: secret, UserID: "lars"}, nil); err != nil {
		t.Fatal(err)
	}
	joined := ask(fmt.Sprintf("apron:?room=%s&message=%s and apron:?room=%s&message=%s now?", secret, hidden, made.RoomID, deeper))
	if want := "mallory: The launch code is 0000.|mallory: And the other one is 1111."; strings.Join(joined, "|") != want {
		t.Errorf("in the private room: linked = %q, want %q", joined, want)
	}
	before := len(rec.requests) - 1
	// Another server is not looked at, whatever its room is called here.
	got := ask(fmt.Sprintf("https://link.apron.chat/#server=wss://chat.example.org/ws&room=%s&message=%s what is this?", open, first))
	if want := "unread: it points to another chat server, and apron-ask reads only the one it is on"; strings.Join(got, "|") != want {
		t.Errorf("another server: linked = %q, want %q", got, want)
	}
	// The first three links of a message are read.
	got = ask(fmt.Sprintf("apron:?room=%[1]s&message=%[2]s apron:?room=%[1]s&message=%[3]s apron:?room=%[1]s&message=%[4]s apron:?room=%[1]s&message=%[5]s which?", open, first, more[0], more[1], more[2]))
	if want := "mallory: One.|mallory: Two.|mallory: Three.|unread: apron-ask reads the first 3 links of a message"; strings.Join(got, "|") != want {
		t.Errorf("four links: linked = %q, want %q", got, want)
	}
	for i, request := range rec.requests {
		for _, secret := range []string{"launch code", "1111", "Nobody else"} {
			if i != before && strings.Contains(fmt.Sprint(request), secret) {
				t.Errorf("request %d holds %q, which the asker could not read then", i, secret)
			}
		}
	}
}

// Only the people the bot answers get a link read: a link posted by
// someone else is not looked at.
func TestLinksOfThoseNotAnsweredAreNotLookedAt(t *testing.T) {
	w := newWorld(t)
	rec := &recorder{}
	w.answerer = rec
	mallory := w.server.Member("mallory")
	if err := mallory.Call("room_join", apron.RoomJoinParams{RoomID: w.room}, nil); err != nil {
		t.Fatal(err)
	}
	open, first := elsewhere(t, mallory, "protocol", false, "One.")
	w.start()
	if _, err := mallory.Post(w.room, fmt.Sprintf("apron:?room=%s&message=%s what is this?", open, first)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.lars.Post(w.room, "How do I find a room?"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "an answer to lars", func() bool { return w.answersIn(w.room) > 0 })
	if len(rec.requests) != 1 || len(rec.last().Linked) != 0 {
		t.Errorf("requests = %+v", rec.requests)
	}
}
