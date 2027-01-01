// Package sources is what the bot may read: a few folders, each opened as
// an os.Root so that no path leaves it, and in each only the files whose
// names match its patterns. It can list, search and read them, and nothing
// else: it writes nothing and runs nothing.
//
// A file is named to the model as "<folder name>/<path in the folder>".
package sources

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// MaxFileBytes is the largest file the bot reads.
	MaxFileBytes = 1 << 20
	// MaxReadLines and MaxReadBytes bound what one read returns.
	MaxReadLines = 300
	MaxReadBytes = 32 << 10
	// MaxMatches bounds what one search returns, and SearchTime how long
	// it runs.
	MaxMatches = 40
	SearchTime = 3 * time.Second
	// MaxListed bounds what one listing returns.
	MaxListed = 300
	// maxLineBytes bounds a line in a search result.
	maxLineBytes = 240
)

// DefaultPatterns are the file names read in a folder that names none.
var DefaultPatterns = []string{"*.md", "*.go"}

// Folder is one folder the bot may read.
type Folder struct {
	// Name is what the folder is called in paths, such as "tui-docs".
	Name string
	// Path is where it is on disk.
	Path string
	// Patterns are the file names that may be read, as path.Match takes
	// them; none is DefaultPatterns.
	Patterns []string
	// Tests are the names of test files, such as "*_test.go". They are
	// left out of searches, lists and the outline unless asked for, so
	// that they do not crowd out the code. One named by its path is read
	// like any other file.
	Tests []string
	// Pin are files, by their path in the folder, that go whole into
	// every prompt.
	Pin []string
	// TopOnly leaves out everything in the folder's directories: only the
	// files at its top are read. It is for a few files beside folders that
	// are not to be read, or are read under another name.
	TopOnly bool
}

// Set is the folders the bot may read.
type Set struct {
	folders []*folder
}

type folder struct {
	Folder
	root *os.Root
}

// Open opens the folders. Close releases them.
func Open(folders []Folder) (*Set, error) {
	s := &Set{}
	for _, f := range folders {
		if f.Name == "" || strings.ContainsAny(f.Name, "/\\ ") || strings.HasPrefix(f.Name, ".") {
			s.Close()
			return nil, fmt.Errorf("sources: %q is not a name for a folder: use letters, digits and dashes", f.Name)
		}
		if slices.ContainsFunc(s.folders, func(o *folder) bool { return o.Name == f.Name }) {
			s.Close()
			return nil, fmt.Errorf("sources: two folders are named %q", f.Name)
		}
		if len(f.Patterns) == 0 {
			f.Patterns = DefaultPatterns
		}
		for _, p := range slices.Concat(f.Patterns, f.Tests) {
			if _, err := path.Match(p, "x"); err != nil || strings.Contains(p, "/") {
				s.Close()
				return nil, fmt.Errorf("sources: %q is not a file name pattern", p)
			}
		}
		root, err := os.OpenRoot(f.Path)
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("sources: opening the folder %s: %w", f.Name, err)
		}
		s.folders = append(s.folders, &folder{Folder: f, root: root})
	}
	for _, f := range s.folders {
		for _, pin := range f.Pin {
			if _, err := f.read(pin); err != nil {
				s.Close()
				return nil, fmt.Errorf("sources: the pinned file %s/%s: %w", f.Name, pin, err)
			}
		}
	}
	return s, nil
}

// Close releases the folders.
func (s *Set) Close() {
	for _, f := range s.folders {
		f.root.Close()
	}
}

// errRefused is why a path is not read. Its text goes to the model.
type errRefused string

func (e errRefused) Error() string { return string(e) }

// split finds the folder a path names, and the path in it, "." for the
// folder itself.
func (s *Set) split(name string) (*folder, string, error) {
	name = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, "\\", "/")), "/")
	first, rest, _ := strings.Cut(name, "/")
	for _, f := range s.folders {
		if f.Name == first {
			if rest == "" {
				rest = "."
			}
			return f, rest, nil
		}
	}
	var names []string
	for _, f := range s.folders {
		names = append(names, f.Name)
	}
	return nil, "", errRefused(fmt.Sprintf("no folder is named %q; the folders are: %s", first, strings.Join(names, ", ")))
}

// hidden reports whether a path in a folder has a part that starts with a
// dot, such as .git or .env.
func hidden(rel string) bool {
	for part := range strings.SplitSeq(rel, "/") {
		if strings.HasPrefix(part, ".") && part != "." {
			return true
		}
	}
	return false
}

// allowed reports whether the folder's patterns take a file of this name.
func (f *folder) allowed(rel string) bool {
	if hidden(rel) || f.TopOnly && strings.Contains(rel, "/") {
		return false
	}
	base := path.Base(rel)
	return slices.ContainsFunc(f.Patterns, func(p string) bool {
		ok, _ := path.Match(p, base)
		return ok
	})
}

// test reports whether a file is one of the folder's test files.
func (f *folder) test(rel string) bool {
	base := path.Base(rel)
	return slices.ContainsFunc(f.Tests, func(p string) bool {
		ok, _ := path.Match(p, base)
		return ok
	})
}

// topOnly says that a folder has nothing to read in its directories.
func topOnly(name string) string {
	return "only the files at the top of the folder " + name + " can be read"
}

// testsNote says that test files were left out, and how to get them.
func testsNote(left int) string {
	if left == 0 {
		return ""
	}
	return fmt.Sprintf("[%d test files were left out; include_tests takes them in, for a question about tests]\n", left)
}

// read returns the content of a file in the folder, when it is one the
// bot may read: its name matches, no part of its path is hidden, and it is
// a regular file, not a link, of text, and not too large.
func (f *folder) read(rel string) ([]byte, error) {
	if !f.allowed(rel) {
		where := " files outside hidden folders"
		if f.TopOnly {
			where = " at the top of the folder " + f.Name
		}
		return nil, errRefused("that file is not one I can read: only " + strings.Join(f.Patterns, ", ") + where)
	}
	info, err := f.root.Lstat(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errRefused("no such file")
	case err != nil:
		// The error of a path that leaves the folder names the path only.
		return nil, errRefused("that path cannot be read")
	case !info.Mode().IsRegular():
		return nil, errRefused("that is not a regular file")
	case info.Size() > MaxFileBytes:
		return nil, errRefused("that file is too large to read")
	}
	file, err := f.root.Open(rel)
	if err != nil {
		return nil, errRefused("that path cannot be read")
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, MaxFileBytes+1))
	switch {
	case err != nil:
		return nil, errRefused("that file cannot be read")
	case len(content) > MaxFileBytes:
		return nil, errRefused("that file is too large to read")
	case bytes.IndexByte(content[:min(len(content), 8000)], 0) >= 0:
		return nil, errRefused("that file is not text")
	}
	return content, nil
}

// walk calls visit for each file of the folder the bot may read, under
// the directory dir, in the order of their paths. Test files are among
// them only with tests; it returns how many it left out.
func (f *folder) walk(ctx context.Context, dir string, tests bool, visit func(rel string) error) (left int, err error) {
	err = fs.WalkDir(f.root.FS(), dir, func(rel string, d fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.IsDir():
			if hidden(rel) || f.TopOnly && rel != "." {
				return fs.SkipDir
			}
			return nil
		case !d.Type().IsRegular() || !f.allowed(rel):
			return nil
		case !tests && f.test(rel):
			left++
			return nil
		}
		return visit(rel)
	})
	return left, err
}

// Read returns up to count lines of a file from the line start, each with
// its number, and says when the file has more.
func (s *Set) Read(name string, start, count int) (string, error) {
	f, rel, err := s.split(name)
	if err != nil {
		return "", err
	}
	content, err := f.read(rel)
	if err != nil {
		return "", err
	}
	if start < 1 {
		start = 1
	}
	if count < 1 || count > MaxReadLines {
		count = MaxReadLines
	}
	lines := strings.Split(strings.TrimSuffix(string(content), "\n"), "\n")
	if start > len(lines) {
		return "", errRefused(fmt.Sprintf("the file has %d lines", len(lines)))
	}
	var out strings.Builder
	last := start - 1
	for i := start; i <= len(lines) && i < start+count && out.Len() < MaxReadBytes; i++ {
		fmt.Fprintf(&out, "%d\t%s\n", i, lines[i-1])
		last = i
	}
	if last < len(lines) {
		fmt.Fprintf(&out, "[lines %d to %d of %d; read on from start_line %d]\n", start, last, len(lines), last+1)
	}
	return out.String(), nil
}

// List returns what a folder, or a directory in one, holds: its
// directories, and the files the bot may read.
func (s *Set) List(name string, tests bool) (string, error) {
	f, rel, err := s.split(name)
	if err != nil {
		return "", err
	}
	if hidden(rel) {
		return "", errRefused("that directory is hidden")
	}
	if f.TopOnly && rel != "." {
		return "", errRefused(topOnly(f.Name))
	}
	entries, err := fs.ReadDir(f.root.FS(), rel)
	if err != nil {
		return "", errRefused("no such directory")
	}
	var out strings.Builder
	listed, left := 0, 0
	for _, e := range entries {
		entry := path.Join(rel, e.Name())
		switch {
		case listed >= MaxListed:
		case e.IsDir() && f.TopOnly:
		case e.IsDir() && !hidden(entry):
			fmt.Fprintf(&out, "%s/\n", path.Join(f.Name, entry))
			listed++
		case e.Type().IsRegular() && f.allowed(entry) && !tests && f.test(entry):
			left++
		case e.Type().IsRegular() && f.allowed(entry):
			size := int64(0)
			if info, err := e.Info(); err == nil {
				size = info.Size()
			}
			fmt.Fprintf(&out, "%s (%d bytes)\n", path.Join(f.Name, entry), size)
			listed++
		}
	}
	switch {
	case listed == 0:
		return "nothing I can read is in that directory\n" + testsNote(left), nil
	case listed >= MaxListed:
		fmt.Fprintf(&out, "[the first %d entries; list a subdirectory, or search]\n", MaxListed)
	}
	return out.String() + testsNote(left), nil
}

// Search returns the lines that match a regular expression, in the files
// under a folder or a directory in one, or in every folder when name is
// empty. It ignores case unless sensitive is set, and leaves test files
// out unless tests is.
func (s *Set) Search(ctx context.Context, pattern, name string, sensitive, tests bool) (string, error) {
	if !sensitive {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", errRefused("that is not a regular expression Go's regexp takes: " + err.Error())
	}
	type place struct {
		f   *folder
		dir string
	}
	var places []place
	if strings.Trim(name, "/ ") == "" {
		for _, f := range s.folders {
			places = append(places, place{f, "."})
		}
	} else {
		f, rel, err := s.split(name)
		if err != nil {
			return "", err
		}
		if hidden(rel) {
			return "", errRefused("that directory is hidden")
		}
		if f.TopOnly && rel != "." {
			return "", errRefused(topOnly(f.Name))
		}
		places = append(places, place{f, rel})
	}
	ctx, cancel := context.WithTimeout(ctx, SearchTime)
	defer cancel()
	var out strings.Builder
	matches, files, left := 0, 0, 0
	errFull := errors.New("full")
	for _, p := range places {
		skipped, err := p.f.walk(ctx, p.dir, tests, func(rel string) error {
			content, err := p.f.read(rel)
			if err != nil {
				return nil
			}
			files++
			if !re.Match(content) {
				return nil
			}
			for n, line := range strings.Split(string(content), "\n") {
				if !re.MatchString(line) {
					continue
				}
				if matches++; matches > MaxMatches {
					return errFull
				}
				if len(line) > maxLineBytes {
					line = strings.ToValidUTF8(line[:maxLineBytes], "") + "…"
				}
				fmt.Fprintf(&out, "%s:%d: %s\n", path.Join(p.f.Name, rel), n+1, strings.TrimSpace(line))
			}
			return nil
		})
		left += skipped
		if errors.Is(err, errFull) {
			fmt.Fprintf(&out, "[the first %d matches; narrow the pattern or the path]\n", MaxMatches)
			return out.String(), nil
		}
		if ctx.Err() != nil {
			fmt.Fprintf(&out, "[stopped after %s and %d files; narrow the path]\n", SearchTime, files)
			return out.String(), nil
		}
	}
	if matches == 0 {
		return fmt.Sprintf("no match in %d files\n", files) + testsNote(left), nil
	}
	return out.String() + testsNote(left), nil
}

// Refused reports whether err is a refusal to tell the model, with its
// text, rather than a failure of the bot's.
func Refused(err error) (string, bool) {
	var refused errRefused
	if errors.As(err, &refused) {
		return string(refused), true
	}
	return "", false
}
