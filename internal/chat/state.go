package chat

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Session is one open conversation: a thread someone started under the
// ask room, which the bot joined. It holds ids and times only, never what
// anyone wrote.
type Session struct {
	// Thread is the thread's room_id.
	Thread string `json:"thread"`
	// Asker is the user_id of whose conversation it is. Their leaving
	// ends the session.
	Asker string `json:"asker"`
	// Root is the message_id the thread's first post replies to, the
	// answer or question in the ask room it continues: 0 when it has none.
	Root int64 `json:"root,omitempty"`
	// Answered is the message_id of the last message the bot answered in
	// the thread: 0 until it answers one.
	Answered int64 `json:"answered"`
	// LastActive is when the bot last answered, or joined the thread.
	LastActive time.Time `json:"last_active"`
}

// saved is what the state file holds.
type saved struct {
	// AskAnswered is the message_id of the last question the bot answered
	// in the ask room.
	AskAnswered int64 `json:"ask_answered"`
	// Threads are the open sessions, by thread.
	Threads map[string]Session `json:"threads"`
	// Debug are the last answers, and where the debug message of each is.
	Debug []DebugRef `json:"debug,omitempty"`
	// Ended are the threads whose sessions the bot ended, the newest
	// last: it does not take those up again.
	Ended []string `json:"ended,omitempty"`
	// Version is the version of the bot that last said in the ask room
	// that it runs there: "" when none has.
	Version string `json:"version,omitempty"`
}

// store keeps the bot's state in a file. Its methods are safe for
// concurrent use.
type store struct {
	path string

	mu    sync.Mutex
	saved saved
}

// openStore loads the state kept in the file at path, none when there is
// no file yet.
func openStore(path string) (*store, error) {
	s := &store{path: path}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(raw, &s.saved); err != nil {
			return nil, err
		}
	}
	if s.saved.Threads == nil {
		s.saved.Threads = map[string]Session{}
	}
	return s, nil
}

// get returns the session of a thread.
func (s *store) get(thread string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.saved.Threads[thread]
	return session, ok
}

// all returns the sessions, by thread.
func (s *store) all() map[string]Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.saved.Threads)
}

// put saves a session.
func (s *store) put(session Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved.Threads[session.Thread] = session
	return s.saveLocked()
}

// remove forgets the session of a thread.
func (s *store) remove(thread string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.saved.Threads[thread]; !ok {
		return nil
	}
	delete(s.saved.Threads, thread)
	return s.saveLocked()
}

// maxEnded is how many ended threads the bot remembers.
const maxEnded = 1000

// end removes the session of a thread and remembers that it ended.
func (s *store) end(thread string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.saved.Threads, thread)
	if !slices.Contains(s.saved.Ended, thread) {
		s.saved.Ended = append(s.saved.Ended, thread)
	}
	if over := len(s.saved.Ended) - maxEnded; over > 0 {
		s.saved.Ended = slices.Clone(s.saved.Ended[over:])
	}
	return s.saveLocked()
}

// ended reports whether the bot ended the session of a thread.
func (s *store) ended(thread string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.saved.Ended, thread)
}

// askAnswered returns the last question answered in the ask room.
func (s *store) askAnswered() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saved.AskAnswered
}

// setAskAnswered saves the last question answered in the ask room.
func (s *store) setAskAnswered(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id <= s.saved.AskAnswered {
		return nil
	}
	s.saved.AskAnswered = id
	return s.saveLocked()
}

// version returns the version of the bot that last announced itself.
func (s *store) version() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saved.Version
}

// setVersion saves the version of the bot that announced itself.
func (s *store) setVersion(version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved.Version = version
	return s.saveLocked()
}

// addDebug remembers an answer and where its debug message is, and
// forgets the oldest when there are too many.
func (s *store) addDebug(ref DebugRef) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved.Debug = append(s.saved.Debug, ref)
	if over := len(s.saved.Debug) - maxDebugRefs; over > 0 {
		s.saved.Debug = slices.Clone(s.saved.Debug[over:])
	}
	return s.saveLocked()
}

// debugRefs returns the answers the bot remembers, oldest first.
func (s *store) debugRefs() []DebugRef {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.saved.Debug)
}

// saveLocked writes the file whole, through a temporary one, so that a
// crash leaves the old file or the new, never half of one.
func (s *store) saveLocked() error {
	raw, err := json.MarshalIndent(s.saved, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".sessions-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}
