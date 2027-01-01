// Package trace keeps, for each answer, all that went into it: the
// question, the earlier turns, every request to the model with what it
// looked up and what came back, and the answer. It is how a wrong answer
// is understood afterwards.
//
// A trace holds what people wrote and what the bot read, so it stays on
// this machine, in files only their owner reads, for a number of days.
package trace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Record is the trace of one answer.
type Record struct {
	// ID names the trace: the message_id of the question.
	ID   string    `json:"id"`
	Time time.Time `json:"time"`
	// Room is where it was asked, a thread when Thread is set, and Asker
	// who asked.
	Room   string `json:"room"`
	Thread bool   `json:"thread,omitempty"`
	Asker  string `json:"asker"`

	// Prior are the earlier turns the model was given, Question the
	// message, and Answer what was posted, as the message AnswerID.
	Prior    []Turn `json:"prior,omitempty"`
	Question string `json:"question"`
	// Context is what the bot itself put before the question.
	Context  string `json:"context,omitempty"`
	Answer   string `json:"answer"`
	AnswerID string `json:"answer_id,omitempty"`
	// Pass is set when nothing was posted: the message may not have been
	// for the bot, and was taken for one that was not.
	Pass bool `json:"pass,omitempty"`

	Version Version `json:"version"`
	Calls   []Call  `json:"calls"`
	// Citations are the references in the answer, checked against the
	// sources.
	Citations []Citation `json:"citations,omitempty"`

	Seconds float64 `json:"seconds"`
	USD     float64 `json:"usd"`
	// Note says what else happened, such as a cap that was reached, and
	// Error why there is no answer of the model's.
	Note  string `json:"note,omitempty"`
	Error string `json:"error,omitempty"`

	// Feedback is how the people the bot answers reacted to the answer.
	Feedback []Feedback `json:"feedback,omitempty"`
}

// Turn is one earlier message of the conversation.
type Turn struct {
	Assistant bool   `json:"assistant,omitempty"`
	Text      string `json:"text"`
}

// Version says what made the answer, so that it can be told from one
// made before a change.
type Version struct {
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
	// Prompt names the fixed part of the prompt, the rules, outline and
	// pinned files, by a hash of it. The text is kept once, beside the
	// traces (Store.Prompt).
	Prompt string `json:"prompt"`
	// Sources are the folders read, each with its git commit when it is
	// in a repository.
	Sources []Source `json:"sources,omitempty"`
}

// Source is one folder that was read.
type Source struct {
	Name   string `json:"name"`
	Commit string `json:"commit,omitempty"`
}

// Call is one request to the model.
type Call struct {
	N       int     `json:"n"`
	Seconds float64 `json:"seconds"`
	// NoTools is set when the request took the tools away, as the last
	// one a cap allows does.
	NoTools    bool    `json:"no_tools,omitempty"`
	Input      int64   `json:"input"`
	CacheWrite int64   `json:"cache_write"`
	CacheRead  int64   `json:"cache_read"`
	Output     int64   `json:"output"`
	USD        float64 `json:"usd"`
	Stop       string  `json:"stop,omitempty"`
	// MessageID and RequestID are the model API's names for the response
	// and the request.
	MessageID string `json:"message_id,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	// Text is what the model wrote, and Tools what it looked up.
	Text  string `json:"text,omitempty"`
	Tools []Tool `json:"tools,omitempty"`
}

// Tool is one thing the model looked up, and what came back.
type Tool struct {
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input"`
	Output string          `json:"output"`
	Failed bool            `json:"failed,omitempty"`
}

// Citation is a reference in an answer, such as docs/KEYS.md:12.
type Citation struct {
	Ref string `json:"ref"`
	OK  bool   `json:"ok"`
	// Why says what is wrong with one that is not OK.
	Why string `json:"why,omitempty"`
}

// Feedback is the reaction of one person to an answer.
type Feedback struct {
	User   string    `json:"user"`
	Emojis []string  `json:"emojis"`
	Time   time.Time `json:"time"`
}

// Hash names a text by the start of its SHA-256.
func Hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:6])
}

// Store keeps traces in a folder, one file each, in a folder per day.
type Store struct {
	dir  string
	days int
	now  func() time.Time
	mu   sync.Mutex
	// pruned is when the old traces were last removed.
	pruned time.Time
}

// Open returns the store in dir, which keeps traces for days.
func Open(dir string, days int) *Store {
	return &Store{dir: dir, days: days, now: time.Now}
}

// id matches what names a trace: digits, as a message_id is.
var id = regexp.MustCompile(`^[0-9]{1,24}$`)

// Save writes a trace, over an earlier one of the same ID.
func (s *Store) Save(r Record) error {
	if !id.MatchString(r.ID) {
		return fmt.Errorf("trace: %q does not name a trace", r.ID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := s.now(); now.Sub(s.pruned) > time.Hour {
		s.pruned = now
		s.pruneLocked()
	}
	path := s.find(r.ID)
	if path == "" {
		path = filepath.Join(s.dir, r.Time.Format(time.DateOnly), r.ID+".json")
	}
	return write(path, r)
}

func write(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// find returns the file of a trace, "" when there is none.
func (s *Store) find(traceID string) string {
	matches, _ := filepath.Glob(filepath.Join(s.dir, "*", traceID+".json"))
	if len(matches) == 0 {
		return ""
	}
	return matches[len(matches)-1]
}

// Load reads a trace.
func (s *Store) Load(traceID string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked(traceID)
}

func (s *Store) loadLocked(traceID string) (Record, error) {
	var r Record
	if !id.MatchString(traceID) {
		return r, fmt.Errorf("trace: %q does not name a trace", traceID)
	}
	path := s.find(traceID)
	if path == "" {
		return r, fmt.Errorf("trace: there is no trace %s: it may be older than the %d days they are kept", traceID, s.days)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(raw, &r)
}

// Update changes a trace that is there.
func (s *Store) Update(traceID string, change func(*Record)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.loadLocked(traceID)
	if err != nil {
		return err
	}
	change(&r)
	return write(s.find(traceID), r)
}

// Recent returns the newest traces, newest first, at most max of them.
func (s *Store) Recent(max int) []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	paths, _ := filepath.Glob(filepath.Join(s.dir, "*", "*.json"))
	slices.SortFunc(paths, func(a, b string) int { return strings.Compare(filepath.Base(b), filepath.Base(a)) })
	var out []Record
	for _, path := range paths[:min(max, len(paths))] {
		var r Record
		if raw, err := os.ReadFile(path); err == nil && json.Unmarshal(raw, &r) == nil {
			out = append(out, r)
		}
	}
	return out
}

// Prompt keeps the fixed part of a prompt, under its hash, when it is not
// there yet.
func (s *Store) Prompt(hash, text string) error {
	path := filepath.Join(s.dir, "prompts", hash+".txt")
	if _, err := os.Stat(path); err == nil {
		// Read again by the traces that name it: it is as new as they are.
		now := s.now()
		return os.Chtimes(path, now, now)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o600)
}

// PromptPath is where the fixed part of a prompt is kept.
func (s *Store) PromptPath(hash string) string {
	return filepath.Join(s.dir, "prompts", hash+".txt")
}

// Prune removes the traces, and the prompts, older than the store keeps.
func (s *Store) Prune() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
}

func (s *Store) pruneLocked() {
	cutoff := s.now().AddDate(0, 0, -s.days)
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		day, err := time.ParseInLocation(time.DateOnly, e.Name(), cutoff.Location())
		if err == nil && e.IsDir() && day.Before(cutoff.Truncate(24*time.Hour)) {
			_ = os.RemoveAll(filepath.Join(s.dir, e.Name()))
		}
	}
	_ = filepath.WalkDir(filepath.Join(s.dir, "prompts"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(path)
		}
		return nil
	})
}

// Format writes a trace for reading: what was asked, each request with
// what it looked up, and the answer. With full, what each lookup returned
// is written whole, and not only its first lines.
func Format(w io.Writer, r Record, full bool) {
	where := "the ask room"
	if r.Thread {
		where = "thread " + r.Room
	}
	// A trace is read where its reader is, which need not be the zone the
	// bot saved it in: a container's clock is in UTC.
	fmt.Fprintf(w, "Trace %s · %s · %s in %s\n", r.ID, r.Time.Local().Format("2006-01-02 15:04:05"), r.Asker, where)
	fmt.Fprintf(w, "%s", r.Version.Model)
	if r.Version.Effort != "" {
		fmt.Fprintf(w, ", effort %s", r.Version.Effort)
	}
	fmt.Fprintf(w, " · prompt %s · %.1f s · $%.5f\n", r.Version.Prompt, r.Seconds, r.USD)
	for _, src := range r.Version.Sources {
		if src.Commit != "" {
			fmt.Fprintf(w, "  %s at %s\n", src.Name, src.Commit)
		}
	}
	if r.Note != "" {
		fmt.Fprintf(w, "note: %s\n", r.Note)
	}
	if r.Error != "" {
		fmt.Fprintf(w, "error: %s\n", r.Error)
	}
	for _, f := range r.Feedback {
		fmt.Fprintf(w, "feedback: %s %s\n", f.User, strings.Join(f.Emojis, " "))
	}
	for _, turn := range r.Prior {
		who := "earlier, asker"
		if turn.Assistant {
			who = "earlier, bot"
		}
		fmt.Fprintf(w, "\n── %s\n%s\n", who, indent(clip(turn.Text, 12, full)))
	}
	if r.Context != "" {
		fmt.Fprintf(w, "\n── the bot's note before the question\n%s\n", indent(r.Context))
	}
	fmt.Fprintf(w, "\n── question\n%s\n", indent(r.Question))
	for _, c := range r.Calls {
		tools := ""
		if c.NoTools {
			tools = " · no tools"
		}
		fmt.Fprintf(w, "\n── request %d · %.1f s · %d input, %d cache write, %d cache read, %d output · $%.5f · %s%s\n",
			c.N, c.Seconds, c.Input, c.CacheWrite, c.CacheRead, c.Output, c.USD, c.Stop, tools)
		if c.RequestID != "" || c.MessageID != "" {
			fmt.Fprintf(w, "   %s %s\n", c.RequestID, c.MessageID)
		}
		if c.Text != "" {
			fmt.Fprintf(w, "%s\n", indent(c.Text))
		}
		for _, t := range c.Tools {
			outcome := fmt.Sprintf("%d lines", strings.Count(t.Output, "\n"))
			if t.Failed {
				outcome = "refused"
			}
			fmt.Fprintf(w, "  → %s %s  (%s)\n%s\n", t.Name, t.Input, outcome, indent(indent(clip(t.Output, 12, full))))
		}
	}
	if r.Pass {
		fmt.Fprint(w, "\n── nothing posted: the bot passed on the message\n")
	} else {
		fmt.Fprintf(w, "\n── answer posted\n%s\n", indent(r.Answer))
	}
	for _, c := range r.Citations {
		mark := "ok"
		if !c.OK {
			mark = "NOT FOUND: " + c.Why
		}
		fmt.Fprintf(w, "citation %s: %s\n", c.Ref, mark)
	}
}

func indent(text string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n  ")
}

// clip cuts a text to its first lines, unless full.
func clip(text string, lines int, full bool) string {
	parts := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if full || len(parts) <= lines {
		return text
	}
	return strings.Join(parts[:lines], "\n") + fmt.Sprintf("\n… %d more lines (--full shows them)", len(parts)-lines)
}
