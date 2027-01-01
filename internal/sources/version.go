package sources

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Commit is the git commit a folder is at.
type Commit struct {
	Name string
	// Commit is the start of the commit's name, "" for a folder that is
	// in no repository.
	Commit string
	// Date is when the commit was made, and the zero time where the
	// repository does not say (see DateFile).
	Date time.Time
}

// DateFile is a file in a repository's git directory that says when the
// commit it has checked out was made: the commit's whole name, a space,
// and the time as RFC 3339, as `git log -1 --format="%H %cI"` prints them.
// Git keeps that date in its objects, which take a reader of its packs;
// whoever prepares the folders writes this file instead, as the build of
// the image does, and the bot, which runs no program, reads it.
const DateFile = "apron-ask-commit-date"

// Commits returns the git commit each folder is at. It reads the
// repository's files, and runs nothing.
func (s *Set) Commits() []Commit {
	var out []Commit
	for _, f := range s.folders {
		hash, date := gitHead(f.Path)
		out = append(out, Commit{Name: f.Name, Commit: short(hash), Date: date})
	}
	return out
}

// Describe says which commits the folders are at, a line for each commit:
// the folders at it, which are those of one repository, its name, and
// when it was made where that is known, as in
// "tui-docs, tui-code: commit 2e137d96710a, made 2026-12-31 11:40 UTC".
// A folder in no repository has no line.
func Describe(commits []Commit) []string {
	var order []string
	names := map[string][]string{}
	dates := map[string]time.Time{}
	for _, c := range commits {
		if c.Commit == "" {
			continue
		}
		if _, ok := names[c.Commit]; !ok {
			order = append(order, c.Commit)
			dates[c.Commit] = c.Date
		}
		names[c.Commit] = append(names[c.Commit], c.Name)
	}
	var lines []string
	for _, commit := range order {
		line := strings.Join(names[commit], ", ") + ": commit " + commit
		if date := dates[commit]; !date.IsZero() {
			line += ", made " + date.UTC().Format("2006-01-02 15:04 UTC")
		}
		lines = append(lines, line)
	}
	return lines
}

// gitHead returns the commit that the repository holding dir has checked
// out, and when it was made where the repository says.
func gitHead(dir string) (string, time.Time) {
	_, git := repository(dir)
	if git == "" {
		return "", time.Time{}
	}
	hash := headOf(git)
	return hash, dateOf(git, hash)
}

// repository returns the top of the checkout that holds dir, and its git
// directory; both "" for a dir in no repository.
func repository(dir string) (work, git string) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", ""
	}
	for {
		git := filepath.Join(dir, ".git")
		if info, err := os.Lstat(git); err == nil {
			if !info.IsDir() {
				// A submodule or a worktree: the file names the directory.
				raw, err := os.ReadFile(git)
				target, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir: ")
				if err != nil || !ok {
					return "", ""
				}
				if !filepath.IsAbs(target) {
					target = filepath.Join(dir, target)
				}
				git = target
			}
			return dir, git
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ""
		}
		dir = parent
	}
}

// gitDirs returns a git directory and, after it, the one it shares most
// of its files with, which a worktree has.
func gitDirs(git string) []string {
	dirs := []string{git}
	if common, err := os.ReadFile(filepath.Join(git, "commondir")); err == nil {
		c := strings.TrimSpace(string(common))
		if !filepath.IsAbs(c) {
			c = filepath.Join(git, c)
		}
		dirs = append(dirs, c)
	}
	return dirs
}

// dateOf returns when the commit was made, as the DateFile of the git
// directory says, and the zero time when the file is not there or is
// about another commit.
func dateOf(git, hash string) time.Time {
	raw, err := os.ReadFile(filepath.Join(git, DateFile))
	if err != nil || hash == "" {
		return time.Time{}
	}
	of, when, _ := strings.Cut(strings.TrimSpace(string(raw)), " ")
	date, err := time.Parse(time.RFC3339, when)
	if of != hash || err != nil {
		return time.Time{}
	}
	return date.UTC()
}

// headOf returns the whole name of the commit a git directory has checked
// out, or "".
func headOf(git string) string {
	raw, err := os.ReadFile(filepath.Join(git, "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(raw))
	ref, isRef := strings.CutPrefix(head, "ref: ")
	if !isRef {
		return whole(head)
	}
	dirs := gitDirs(git)
	for _, d := range dirs {
		if raw, err := os.ReadFile(filepath.Join(d, filepath.FromSlash(ref))); err == nil {
			return whole(strings.TrimSpace(string(raw)))
		}
	}
	for _, d := range dirs {
		packed, err := os.ReadFile(filepath.Join(d, "packed-refs"))
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(packed), "\n") {
			if hash, name, ok := strings.Cut(line, " "); ok && name == ref {
				return whole(hash)
			}
		}
	}
	return ""
}

var commit = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// whole returns hash when it is the name of a commit, and "" otherwise.
func whole(hash string) string {
	if !commit.MatchString(hash) {
		return ""
	}
	return hash
}

// short returns the start of a commit's name, by which it is shown.
func short(hash string) string {
	if whole(hash) == "" {
		return ""
	}
	return hash[:12]
}

// Cite is a reference found in a text, such as docs/KEYS.md:12, and
// whether the sources have that line.
type Cite struct {
	Ref string
	OK  bool
	Why string
}

// cite matches folder/path:line and folder/path:line-line.
var cite = regexp.MustCompile(`([A-Za-z0-9][A-Za-z0-9_-]*(?:/[A-Za-z0-9_.@+-]+)+):([0-9]+)(?:[-–]([0-9]+))?`)

// Citations finds the references to the sources in a text, and checks
// each: that the file is one the bot may read, and has the lines.
func (s *Set) Citations(text string) []Cite {
	var out []Cite
	for _, m := range cite.FindAllStringSubmatch(text, -1) {
		first, _, _ := strings.Cut(m[1], "/")
		if !slices.ContainsFunc(s.folders, func(f *folder) bool { return f.Name == first }) ||
			slices.ContainsFunc(out, func(c Cite) bool { return c.Ref == m[0] }) {
			continue
		}
		c := Cite{Ref: m[0], OK: true}
		f, rel, _ := s.split(m[1])
		content, err := f.read(rel)
		last, _ := strconv.Atoi(m[2])
		if m[3] != "" {
			last, _ = strconv.Atoi(m[3])
		}
		switch lines := strings.Count(string(content), "\n") + 1; {
		case err != nil:
			c.OK, c.Why = false, err.Error()
		case last < 1 || last > lines:
			c.OK, c.Why = false, fmt.Sprintf("the file has %d lines", lines)
		}
		out = append(out, c)
	}
	return out
}
