// Package chat is the bot in the chat room. It answers each question
// asked in one room there, as a reply to it. Someone who wants to go on
// starts a thread under that room: the bot joins it, answers every message
// of theirs in it without being mentioned, and ends the conversation when
// they leave.
//
// It is a bot of package apron/bot, on whatever connection its Dialer
// opens. What it keeps between runs is in one folder: its place in the log
// (the bot's Cursor) and its open threads (sessions.json), with ids and
// times only.
package chat

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/apron-chat/apron-server-go/apron"
	"github.com/apron-chat/apron-server-go/apron/bot"
	"github.com/apron-chat/apron-server-go/apron/feed"

	"github.com/laraande/apron-ask/internal/answer"
	"github.com/laraande/apron-ask/internal/trace"
)

// Options configure a Service.
type Options struct {
	// Room is the room questions are asked in: its room_id or its title.
	Room string
	// Allow are the user_ids the bot answers.
	Allow []string
	// StateDir is the folder the bot keeps its place and its sessions in.
	StateDir string
	// MaxQuestionAge is how old a question may be when the bot gets to it;
	// 0 is an hour.
	MaxQuestionAge time.Duration
	// SessionIdle is how long a thread may go without an answer of the
	// bot's before its session ends, as it does when the asker leaves:
	// someone who closes their client has not left. 0 is never.
	SessionIdle time.Duration
	// FollowUp is how long after an answer in the ask room a message of
	// its asker's that replies to nothing still continues the
	// conversation. 0 is 15 minutes; less than 0 is never, and then each
	// such message is a new question.
	FollowUp time.Duration
	// DebugRoom is the room the bot posts what each answer took to: its
	// room_id or its title, made when there is none. Empty is no such room.
	// Where the ask room is private the bot makes none, and takes only
	// the room with this room_id (openDebug).
	DebugRoom string
	// Version is the version of the bot, as its build names it. The first
	// time a version runs with a state folder, the bot says so in the ask
	// room, with News under it: what is new in that version, as markdown.
	// Empty is a build with no version, which announces nothing.
	Version string
	News    string
	// Addressed makes the bot answer, in the ask room, only what is meant
	// for it (addressed.go): a room where the people it answers also talk
	// to each other. It is then given what they said before a message
	// (answer.Request.Around). Not set, it answers every message of
	// theirs there. In a thread of its own it answers every message
	// either way.
	Addressed bool
	// Server is the address of the bot's server, as the bot dials it. An
	// Apron link in a question that names a server is read only when it
	// names this one (linked.go). It is compared, and never logged or
	// given to the model. Empty reads only links that name no server.
	Server string
	// Name is the name the bot gives its account (§3.3.2) as it starts,
	// when the account has another: the choice of whoever runs the bot,
	// and never the model's. A server may refuse a name or alter it, and
	// the bot then answers under the name the account has. Empty leaves
	// the account's name as it is.
	Name string
	// Traces, if set, keeps all that went into each answer.
	Traces *trace.Store
	// Answerer makes the answers.
	Answerer answer.Answerer
	// Log gets what the bot does, without what anyone wrote, the server's
	// address, or the token. Nil discards it.
	Log *slog.Logger
}

// requestTimeout bounds each request to the server.
const requestTimeout = 15 * time.Second

// Service is the running bot.
type Service struct {
	options Options
	log     *slog.Logger
	store   *store
	bot     *bot.Bot

	// ready is closed once room is set, which the handlers wait for.
	ready chan struct{}
	room  string
	// debug is the debug room's room_id, "" when there is none.
	debug string

	// queues holds the work of each room, so that one answer is written
	// at a time in it.
	mu     sync.Mutex
	queues map[string]*queue
	// closing is set once the bot stops: no work is queued after that.
	closing bool
	// flagged holds who has marked which answer as wrong.
	flagged map[string]bool
	work    sync.WaitGroup

	cursor *cursor

	// ctx ends when the bot is closed: the work in the queues runs under
	// it, not under the context of what queued it.
	ctx    context.Context
	cancel context.CancelFunc

	// bots remembers, for a while, whether a user is a bot, and strangers
	// who has been logged as someone the bot does not answer.
	botsMu    sync.Mutex
	bots      map[string]botCheck
	strangers map[string]bool

	// seen is what the rooms showed of the bot's answers as it caught up.
	seen answers
}

// botCheck is whether a user was a bot when the bot last asked.
type botCheck struct {
	bot bool
	at  time.Time
}

// botCheckFor is how long a botCheck is good for.
const botCheckFor = 10 * time.Minute

// cursor is the bot's place in the log, in a file. Once it is closed it
// saves nothing more, and close waits for a save that is being written, so
// that nothing is written to the state folder after Close returns.
type cursor struct {
	file feed.Cursor

	mu     sync.Mutex
	closed bool
}

func (c *cursor) Load(ctx context.Context) (apron.LogID, error) { return c.file.Load(ctx) }

func (c *cursor) Save(ctx context.Context, id apron.LogID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	return c.file.Save(ctx, id)
}

func (c *cursor) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
}

// Start connects the bot with dial, joins the room, and starts answering.
// It returns once the bot is ready, or with why it is not.
func Start(ctx context.Context, dial apron.Dialer, o Options) (*Service, error) {
	if o.Answerer == nil || o.Room == "" || o.StateDir == "" {
		return nil, errors.New("chat: Room, StateDir and Answerer are required")
	}
	if o.MaxQuestionAge <= 0 {
		o.MaxQuestionAge = time.Hour
	}
	if o.FollowUp == 0 {
		o.FollowUp = 15 * time.Minute
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if err := os.MkdirAll(o.StateDir, 0o700); err != nil {
		return nil, fmt.Errorf("chat: making the state folder: %w", err)
	}
	st, err := openStore(filepath.Join(o.StateDir, "sessions.json"))
	if err != nil {
		return nil, fmt.Errorf("chat: reading the sessions: %w", err)
	}
	s := &Service{
		options: o, log: o.Log, store: st, ready: make(chan struct{}),
		queues: map[string]*queue{}, flagged: map[string]bool{}, bots: map[string]botCheck{}, strangers: map[string]bool{},
		cursor: &cursor{file: feed.File(filepath.Join(o.StateDir, "cursor"))},
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.bot, err = bot.Start(dial, bot.Options{
		OnMessage: s.onMessage,
		OnEvent:   s.onEvent,
		OnFrame:   s.onFrame,
		OnError: func(_ context.Context, _ *bot.Bot, err error) {
			s.log.Warn("recovering", "error", errClass(err))
		},
		Cursor: s.cursor,
	})
	if err != nil {
		s.cancel()
		return nil, err
	}
	if err := s.enter(ctx); err != nil {
		s.Close()
		return nil, err
	}
	close(s.ready)
	if o.SessionIdle > 0 {
		s.work.Go(s.expire)
	}
	return s, nil
}

// expire ends the sessions of the threads that have been idle too long,
// now and from time to time, until the bot is closed.
func (s *Service) expire() {
	idle := s.options.SessionIdle
	every := time.NewTicker(min(max(idle/4, 20*time.Millisecond), 10*time.Minute))
	defer every.Stop()
	for {
		for _, session := range s.store.all() {
			if time.Since(session.LastActive) <= idle {
				continue
			}
			s.enqueue(session.Thread, func() {
				// An answer written meanwhile keeps the session.
				if now, ok := s.store.get(session.Thread); ok && time.Since(now.LastActive) > idle {
					s.end(s.ctx, now, "idle")
				}
			})
		}
		select {
		case <-s.ctx.Done():
			return
		case <-every.C:
		}
	}
}

// enter finds the room, joins it, leaves every other room the bot is in
// that is not one of its threads, and takes up the threads started while
// it was away.
func (s *Service) enter(ctx context.Context) error {
	s.seen.forget()
	var rooms apron.RoomListResult
	if err := s.call(ctx, "", "room_list", apron.RoomListParams{}, &rooms); err != nil {
		return fmt.Errorf("chat: listing the rooms: %s", errClass(err))
	}
	var matches []apron.RoomView
	for _, r := range slices.Concat(rooms.Joined, rooms.NotJoined) {
		if r.RoomID == s.options.Room || !r.IsThread() && strings.EqualFold(r.Title, s.options.Room) {
			matches = append(matches, r)
		}
	}
	switch len(matches) {
	case 0:
		return fmt.Errorf("chat: the server shows the bot no room with the id or title %q", s.options.Room)
	case 1:
	default:
		return fmt.Errorf("chat: %d rooms have the id or title %q; set room to a room_id", len(matches), s.options.Room)
	}
	s.room = matches[0].RoomID
	if err := s.call(ctx, "", "room_join", apron.RoomJoinParams{RoomID: s.room}, nil); err != nil {
		return fmt.Errorf("chat: joining the room: %s", errClass(err))
	}
	visibility := "public"
	if matches[0].Private {
		visibility = "private"
	}
	answers := "all"
	if s.options.Addressed {
		answers = "addressed"
	}
	s.log.Info("ready", "room", s.room, "visibility", visibility, "bot", s.bot.UserID(), "allowed", len(s.options.Allow), "answers", answers, "open_threads", len(s.store.all()))
	s.rename(ctx)
	s.openDebug(ctx, rooms, matches[0])
	s.announce(ctx)
	s.resume(ctx)
	for _, r := range rooms.Joined {
		_, mine := s.store.get(r.RoomID)
		if r.RoomID == s.room || r.RoomID == s.debug || mine || r.ParentRoomID == s.room && s.adopt(ctx, r.RoomID) {
			continue
		}
		s.leave(ctx, r.RoomID, "not the bot's room")
	}
	s.adoptAll(ctx)
	return nil
}

// rename gives the bot's account the name in the options (§3.3.2), unless
// it has that name already, before the bot says anything. A server that
// refuses the name, or that answers with another than the one asked for,
// is only logged: the bot answers under the name its account has.
func (s *Service) rename(ctx context.Context) {
	want := s.options.Name
	if want == "" || s.bot.Identity().Name == want {
		return
	}
	var result struct {
		You apron.CurrentUser `json:"you"`
	}
	if err := s.call(ctx, "", "me", apron.MeParams{Name: apron.To(want)}, &result); err != nil {
		s.log.Warn("the bot's name is not changed", "asked", want, "why", errClass(err))
		return
	}
	if got := result.You.Name; got != want {
		s.log.Warn("the server gave the bot another name than the one asked for", "asked", want, "name", got)
		return
	}
	s.log.Info("took the name", "name", want)
}

// maxNews bounds what an announcement says is new, in bytes: a server
// takes only so long a message.
const maxNews = 4000

// announce says in the ask room that a version of the bot runs there,
// and what is new in it, the first time that version runs with this state
// folder. A restart of the same version says nothing, and neither does a
// build with no version. The text is the bot's own, from its build: no
// one's message and nothing of the model's.
func (s *Service) announce(ctx context.Context) {
	version, was := s.options.Version, s.store.version()
	if version == "" || version == was {
		return
	}
	text := "**apron-ask " + version + "** is answering here now"
	if was != "" {
		text += ", in place of " + was
	}
	text += "."
	if news := strings.TrimSpace(s.options.News); news != "" {
		if len(news) > maxNews {
			news = strings.ToValidUTF8(news[:maxNews], "") + "…"
		}
		text += "\n\n" + news
	}
	post := apron.MessageParams{RoomID: s.room, Body: apron.Body{Text: text, Format: apron.Markdown}}
	if err := s.call(ctx, "version-"+was+"-"+version, "message", post, nil); err != nil {
		s.log.Warn("saying which version this is", "error", errClass(err))
		return
	}
	if err := s.store.setVersion(version); err != nil {
		s.log.Error("saving the version that was announced", "error", err.Error())
	}
	s.log.Info("announced the version", "version", version, "was", was)
}

// Room is the room_id of the room questions are asked in.
func (s *Service) Room() string { return s.room }

// UserID is the bot's user_id.
func (s *Service) UserID() string { return s.bot.UserID() }

// Done is closed once the bot has stopped: after Close, or because the
// server will not have it again, as Err tells.
func (s *Service) Done() <-chan struct{} { return s.bot.Done() }

// Err is why the bot stopped, as a kind of error that is safe to log.
func (s *Service) Err() string { return errClass(s.bot.Err()) }

// Close stops the bot, and waits for the answers it was writing.
func (s *Service) Close() {
	s.bot.Close()
	s.cancel()
	s.finish()
	s.cursor.close()
}

// finish waits for the work that is queued, and lets none be queued after
// it. The bot's library does not wait for a handler when it closes, so one
// may still be on its way to a queue with a message. Without this, that
// work would start when nothing waits for it any more, beside a state that
// is being closed, and it would be added to what is waited for while that
// is waited for, which a WaitGroup does not allow. A message left so is
// answered when the bot starts again, like any it did not get to.
func (s *Service) finish() {
	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()
	s.work.Wait()
}

// callIDer is a connection that takes a request's id from its caller, as
// client.Conn does.
type callIDer interface {
	CallID(ctx context.Context, id, method string, params any) (jsontext.Value, error)
}

// call sends a request, and decodes its result into result unless it is
// nil. With an id, the request carries it where the connection lets a
// caller choose: the server then carries out a request sent twice once
// (§1.2), so an id is made from what the request is for.
func (s *Service) call(ctx context.Context, id, method string, params, result any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	conn, err := s.bot.Conn()
	if err != nil {
		return err
	}
	var raw jsontext.Value
	if c, ok := conn.(callIDer); ok && id != "" {
		raw, err = c.CallID(ctx, id, method, params)
	} else {
		raw, err = conn.Call(ctx, method, params)
	}
	if err != nil || result == nil {
		return err
	}
	return json.Unmarshal(raw, result)
}

// roomSet are the params of room_set as a client sends them (§4.2.4).
type roomSet struct {
	RoomID       string `json:"room_id,omitempty"`
	ParentRoomID string `json:"parent_room_id,omitempty"`
	Private      bool   `json:"private,omitempty"`
	Title        string `json:"title,omitempty"`
	Description  string `json:"description,omitempty"`
}

// allowed reports whether m is a new message the bot may act on: from
// someone on the allowlist, who is not a bot or a system identity.
func (s *Service) allowed(ctx context.Context, m apron.Message) bool {
	from := m.From
	return m.IsNew() && !m.Body.IsZero() &&
		!strings.HasPrefix(from.UserID, "~") &&
		from.UserID != s.bot.UserID() &&
		slices.Contains(s.options.Allow, from.UserID) &&
		!slices.Contains(from.Roles, "bot") &&
		!s.isBot(ctx, from.UserID)
}

// isBot reports whether the user holds the role bot now, or cannot be
// shown to be a person. A message's from is the user as recorded, which a
// server may record without roles, as aprond does, so the bot asks for the
// user as it is, among the members of the room, the one place a client
// learns of others' roles (§4.2.1). Someone who posts in the room without
// having joined it is not listed, and is not answered.
func (s *Service) isBot(ctx context.Context, userID string) bool {
	s.botsMu.Lock()
	known, ok := s.bots[userID]
	s.botsMu.Unlock()
	if ok && time.Since(known.at) < botCheckFor {
		return known.bot
	}
	var rooms apron.RoomListResult
	if err := s.call(ctx, "", "room_list", apron.RoomListParams{RoomID: s.room, Members: true, UserID: userID}, &rooms); err != nil {
		s.log.Warn("looking up a user's roles; not answering", "user", userID, "error", errClass(err))
		return true
	}
	found, isBot := false, false
	for _, u := range rooms.Users {
		if u.UserID == userID {
			found, isBot = true, slices.Contains(u.Roles, "bot")
		}
	}
	if !found {
		s.log.Info("not answering someone who has not joined the room", "user", userID)
		return true
	}
	s.botsMu.Lock()
	s.bots[userID] = botCheck{bot: isBot, at: time.Now()}
	s.botsMu.Unlock()
	return isBot
}

// onMessage gets each message that is not the bot's own. It makes only
// the requests the server answers at once; the answer is written in the
// room's queue.
func (s *Service) onMessage(ctx context.Context, b *bot.Bot, m apron.Message) {
	select {
	case <-s.ready:
	case <-ctx.Done():
		return
	}
	if !s.allowed(ctx, m) {
		s.stranger(m)
		return
	}
	switch session, mine := s.store.get(m.RoomID); {
	case m.RoomID == s.room:
		if int64(m.MessageID) <= s.store.askAnswered() || s.tooOld(m) {
			return
		}
		if !b.Live(m) && s.answeredBefore(ctx, m) {
			return
		}
		if b.Live(m) && (!s.options.Addressed || debugRequest(m.Body.Text) || s.spokenTo(ctx, m)) {
			// The moment for a reaction has passed for one read on catching
			// up, and a message that may not be for the bot gets none.
			if err := s.call(ctx, "react-"+m.MessageID.String(), "reactions", &apron.ReactionsParams{MessageID: m.MessageID, Emojis: []string{"👀"}}, nil); err != nil {
				s.log.Warn("reacting", "message", m.MessageID.String(), "error", errClass(err))
			}
		}
		if debugRequest(m.Body.Text) {
			s.enqueue(s.room, func() { s.showDebug(s.ctx, s.room, m) })
			return
		}
		s.enqueue(s.room, func() { s.answer(s.ctx, s.room, m) })
	case mine:
		if int64(m.MessageID) <= session.Answered || s.tooOld(m) {
			return
		}
		if !b.Live(m) && s.answeredBefore(ctx, m) {
			return
		}
		if debugRequest(m.Body.Text) {
			s.enqueue(m.RoomID, func() { s.showDebug(s.ctx, m.RoomID, m) })
			return
		}
		s.enqueue(m.RoomID, func() { s.answer(s.ctx, m.RoomID, m) })
	}
}

// stranger logs, once for each of them, that someone who wrote in the ask
// room or a thread of the bot's is not on the allowlist, so that whoever
// runs the bot can tell why they got no answer. It logs who, never what
// they wrote.
func (s *Service) stranger(m apron.Message) {
	id := m.From.UserID
	_, mine := s.store.get(m.RoomID)
	if !m.IsNew() || m.Body.IsZero() || id == s.bot.UserID() || strings.HasPrefix(id, "~") ||
		slices.Contains(s.options.Allow, id) || m.RoomID != s.room && !mine {
		return
	}
	s.botsMu.Lock()
	known := s.strangers[id]
	s.strangers[id] = true
	s.botsMu.Unlock()
	if !known {
		s.log.Info("not answering someone who is not on the allowlist", "user", id)
	}
}

// tooOld reports whether m is older than the bot answers, as one it reads
// after a long time away is.
func (s *Service) tooOld(m apron.Message) bool {
	age := time.Since(m.Created())
	if age <= s.options.MaxQuestionAge {
		return false
	}
	s.log.Info("skipping a message that is too old", "message", m.MessageID.String(), "age", age.Round(time.Second).String())
	return true
}

// queue is the work of one room, done in the order it came.
type queue struct {
	jobs    []func()
	running bool
}

// enqueue adds work to a room's queue, so that one answer is written at a
// time in a room, in the order the messages came.
func (s *Service) enqueue(roomID string, job func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return
	}
	q := s.queues[roomID]
	if q == nil {
		q = &queue{}
		s.queues[roomID] = q
	}
	q.jobs = append(q.jobs, job)
	if q.running {
		return
	}
	q.running = true
	s.work.Go(func() {
		for {
			s.mu.Lock()
			if len(q.jobs) == 0 {
				q.running = false
				delete(s.queues, roomID)
				s.mu.Unlock()
				return
			}
			job := q.jobs[0]
			q.jobs = q.jobs[1:]
			s.mu.Unlock()
			job()
		}
	})
}

// answer answers m in its room, the ask room or a thread, once: a message
// answered already, or one of a session that has ended, gets nothing.
func (s *Service) answer(ctx context.Context, roomID string, m apron.Message) {
	session, mine := s.store.get(roomID)
	switch {
	case ctx.Err() != nil:
		return
	case roomID == s.room && int64(m.MessageID) <= s.store.askAnswered():
		return
	case roomID != s.room && (!mine || int64(m.MessageID) <= session.Answered):
		return
	}
	log := s.log.With("room", roomID, "message", m.MessageID.String(), "asker", m.From.UserID)
	// Where people also talk to each other, the message may be no one's
	// to answer, or the model's to weigh.
	weighed, unsure := roomID == s.room && s.options.Addressed, false
	var room []apron.Message
	if weighed {
		room = s.latest(ctx)
		if !s.spokenTo(ctx, m) {
			if !s.named(m.Body.Text) && s.carried(ctx, room, m) == 0 {
				log.Debug("not meant for the bot")
				s.answered(roomID, session, m)
				return
			}
			unsure = true
		}
	}
	if !unsure {
		if err := s.bot.Typing(ctx, roomID, 30*time.Second); err != nil {
			log.Debug("showing typing", "error", errClass(err))
		}
	}
	if roomID != s.room && session.Answered == 0 && m.ReplyTo.MessageID != 0 {
		// A thread's first post replies to what the thread continues. Where
		// it replies to nothing, what the thread's title named stands.
		session.Root = int64(m.ReplyTo.MessageID)
	}
	started := time.Now()
	request := answer.Request{Room: roomID, Asker: m.From.UserID, Text: m.Body.Text, Prior: s.prior(ctx, roomID, session, m), Unsure: unsure}
	if weighed {
		request.Around = s.around(ctx, room, m, request.Prior)
	}
	request.Linked = s.linked(ctx, m, request.Prior)
	result, failed := s.options.Answerer.Answer(ctx, request)
	took := time.Since(started)
	// keep saves the trace, with the message the answer was posted as.
	keep := func(answerID string) {
		if s.options.Traces == nil {
			return
		}
		record := trace.Record{Question: m.Body.Text}
		if result.Trace != nil {
			record = *result.Trace
		}
		record.ID, record.Time, record.Room, record.Thread, record.Asker = m.MessageID.String(), started, roomID, roomID != s.room, m.From.UserID
		record.Answer, record.AnswerID, record.Seconds, record.Pass = result.Text, answerID, took.Seconds(), answerID == ""
		if failed != nil && record.Error == "" {
			record.Error = failed.Error()
		}
		result.Trace = &record
		if err := s.options.Traces.Save(record); err != nil {
			log.Error("saving the trace", "error", err.Error())
			result.Trace = nil
		}
	}
	if result.Pass || unsure && failed != nil {
		if ctx.Err() != nil {
			return
		}
		// Nothing is posted under a message that was not for the bot, or
		// that may not have been and could not be weighed.
		if failed != nil {
			log.Error("weighing a message", "error", failed.Error())
		}
		result.Text = ""
		s.answered(roomID, session, m)
		log.Info("passed on", "seconds", fmt.Sprintf("%.1f", took.Seconds()))
		keep("")
		return
	}
	if failed != nil {
		if ctx.Err() != nil {
			return
		}
		log.Error("answering", "error", failed.Error())
		result.Text = "_I could not answer that: something went wrong on my side._"
	}
	// The answer replies to the message it answers, which tells the asker.
	var posted apron.MessageResult
	post := apron.MessageParams{RoomID: roomID, ReplyTo: m.Ref(), Body: apron.Body{Text: result.Text, Format: apron.Markdown}}
	if err := s.call(ctx, "answer-"+m.MessageID.String(), "message", post, &posted); err != nil {
		log.Error("posting the answer", "error", errClass(err))
		return
	}
	s.answered(roomID, session, m)
	log.Info("answered", "thread", roomID != s.room, "seconds", fmt.Sprintf("%.1f", took.Seconds()))
	keep(posted.MessageID.String())
	s.report(ctx, roomID, m, posted.MessageID, result, took, failed)
}

// answered saves that m, of the ask room or of a session's thread, has
// its answer.
func (s *Service) answered(roomID string, session Session, m apron.Message) {
	var err error
	if roomID == s.room {
		err = s.store.setAskAnswered(int64(m.MessageID))
	} else {
		session.Answered = int64(m.MessageID)
		session.LastActive = time.Now()
		err = s.store.put(session)
	}
	if err != nil {
		s.log.Error("saving what was answered", "message", m.MessageID.String(), "error", err.Error())
	}
}

// prior returns the conversation before m, oldest first, for the prompt:
// the question and answer in the ask room that a thread, or a reply,
// continues, and then what was said in the thread. A question in the ask
// room that replies to nothing continues what its asker and the bot said
// just before (carried). Only messages of the people the bot answers, and
// its own answers, are part of it: what anyone else wrote never reaches
// the model.
func (s *Service) prior(ctx context.Context, roomID string, session Session, m apron.Message) []answer.Turn {
	if roomID == s.room {
		if m.ReplyTo.MessageID != 0 {
			return s.chain(ctx, m.ReplyTo.MessageID)
		}
		return s.chain(ctx, s.carried(ctx, s.latest(ctx), m))
	}
	turns := s.chain(ctx, apron.LogID(session.Root))
	var history apron.HistoryResult
	if err := s.call(ctx, "", "history", apron.HistoryParams{RoomID: roomID, Limit: 200}, &history); err != nil {
		s.log.Warn("reading a thread", "thread", roomID, "error", errClass(err))
		return turns
	}
	self := s.bot.UserID()
	// A request for the debug log, and the links it got, are no part of
	// the conversation.
	var requests []apron.LogID
	for _, old := range history.Messages {
		switch {
		case !old.IsNew() || old.MessageID >= m.MessageID || old.Body.Text == "":
		case old.From.UserID == self:
			if !slices.Contains(requests, old.ReplyTo.MessageID) {
				turns = append(turns, answer.Turn{Assistant: true, Text: old.Body.Text})
			}
		case debugRequest(old.Body.Text):
			requests = append(requests, old.MessageID)
		case s.allowed(ctx, old):
			turns = append(turns, answer.Turn{Text: old.Body.Text})
		}
	}
	return turns
}

// maxChain is how many messages of a chain of replies are followed back.
const maxChain = 24

// recent is how many of the ask room's latest messages are looked through
// for an answer to a question, or for what a thread was started on.
const recent = 100

// chain returns the conversation in the ask room that the message id
// ends, oldest first: each message replies to the one before it, back to
// a question that replies to nothing, and from there to what that
// question carried on from (carried), if anything. Where it ends at a
// question, the bot's answer to it is added. It stops at a message of
// someone the bot does not answer, and holds no request for the debug
// log; nothing when id names no message.
func (s *Service) chain(ctx context.Context, id apron.LogID) []answer.Turn {
	self := s.bot.UserID()
	var messages, room []apron.Message
	for len(messages) < maxChain {
		m, ok := s.message(ctx, id)
		if !ok || m.From.UserID != self && !s.allowed(ctx, m) {
			break
		}
		messages = append(messages, m)
		if id = m.ReplyTo.MessageID; id == 0 && m.From.UserID != self {
			if room == nil {
				room = s.latest(ctx)
			}
			id = s.carried(ctx, room, m)
		}
	}
	if len(messages) == 0 {
		return nil
	}
	slices.Reverse(messages)
	if last := messages[len(messages)-1]; last.From.UserID != self {
		if reply, ok := s.answerTo(ctx, last.MessageID); ok {
			messages = append(messages, reply)
		}
	}
	var turns []answer.Turn
	for i := 0; i < len(messages); i++ {
		m := messages[i]
		if m.From.UserID != self && debugRequest(m.Body.Text) {
			// Neither it nor the links it got are part of the conversation.
			if i+1 < len(messages) && messages[i+1].From.UserID == self {
				i++
			}
			continue
		}
		turns = append(turns, answer.Turn{Assistant: m.From.UserID == self, Text: m.Body.Text})
		// A question that was replied to itself, and not its answer, was
		// answered all the same.
		if i+1 < len(messages) && m.From.UserID != self && messages[i+1].From.UserID != self {
			if reply, ok := s.answerTo(ctx, m.MessageID); ok {
				turns = append(turns, answer.Turn{Assistant: true, Text: reply.Body.Text})
			}
		}
	}
	return turns
}

// carried returns the answer of the bot's that the question m of the ask
// room continues without saying so, 0 for none: m replies to nothing, and
// it is the bot's latest answer before m to a question of the same
// asker's, given no longer than FollowUp before m. Someone who goes on
// typing after an answer is still in that conversation, though only a
// reply says it. room is the ask room's latest messages.
func (s *Service) carried(ctx context.Context, room []apron.Message, m apron.Message) apron.LogID {
	if m.ReplyTo.MessageID != 0 || s.options.FollowUp < 0 {
		return 0
	}
	self := s.bot.UserID()
	var found apron.LogID
	for _, reply := range room {
		if reply.From.UserID != self || reply.MessageID >= m.MessageID || reply.MessageID <= found {
			continue
		}
		if m.Created().Sub(reply.Created()) > s.options.FollowUp {
			continue
		}
		at := slices.IndexFunc(room, func(q apron.Message) bool { return q.MessageID == reply.ReplyTo.MessageID })
		// The links a request for the debug log got are no answer.
		if at < 0 || room[at].From.UserID != m.From.UserID || debugRequest(room[at].Body.Text) {
			continue
		}
		found = reply.MessageID
	}
	return found
}

// latest returns the ask room's latest messages, as they were first
// posted and with text.
func (s *Service) latest(ctx context.Context) []apron.Message {
	var history apron.HistoryResult
	if err := s.call(ctx, "", "history", apron.HistoryParams{RoomID: s.room, Limit: recent}, &history); err != nil {
		s.log.Warn("reading the room", "error", errClass(err))
		return nil
	}
	return slices.DeleteFunc(history.Messages, func(m apron.Message) bool { return !m.IsNew() || m.Body.Text == "" })
}

// answerTo returns the bot's answer to a question of the ask room, among
// the room's latest messages.
func (s *Service) answerTo(ctx context.Context, question apron.LogID) (apron.Message, bool) {
	for _, m := range s.latest(ctx) {
		if m.From.UserID == s.bot.UserID() && m.ReplyTo.MessageID == question {
			return m, true
		}
	}
	return apron.Message{}, false
}

// startedOn returns the message of the ask room that a thread with this
// title was started on, 0 for none. A client that starts a thread from a
// message titles it with the message's first line, cut short, and the
// asker may type more after it; the first post in the thread is meant to
// reply to the message, and this is for when it does not. Of the room's
// latest questions and answers, it is the one whose first line shares
// the longest beginning with the title, the newest of equals.
func (s *Service) startedOn(ctx context.Context, title string) int64 {
	want := plain(title)
	if len(want) == 0 {
		return 0
	}
	var found apron.LogID
	longest := 0
	for _, m := range s.latest(ctx) {
		if m.From.UserID != s.bot.UserID() && (!s.allowed(ctx, m) || debugRequest(m.Body.Text)) {
			continue
		}
		line := plain(firstLine(m.Body.Text))
		n := 0
		for n < len(want) && n < len(line) && want[n] == line[n] {
			n++
		}
		if !sameStart(n, len(want), len(line)) {
			continue
		}
		if n > longest || n == longest && m.MessageID > found {
			found, longest = m.MessageID, n
		}
	}
	return int64(found)
}

// message returns a message of the ask room, as it was first posted.
func (s *Service) message(ctx context.Context, id apron.LogID) (apron.Message, bool) {
	return s.messageIn(ctx, s.room, id)
}

// messageIn is the message with an id in a room that the bot may see,
// when it is one with text.
func (s *Service) messageIn(ctx context.Context, roomID string, id apron.LogID) (apron.Message, bool) {
	if id == 0 {
		return apron.Message{}, false
	}
	var history apron.HistoryResult
	if err := s.call(ctx, "", "history", apron.HistoryParams{RoomID: roomID, After: apron.At(id), Before: apron.At(id)}, &history); err != nil {
		return apron.Message{}, false
	}
	for _, m := range history.Messages {
		if m.MessageID == id && m.IsNew() && m.Body.Text != "" {
			return m, true
		}
	}
	return apron.Message{}, false
}

// onFrame gets the frames that are not records. A room_update tells of a
// new thread of the ask room, which the bot joins when it is a
// conversation with someone it answers; the server frame of a new
// connection, that some may have been made while the bot was away.
func (s *Service) onFrame(ctx context.Context, _ *bot.Bot, f apron.Frame) {
	head, err := f.Head()
	if err != nil || head.Method != "room_update" && head.Method != "server" {
		return
	}
	select {
	case <-s.ready:
	case <-ctx.Done():
		return
	}
	if head.Method == "server" {
		// A new connection: an answer the last one did not take is posted
		// again, and threads made meanwhile are taken up.
		s.resume(ctx)
		s.adoptAll(ctx)
		return
	}
	var update apron.RoomUpdate
	if err := json.Unmarshal(head.Params, &update); err != nil {
		return
	}
	for _, r := range update.Updated {
		if _, mine := s.store.get(r.RoomID); r.ParentRoomID == s.room && !mine {
			s.adopt(ctx, r.RoomID)
		}
	}
}

// adoptAll joins the threads of the ask room that are conversations the
// bot is not in yet.
func (s *Service) adoptAll(ctx context.Context) {
	var rooms apron.RoomListResult
	if err := s.call(ctx, "", "room_list", apron.RoomListParams{ParentRoomID: s.room}, &rooms); err != nil {
		s.log.Warn("listing the threads", "error", errClass(err))
		return
	}
	for _, r := range slices.Concat(rooms.Joined, rooms.NotJoined) {
		if _, mine := s.store.get(r.RoomID); !mine && r.ParentRoomID == s.room {
			s.adopt(ctx, r.RoomID)
		}
	}
}

// resume answers what the bot left unanswered in the ask room and in its
// sessions' threads. A question it was answering when it stopped, or
// whose answer the connection did not take, is behind the cursor and
// never comes to onMessage again; one that has a reply of the bot's is
// answered, whatever the bot saved.
func (s *Service) resume(ctx context.Context) {
	self := s.bot.UserID()
	places := map[string]int64{s.room: s.store.askAnswered()}
	for _, session := range s.store.all() {
		places[session.Thread] = session.Answered
	}
	for roomID, after := range places {
		var history apron.HistoryResult
		if err := s.call(ctx, "", "history", apron.HistoryParams{RoomID: roomID, Limit: 100}, &history); err != nil {
			s.log.Warn("looking for what was left unanswered", "room", roomID, "error", errClass(err))
			continue
		}
		replied := map[apron.LogID]bool{}
		for _, m := range history.Messages {
			if m.From.UserID == self {
				replied[m.ReplyTo.MessageID] = true
			}
		}
		slices.SortFunc(history.Messages, func(a, b apron.Message) int { return cmp.Compare(a.MessageID, b.MessageID) })
		for _, m := range history.Messages {
			if int64(m.MessageID) <= after || replied[m.MessageID] || debugRequest(m.Body.Text) || !s.allowed(ctx, m) || s.tooOld(m) {
				continue
			}
			// Where people also talk to each other, whether it is the
			// bot's to answer is found out as it is taken up (answer).
			s.log.Info("taking up what was left unanswered", "room", roomID, "message", m.MessageID.String())
			s.enqueue(roomID, func() { s.answer(s.ctx, roomID, m) })
		}
	}
}

// adopt makes a thread of the ask room a session, when someone the bot
// answers is in it: the bot joins it, and answers what was asked there
// before it came. It reports whether the thread is a session now.
func (s *Service) adopt(ctx context.Context, thread string) bool {
	if s.store.ended(thread) {
		// Its session ended. The title says so, where the server let the
		// bot change it.
		return false
	}
	var rooms apron.RoomListResult
	if err := s.call(ctx, "", "room_list", apron.RoomListParams{RoomID: thread, Members: true}, &rooms); err != nil {
		s.log.Warn("looking at a thread", "thread", thread, "error", errClass(err))
		return false
	}
	joined := slices.ContainsFunc(rooms.Joined, func(r apron.RoomView) bool { return r.RoomID == thread })
	asker, title := "", ""
	for _, r := range slices.Concat(rooms.Joined, rooms.NotJoined) {
		if r.RoomID != thread || r.ParentRoomID != s.room || strings.HasPrefix(r.Title, closedPrefix) {
			continue
		}
		title = r.Title
		for _, member := range r.Members {
			if asker == "" && slices.Contains(s.options.Allow, member.UserID) && !slices.Contains(member.Roles, "bot") {
				asker = member.UserID
			}
		}
	}
	if asker == "" {
		return false
	}
	if !joined {
		if err := s.call(ctx, "", "room_join", apron.RoomJoinParams{RoomID: thread}, nil); err != nil {
			s.log.Warn("joining a thread", "thread", thread, "error", errClass(err))
			return false
		}
	}
	session := Session{Thread: thread, Asker: asker, LastActive: time.Now()}
	// What was posted before the bot joined never comes to onMessage.
	var history apron.HistoryResult
	if err := s.call(ctx, "", "history", apron.HistoryParams{RoomID: thread, Limit: 100}, &history); err != nil {
		s.log.Warn("reading a thread", "thread", thread, "error", errClass(err))
	}
	self := s.bot.UserID()
	var waiting []apron.Message
	for _, m := range history.Messages {
		switch {
		case !m.IsNew():
		case m.From.UserID == self:
			// What the bot answered in an earlier stay is answered.
			session.Answered = max(session.Answered, int64(m.ReplyTo.MessageID))
		case s.allowed(ctx, m):
			if session.Root == 0 && len(waiting) == 0 {
				session.Root = int64(m.ReplyTo.MessageID)
			}
			waiting = append(waiting, m)
		}
	}
	if session.Root == 0 {
		// No post in it replies to what it continues: its title may say.
		session.Root = s.startedOn(ctx, title)
	}
	if err := s.store.put(session); err != nil {
		s.log.Error("saving the session", "thread", thread, "error", err.Error())
		return false
	}
	s.log.Info("joined a thread", "thread", thread, "asker", asker, "continues", session.Root != 0)
	for _, m := range waiting {
		if int64(m.MessageID) > session.Answered && !s.tooOld(m) {
			s.enqueue(thread, func() { s.answer(s.ctx, thread, m) })
		}
	}
	return true
}

// onEvent gets the records that are not messages. A membership tells that
// the asker left a thread, which ends its session, or that the bot was
// put in a room: a thread of the ask room it takes up, and any other room
// it leaves.
func (s *Service) onEvent(ctx context.Context, _ *bot.Bot, ev feed.Event) {
	select {
	case <-s.ready:
	case <-ctx.Done():
		return
	}
	if ev.Reactions != nil {
		// Behind the room's answers: one given a moment ago may not be
		// among those the bot remembers yet.
		reactions := *ev.Reactions
		s.enqueue(reactions.RoomID, func() { s.feedback(s.ctx, reactions) })
	}
	membership := ev.Membership
	if membership == nil {
		return
	}
	self := s.bot.UserID()
	session, mine := s.store.get(membership.RoomID)
	for _, member := range membership.Members {
		switch id := member.User.UserID; {
		case mine && id == session.Asker && !member.Joined:
			s.enqueue(session.Thread, func() { s.end(s.ctx, session, "the asker left") })
			return
		case mine && id == self && !member.Joined:
			// The bot was taken out of its thread.
			s.forget(session.Thread)
			return
		case !mine && id == self && member.Joined && membership.RoomID != s.room && membership.RoomID != s.debug && ev.Live:
			if !s.adopt(ctx, membership.RoomID) {
				s.leave(ctx, membership.RoomID, "not a conversation of the bot's")
			}
		}
	}
}

// end ends a session, whose asker left or which was idle too long: the
// thread is marked closed, the bot leaves it, and the session is
// forgotten.
func (s *Service) end(ctx context.Context, session Session, why string) {
	if _, ok := s.store.get(session.Thread); !ok {
		return
	}
	log := s.log.With("thread", session.Thread, "asker", session.Asker)
	var rooms apron.RoomListResult
	if err := s.call(ctx, "", "room_list", apron.RoomListParams{RoomID: session.Thread}, &rooms); err == nil {
		for _, r := range slices.Concat(rooms.Joined, rooms.NotJoined) {
			if r.RoomID != session.Thread || strings.HasPrefix(r.Title, closedPrefix) {
				continue
			}
			if err := s.call(ctx, "", "room_set", roomSet{RoomID: r.RoomID, Title: closedPrefix + r.Title}, nil); err != nil {
				log.Warn("marking the thread closed", "error", errClass(err))
			}
		}
	}
	s.leave(ctx, session.Thread, why)
	if err := s.store.end(session.Thread); err != nil {
		log.Error("forgetting the session", "error", err.Error())
	}
	log.Info("session ended", "why", why)
}

// forget drops the session of a thread without touching the thread.
func (s *Service) forget(thread string) {
	if err := s.store.remove(thread); err != nil {
		s.log.Error("forgetting the session", "thread", thread, "error", err.Error())
	}
}

// leave leaves a room.
func (s *Service) leave(ctx context.Context, roomID, why string) {
	if err := s.call(ctx, "", "room_leave", apron.RoomLeaveParams{RoomID: roomID}, nil); err != nil {
		s.log.Warn("leaving a room", "room", roomID, "why", why, "error", errClass(err))
		return
	}
	s.log.Info("left a room", "room", roomID, "why", why)
}
