package sources

import (
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// github matches the address of a repository on GitHub, as the origin of
// a checkout names it, and takes from it the owner and the name alone. An
// origin may hold more, such as a user name or a token before the host:
// none of that is kept.
var github = regexp.MustCompile(`^(?:https://(?:[^@/\s]+@)?github\.com/|ssh://git@github\.com/|git@github\.com:)` +
	`([A-Za-z0-9][A-Za-z0-9_.-]*)/([A-Za-z0-9][A-Za-z0-9_.-]*?)(?:\.git)?/?$`)

// Web returns where a reference to the sources, such as docs/KEYS.md:12 or
// docs/KEYS.md:12-20, can be read on the web: those lines of the file on
// GitHub, at the commit the folder is at. It is "" for what is no
// reference to a file the bot may read, and for a folder that is in no
// repository, or in one whose origin is not on GitHub.
//
// The address is made of the origin's owner and name, the commit, the
// file's path and the line numbers, and of nothing that the text of an
// answer could choose but which file and lines. Like Commits, it reads
// the repository's files and runs nothing.
func (s *Set) Web(ref string) string {
	m := cite.FindStringSubmatch(ref)
	if m == nil || m[0] != ref {
		return ""
	}
	f, rel, err := s.split(m[1])
	if err != nil {
		return ""
	}
	if _, err := f.read(rel); err != nil {
		return ""
	}
	home, commit, within := f.web(path.Dir(rel))
	if home == "" {
		return ""
	}
	var escaped []string
	for part := range strings.SplitSeq(path.Join(within, path.Base(rel)), "/") {
		escaped = append(escaped, url.PathEscape(part))
	}
	link := fmt.Sprintf("%s/blob/%s/%s", home, commit, strings.Join(escaped, "/"))
	if ext := strings.ToLower(path.Ext(rel)); ext == ".md" || ext == ".markdown" {
		// GitHub shows such a file as a page, which has no lines to point
		// at: this asks for its text.
		link += "?plain=1"
	}
	first, _ := strconv.Atoi(m[2])
	link += fmt.Sprintf("#L%d", first)
	if last, _ := strconv.Atoi(m[3]); last > first {
		link += fmt.Sprintf("-L%d", last)
	}
	return link
}

// OnWeb returns the names of the folders whose files Web gives an address
// for.
func (s *Set) OnWeb() []string {
	var names []string
	for _, f := range s.folders {
		if home, _, _ := f.web("."); home != "" {
			names = append(names, f.Name)
		}
	}
	return names
}

// web returns, for a directory of the folder, "." for the folder itself:
// the address on GitHub of the repository it is in, the start of the
// commit that repository is at, and the directory's path in it, "." at
// its top; all "" when there is no such address. The repository is the
// nearest one, so a file of a submodule is linked in the submodule's
// repository and not in the one that holds it.
func (f *folder) web(sub string) (home, commit, within string) {
	dir, err := filepath.Abs(filepath.Join(f.Path, filepath.FromSlash(sub)))
	if err != nil {
		return "", "", ""
	}
	work, git := repository(dir)
	if git == "" {
		return "", "", ""
	}
	within, err = filepath.Rel(work, dir)
	if err != nil || within == ".." || strings.HasPrefix(within, ".."+string(filepath.Separator)) {
		return "", "", ""
	}
	if home, commit = originOf(git), short(headOf(git)); home == "" || commit == "" {
		return "", "", ""
	}
	return home, commit, filepath.ToSlash(within)
}

// originOf returns the address on GitHub that the origin of a git
// directory names, or "".
func originOf(git string) string {
	for _, dir := range gitDirs(git) {
		raw, err := os.ReadFile(filepath.Join(dir, "config"))
		if err != nil {
			continue
		}
		in := false
		for line := range strings.SplitSeq(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "[") {
				in = line == `[remote "origin"]`
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			if !in || !ok || strings.TrimSpace(key) != "url" {
				continue
			}
			if m := github.FindStringSubmatch(strings.TrimSpace(value)); m != nil {
				return "https://github.com/" + m[1] + "/" + m[2]
			}
			return ""
		}
	}
	return ""
}
