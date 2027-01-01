package sources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tree makes a folder to read, with a secret beside it that nothing may
// reach.
func tree(t *testing.T) (*Set, string) {
	t.Helper()
	base := t.TempDir()
	docs := filepath.Join(base, "docs")
	files := map[string]string{
		"docs/GUIDE.md":          "# Guide\n\nIntro.\n\n## Rooms\n\nPress Ctrl+O to find a room.\n\n```sh\n# not a heading\n```\n\n### Threads\n\nPress t.\n",
		"docs/KEYS.md":           "# Keys\n\nCtrl+N next room\n",
		"docs/sub/deep.md":       "deep ROOM notes\n",
		"docs/code/main.go":      "package main\n\nfunc main() {}\n",
		"docs/notes.txt":         "not allowed by pattern\n",
		"docs/debug.log":         "token=apron_service_abc\n",
		"docs/.env":              "SECRET=1\n",
		"docs/.git/config.md":    "hidden dir\n",
		"docs/binary.md":         "a\x00b\n",
		"secret/id_rsa.md":       "PRIVATE KEY\n",
		"docs/big.md":            strings.Repeat("x", MaxFileBytes+1),
		"docs/long.md":           strings.Repeat("line\n", 1000),
		"docs/wide.md":           strings.Repeat(strings.Repeat("w", 1000)+"\n", 100),
		"docs/sub/also-deep.go":  "package sub\n",
		"docs/sub/more/third.md": "third\n",
	}
	for name, content := range files {
		full := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Links: one out of the folder, one to a file in it.
	if err := os.Symlink(filepath.Join(base, "secret", "id_rsa.md"), filepath.Join(docs, "out.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "secret"), filepath.Join(docs, "outdir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("KEYS.md", filepath.Join(docs, "in.md")); err != nil {
		t.Fatal(err)
	}
	s, err := Open([]Folder{{Name: "docs", Path: docs, Pin: []string{"KEYS.md"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, base
}

func TestReadRefusesWhatIsNotASource(t *testing.T) {
	s, base := tree(t)
	for _, name := range []string{
		"docs/../secret/id_rsa.md", "docs/../../etc/passwd", "../secret/id_rsa.md",
		"/etc/passwd", filepath.Join(base, "secret", "id_rsa.md"), "secret/id_rsa.md",
		"docs/out.md", "docs/outdir/id_rsa.md", "docs/in.md",
		"docs/.env", "docs/.git/config.md", "docs/notes.txt", "docs/debug.log",
		"docs/binary.md", "docs/big.md", "docs/sub", "docs/missing.md", "docs", "",
		"~/.ssh/id_rsa", "docs/..\\secret\\id_rsa.md",
	} {
		got, err := s.Read(name, 1, 10)
		if _, refused := Refused(err); !refused {
			t.Errorf("Read(%q) = %q, %v; want a refusal", name, got, err)
		}
		if strings.Contains(got, "PRIVATE KEY") || err != nil && strings.Contains(err.Error(), base) {
			t.Errorf("Read(%q) leaked: %q, %v", name, got, err)
		}
	}
}

func TestReadReturnsNumberedLinesInPages(t *testing.T) {
	s, _ := tree(t)
	got, err := s.Read("docs/GUIDE.md", 5, 3)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "5\t## Rooms\n6\t\n7\tPress Ctrl+O") || !strings.Contains(got, "read on from start_line 8") {
		t.Errorf("Read = %q", got)
	}
	long, err := s.Read("docs/long.md", 1, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(long, "\tline\n"); n != MaxReadLines {
		t.Errorf("a long read returned %d lines, want %d", n, MaxReadLines)
	}
	wide, err := s.Read("docs/wide.md", 1, 300)
	if err != nil {
		t.Fatal(err)
	}
	if len(wide) > MaxReadBytes+1200 {
		t.Errorf("a wide read returned %d bytes", len(wide))
	}
}

func TestSearchAndListStayInTheSources(t *testing.T) {
	s, _ := tree(t)
	got, err := s.Search(t.Context(), "room", "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"docs/GUIDE.md:7: Press Ctrl+O to find a room.", "docs/KEYS.md:3:", "docs/sub/deep.md:1: deep ROOM notes"} {
		if !strings.Contains(got, want) {
			t.Errorf("Search lacks %q:\n%s", want, got)
		}
	}
	for _, pattern := range []string{"PRIVATE", "SECRET", "apron_service", "not allowed", "hidden dir"} {
		if got, err := s.Search(t.Context(), pattern, "", false, false); err != nil || !strings.HasPrefix(got, "no match") {
			t.Errorf("Search(%q) = %q, %v; want no match", pattern, got, err)
		}
	}
	if got, _ := s.Search(t.Context(), "room", "docs/sub", true, false); strings.Contains(got, "GUIDE") || strings.Contains(got, "ROOM") {
		t.Errorf("a search of one directory, minding case, found: %s", got)
	}
	if many, _ := s.Search(t.Context(), "line", "docs", false, false); strings.Count(many, "\n") != MaxMatches+1 {
		t.Errorf("a search with many matches returned %d lines", strings.Count(many, "\n"))
	}
	if _, err := s.Search(t.Context(), "(", "", false, false); err == nil {
		t.Error("a bad pattern was not refused")
	}
	if _, err := s.Search(t.Context(), "x", "docs/.git", false, false); err == nil {
		t.Error("a search of a hidden directory was not refused")
	}

	list, err := s.List("docs", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"docs/GUIDE.md (", "docs/sub/\n", "docs/code/\n"} {
		if !strings.Contains(list, want) {
			t.Errorf("List lacks %q:\n%s", want, list)
		}
	}
	for _, not := range []string{".env", ".git", "notes.txt", "debug.log", "out.md", "outdir", "in.md"} {
		if strings.Contains(list, not) {
			t.Errorf("List shows %q:\n%s", not, list)
		}
	}
	if _, err := s.List("docs/../secret", false); err == nil {
		t.Error("a listing outside the folder was not refused")
	}
}

func TestOutlineAndPinned(t *testing.T) {
	s, _ := tree(t)
	outline := s.Outline(t.Context())
	for _, want := range []string{"## Folder docs", "docs/GUIDE.md (", "  1 # Guide", "  5 ## Rooms", "  13 ### Threads", "docs/sub/ (2 files)", "docs/sub/more/ (1 files)", "docs/code/ (1 files)"} {
		if !strings.Contains(outline, want) {
			t.Errorf("the outline lacks %q:\n%s", want, outline)
		}
	}
	for _, not := range []string{"not a heading", ".git", "notes.txt", "out.md", "deep.md"} {
		if strings.Contains(outline, not) {
			t.Errorf("the outline shows %q", not)
		}
	}
	if pinned := s.Pinned(); !strings.Contains(pinned, `<file path="docs/KEYS.md">`) || !strings.Contains(pinned, "3\tCtrl+N next room") {
		t.Errorf("Pinned = %q", pinned)
	}
	before := s.Stamp(t.Context())
	if before != s.Stamp(t.Context()) {
		t.Error("the stamp changed with no change")
	}
}

func TestOpenRefusesBadFolders(t *testing.T) {
	dir := t.TempDir()
	for name, folders := range map[string][]Folder{
		"a missing folder":      {{Name: "x", Path: filepath.Join(dir, "none")}},
		"a name with a slash":   {{Name: "a/b", Path: dir}},
		"the same name twice":   {{Name: "x", Path: dir}, {Name: "x", Path: dir}},
		"a missing pinned file": {{Name: "x", Path: dir, Pin: []string{"NONE.md"}}},
		"a pattern with a path": {{Name: "x", Path: dir, Patterns: []string{"a/*.md"}}},
	} {
		if s, err := Open(folders); err == nil {
			s.Close()
			t.Errorf("%s was opened", name)
		}
	}
}

func TestCitations(t *testing.T) {
	s, _ := tree(t)
	got := s.Citations("See docs/GUIDE.md:5 and docs/GUIDE.md:5, docs/KEYS.md:1-3, docs/KEYS.md:99, docs/NONE.md:1, " +
		"docs/.env:1, other/x.md:3, http://example.com:80/x and 12:30.")
	want := []Cite{
		{Ref: "docs/GUIDE.md:5", OK: true}, {Ref: "docs/KEYS.md:1-3", OK: true},
		{Ref: "docs/KEYS.md:99", Why: "the file has 4 lines"}, {Ref: "docs/NONE.md:1", Why: "no such file"},
	}
	if len(got) != 5 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] || got[3] != want[3] || got[4].OK {
		t.Errorf("Citations = %+v", got)
	}
}

func TestCommits(t *testing.T) {
	base := t.TempDir()
	hash := strings.Repeat("ab12", 10)
	for name, content := range map[string]string{
		"repo/.git/HEAD":             "ref: refs/heads/main\n",
		"repo/.git/refs/heads/main":  hash + "\n",
		"repo/docs/A.md":             "a\n",
		"repo/sub/.git":              "gitdir: ../.git/modules/sub\n",
		"repo/.git/modules/sub/HEAD": strings.Repeat("cd34", 10) + "\n",
		"repo/sub/B.md":              "b\n",
		"plain/C.md":                 "c\n",
		// When the commits were made: the first as the image's build
		// writes it, the second about a commit that is no longer the one
		// checked out.
		"repo/.git/" + DateFile:             hash + " 2026-12-31T03:40:50-08:00\n",
		"repo/.git/modules/sub/" + DateFile: strings.Repeat("ef56", 10) + " 2026-12-01T00:00:00Z\n",
	} {
		full := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open([]Folder{
		{Name: "docs", Path: filepath.Join(base, "repo", "docs")},
		{Name: "sub", Path: filepath.Join(base, "repo", "sub")},
		{Name: "plain", Path: filepath.Join(base, "plain")},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got := s.Commits()
	if got[0].Commit != "ab12ab12ab12" || got[1].Commit != "cd34cd34cd34" || got[2].Commit != "" {
		t.Errorf("Commits = %+v", got)
	}
	if want := time.Date(2026, 12, 31, 11, 40, 50, 0, time.UTC); !got[0].Date.Equal(want) {
		t.Errorf("the date of the first = %v, want %v", got[0].Date, want)
	}
	if !got[1].Date.IsZero() || !got[2].Date.IsZero() {
		t.Errorf("a date for a commit the repository does not say it of: %+v", got)
	}
}

func TestTopOnlyReadsNoDirectory(t *testing.T) {
	base := t.TempDir()
	for name, content := range map[string]string{
		"HISTORY.md":      "# History\n\n## Week of 2026-12-28\n\nPictures load by themselves.\n",
		"README.md":       "# The project\n",
		"NOTES.md":        "not among the patterns\n",
		"docs/HISTORY.md": "# Another history\n\nPictures, again.\n",
		"docs/deep/X.md":  "x\n",
	} {
		full := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open([]Folder{{Name: "top", Path: base, Patterns: []string{"HISTORY.md", "README.md"}, TopOnly: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()

	if got, err := s.Read("top/HISTORY.md", 1, 0); err != nil || !strings.Contains(got, "Week of 2026-12-28") {
		t.Errorf("Read of a file at the top = %q, %v", got, err)
	}
	for _, name := range []string{"top/docs/HISTORY.md", "top/docs/deep/X.md", "top/NOTES.md"} {
		if got, err := s.Read(name, 1, 0); err == nil {
			t.Errorf("Read(%s) = %q, want it refused", name, got)
		} else if _, refused := Refused(err); !refused {
			t.Errorf("Read(%s) failed with %v, want a refusal", name, err)
		}
	}
	list, err := s.List("top", false)
	if err != nil || !strings.Contains(list, "top/HISTORY.md") || !strings.Contains(list, "top/README.md") ||
		strings.Contains(list, "docs") || strings.Contains(list, "NOTES") {
		t.Errorf("List = %q, %v", list, err)
	}
	if got, err := s.List("top/docs", false); err == nil {
		t.Errorf("List of a directory = %q, want it refused", got)
	}
	found, err := s.Search(ctx, "pictures", "", false, false)
	if err != nil || !strings.Contains(found, "top/HISTORY.md:5:") || strings.Contains(found, "docs/") {
		t.Errorf("Search = %q, %v", found, err)
	}
	if got, err := s.Search(ctx, "pictures", "top/docs", false, false); err == nil {
		t.Errorf("Search in a directory = %q, want it refused", got)
	}
	outline := s.Outline(ctx)
	if !strings.Contains(outline, "top/HISTORY.md") || !strings.Contains(outline, "3 ## Week of 2026-12-28") || strings.Contains(outline, "docs") {
		t.Errorf("Outline = %q", outline)
	}
	if cites := s.Citations("see top/HISTORY.md:3 and top/docs/HISTORY.md:1"); len(cites) != 2 || !cites[0].OK || cites[1].OK {
		t.Errorf("Citations = %+v", cites)
	}
}

func TestTestFilesAreLeftOutUnlessAskedFor(t *testing.T) {
	base := t.TempDir()
	for name, content := range map[string]string{
		"code/room.go":          "package code\n\nfunc Unread() {}\n",
		"code/room_test.go":     "package code\n\nfunc TestUnread() {}\n",
		"code/sub/x_test.go":    "package sub\n\nfunc TestUnreadDeep() {}\n",
		"code/sub/testdata.go":  "package sub\n\nfunc UnreadData() {}\n",
		"code/NOTES_test.go.md": "Unread notes\n",
	} {
		full := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open([]Folder{{Name: "code", Path: filepath.Join(base, "code"), Tests: []string{"*_test.go"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	found, err := s.Search(ctx, "Unread", "", false, false)
	if err != nil || strings.Contains(found, "_test.go:") || strings.Count(found, "Unread") != 3 ||
		!strings.Contains(found, "[2 test files were left out; include_tests takes them in") {
		t.Errorf("Search = %q, %v", found, err)
	}
	found, err = s.Search(ctx, "Unread", "", false, true)
	if err != nil || strings.Count(found, "_test.go:") != 2 || strings.Count(found, "Unread") != 5 || strings.Contains(found, "left out") {
		t.Errorf("Search with tests = %q, %v", found, err)
	}
	if none, _ := s.Search(ctx, "TestUnreadDeep", "code/sub", true, false); !strings.HasPrefix(none, "no match in 1 files\n[1 test files were left out") {
		t.Errorf("Search for what only a test has = %q", none)
	}
	list, err := s.List("code", false)
	if err != nil || strings.Contains(list, "room_test.go") || !strings.Contains(list, "code/room.go (") || !strings.Contains(list, "[1 test files were left out") {
		t.Errorf("List = %q, %v", list, err)
	}
	if list, err := s.List("code", true); err != nil || !strings.Contains(list, "code/room_test.go (") || strings.Contains(list, "left out") {
		t.Errorf("List with tests = %q, %v", list, err)
	}
	// One named by its path is read: that is asking for it.
	if got, err := s.Read("code/room_test.go", 1, 10); err != nil || !strings.Contains(got, "func TestUnread") {
		t.Errorf("reading a test file by its path: %q, %v", got, err)
	}
	if strings.Contains(s.Outline(ctx), "room_test.go") {
		t.Error("the outline names a test file")
	}
	if _, err := Open([]Folder{{Name: "code", Path: filepath.Join(base, "code"), Tests: []string{"sub/*"}}}); err == nil {
		t.Error("a tests pattern with a folder in it was taken")
	}
}
