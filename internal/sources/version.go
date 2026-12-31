package sources

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Commit is the git commit a folder is at.
type Commit struct {
	Name   string
	Commit string
}

// Commits returns the git commit each folder is at, "" for one that is in
// no repository. It reads the repository's files, and runs nothing.
func (s *Set) Commits() []Commit {
	var out []Commit
	for _, f := range s.folders {
		out = append(out, Commit{Name: f.Name, Commit: gitHead(f.Path)})
	}
	return out
}

// gitHead returns the start of the commit that the repository holding dir
// has checked out.
func gitHead(dir string) string {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for {
		git := filepath.Join(dir, ".git")
		if info, err := os.Lstat(git); err == nil {
			if !info.IsDir() {
				// A submodule or a worktree: the file names the directory.
				raw, err := os.ReadFile(git)
				target, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir: ")
				if err != nil || !ok {
					return ""
				}
				if !filepath.IsAbs(target) {
					target = filepath.Join(dir, target)
				}
				git = target
			}
			return headOf(git)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func headOf(git string) string {
	raw, err := os.ReadFile(filepath.Join(git, "HEAD"))
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(raw))
	ref, isRef := strings.CutPrefix(head, "ref: ")
	if !isRef {
		return short(head)
	}
	dirs := []string{git}
	if common, err := os.ReadFile(filepath.Join(git, "commondir")); err == nil {
		c := strings.TrimSpace(string(common))
		if !filepath.IsAbs(c) {
			c = filepath.Join(git, c)
		}
		dirs = append(dirs, c)
	}
	for _, d := range dirs {
		if raw, err := os.ReadFile(filepath.Join(d, filepath.FromSlash(ref))); err == nil {
			return short(strings.TrimSpace(string(raw)))
		}
	}
	for _, d := range dirs {
		packed, err := os.ReadFile(filepath.Join(d, "packed-refs"))
		if err != nil {
			continue
		}
		for line := range strings.SplitSeq(string(packed), "\n") {
			if hash, name, ok := strings.Cut(line, " "); ok && name == ref {
				return short(hash)
			}
		}
	}
	return ""
}

var commit = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

func short(hash string) string {
	if !commit.MatchString(hash) {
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
