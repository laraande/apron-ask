package trace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sample(id string, at time.Time) Record {
	return Record{
		ID: id, Time: at, Room: "r1", Asker: "lars", Question: "How do I cancel an upload?", Answer: "Press d (docs/GUIDE.md:9).",
		Version: Version{Model: "claude-haiku-5-5", Effort: "low", Prompt: "abc123", Sources: []Source{{Name: "docs", Commit: "ab12ab12ab12"}}},
		Prior:   []Turn{{Text: "Earlier question"}, {Assistant: true, Text: "Earlier answer"}},
		Calls: []Call{
			{N: 1, Seconds: 1.5, Input: 10, CacheRead: 36000, Output: 40, USD: 0.0004, Stop: "tool_use", RequestID: "req_1", MessageID: "msg_1",
				Tools: []Tool{{Name: "search", Input: json.RawMessage(`{"pattern":"cancel"}`), Output: strings.Repeat("docs/GUIDE.md:9: d cancels\n", 30)}}},
			{N: 2, Seconds: 2, Input: 500, CacheRead: 36000, Output: 90, USD: 0.0005, Stop: "end_turn", Text: "Press d (docs/GUIDE.md:9)."},
		},
		Citations: []Citation{{Ref: "docs/GUIDE.md:9", OK: true}, {Ref: "docs/GUIDE.md:999", Why: "the file has 20 lines"}},
		Seconds:   3.6, USD: 0.0009,
	}
}

func TestSaveLoadUpdate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "traces")
	s := Open(dir, 14)
	now := time.Now()
	if err := s.Save(sample("1798683309984", now)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, now.Format(time.DateOnly), "1798683309984.json")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the trace file: %v, mode %v", err, info.Mode().Perm())
	}
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
		t.Errorf("the traces folder has mode %v", info.Mode().Perm())
	}
	err = s.Update("1798683309984", func(r *Record) { r.Feedback = append(r.Feedback, Feedback{User: "lars", Emojis: []string{"👎"}}) })
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("1798683309984")
	if err != nil || got.Question != "How do I cancel an upload?" || len(got.Calls) != 2 || len(got.Feedback) != 1 || got.Calls[0].Tools[0].Name != "search" {
		t.Errorf("Load = %+v, %v", got, err)
	}
	for _, bad := range []string{"", "../x", "17/../../etc", "abc", "1798683309985"} {
		if _, err := s.Load(bad); err == nil {
			t.Errorf("Load(%q) found a trace", bad)
		}
	}
	if err := s.Save(Record{ID: "../../x", Time: now}); err == nil {
		t.Error("a trace named by a path was saved")
	}
	if recent := s.Recent(10); len(recent) != 1 || recent[0].ID != "1798683309984" {
		t.Errorf("Recent = %+v", recent)
	}
}

func TestPruneRemovesOldTracesAndPrompts(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, 14)
	now := time.Now()
	for id, age := range map[string]int{"1": 0, "2": 13, "3": 16, "4": 40} {
		if err := s.Save(sample(id, now.AddDate(0, 0, -age))); err != nil {
			t.Fatal(err)
		}
	}
	for hash, age := range map[string]int{"new": 0, "old": 20} {
		if err := s.Prompt(hash, "the prompt"); err != nil {
			t.Fatal(err)
		}
		at := now.AddDate(0, 0, -age)
		if err := os.Chtimes(s.PromptPath(hash), at, at); err != nil {
			t.Fatal(err)
		}
	}
	s.Prune()
	for id, want := range map[string]bool{"1": true, "2": true, "3": false, "4": false} {
		if _, err := s.Load(id); (err == nil) != want {
			t.Errorf("after pruning, trace %s is there: %v, want %v", id, err == nil, want)
		}
	}
	if _, err := os.Stat(s.PromptPath("new")); err != nil {
		t.Error("a prompt in use was removed")
	}
	if _, err := os.Stat(s.PromptPath("old")); err == nil {
		t.Error("an old prompt was kept")
	}
	if info, _ := os.Stat(s.PromptPath("new")); info.Mode().Perm() != 0o600 {
		t.Errorf("the prompt file has mode %v", info.Mode().Perm())
	}
}

func TestFormat(t *testing.T) {
	var short, full strings.Builder
	// A trace saved in one zone, as a container saves in UTC, is read in
	// its reader's.
	zone := time.Local
	time.Local = time.FixedZone("reader", -8*60*60)
	t.Cleanup(func() { time.Local = zone })
	r := sample("7", time.Date(2026, 12, 31, 2, 15, 9, 0, time.UTC))
	r.Feedback = []Feedback{{User: "lars", Emojis: []string{"👎"}}}
	Format(&short, r, false)
	Format(&full, r, true)
	for _, want := range []string{
		"Trace 7 · 2026-12-30 18:15:09 · lars in the ask room", "claude-haiku-5-5, effort low · prompt abc123 · 3.6 s · $0.00090",
		"docs at ab12ab12ab12", "feedback: lars 👎", "── earlier, asker", "── question\n  How do I cancel an upload?",
		"── request 1 · 1.5 s · 10 input, 0 cache write, 36000 cache read, 40 output · $0.00040 · tool_use", "req_1 msg_1",
		`→ search {"pattern":"cancel"}  (30 lines)`, "… 18 more lines (--full shows them)", "── answer posted\n  Press d",
		"citation docs/GUIDE.md:9: ok", "citation docs/GUIDE.md:999: NOT FOUND: the file has 20 lines",
	} {
		if !strings.Contains(short.String(), want) {
			t.Errorf("the trace as text lacks %q:\n%s", want, short.String())
		}
	}
	if strings.Contains(full.String(), "more lines") || strings.Count(full.String(), "d cancels") != 30 {
		t.Error("--full does not show a lookup's result whole")
	}
}
