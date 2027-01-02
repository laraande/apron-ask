package sources

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// checkout writes the files under base, making their directories.
func checkout(t *testing.T, base string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		full := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func origin(url string) string {
	return "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = " + url + "\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n"
}

func TestWebIsTheLinesOnGitHubAtTheCommit(t *testing.T) {
	base := t.TempDir()
	checkout(t, base, map[string]string{
		"repo/.git/HEAD":                         strings.Repeat("ab12", 10) + "\n",
		"repo/.git/config":                       origin("https://github.com/someone/client.git"),
		"repo/README.md":                         "top\n",
		"repo/docs/KEYS.md":                      strings.Repeat("a key\n", 30),
		"repo/internal/ui/app.go":                strings.Repeat("// code\n", 30),
		"repo/internal/ui/.hidden.go":            "// hidden\n",
		"repo/internal/ui/notes.txt":             "not read\n",
		"repo/spec/.git":                         "gitdir: ../.git/modules/spec\n",
		"repo/.git/modules/spec/HEAD":            "ref: refs/heads/main\n",
		"repo/.git/modules/spec/refs/heads/main": strings.Repeat("cd34", 10) + "\n",
		"repo/.git/modules/spec/config":          origin("git@github.com:other/spec.git"),
		"repo/spec/PROTOCOL.md":                  strings.Repeat("a rule\n", 30),
		"plain/C.md":                             "c\n",
	})
	s, err := Open([]Folder{
		{Name: "top", Path: filepath.Join(base, "repo"), Patterns: []string{"README.md"}, TopOnly: true},
		{Name: "docs", Path: filepath.Join(base, "repo", "docs")},
		{Name: "code", Path: filepath.Join(base, "repo", "internal")},
		{Name: "spec", Path: filepath.Join(base, "repo", "spec")},
		{Name: "plain", Path: filepath.Join(base, "plain")},
		{Name: "all", Path: filepath.Join(base, "repo")},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for ref, want := range map[string]string{
		// A markdown file is linked as its text, where lines can be pointed at.
		"docs/KEYS.md:12":    "https://github.com/someone/client/blob/ab12ab12ab12/docs/KEYS.md?plain=1#L12",
		"docs/KEYS.md:12-20": "https://github.com/someone/client/blob/ab12ab12ab12/docs/KEYS.md?plain=1#L12-L20",
		"docs/KEYS.md:12–20": "https://github.com/someone/client/blob/ab12ab12ab12/docs/KEYS.md?plain=1#L12-L20",
		"code/ui/app.go:7":   "https://github.com/someone/client/blob/ab12ab12ab12/internal/ui/app.go#L7",
		"code/ui/app.go:7-7": "https://github.com/someone/client/blob/ab12ab12ab12/internal/ui/app.go#L7",
		"top/README.md:1":    "https://github.com/someone/client/blob/ab12ab12ab12/README.md?plain=1#L1",
		// A submodule is a repository of its own, at its own commit.
		"spec/PROTOCOL.md:3": "https://github.com/other/spec/blob/cd34cd34cd34/PROTOCOL.md?plain=1#L3",
		// Also when it is read through a folder of the repository that holds it.
		"all/spec/PROTOCOL.md:3": "https://github.com/other/spec/blob/cd34cd34cd34/PROTOCOL.md?plain=1#L3",
		"all/docs/KEYS.md:12":    "https://github.com/someone/client/blob/ab12ab12ab12/docs/KEYS.md?plain=1#L12",
		// No link: a folder in no repository, a file the bot does not
		// read, a path that leaves the folder, and what is no reference.
		"plain/C.md:1":            "",
		"code/ui/notes.txt:1":     "",
		"code/ui/.hidden.go:1":    "",
		"code/ui/missing.go:1":    "",
		"docs/../.git/config:1":   "",
		"nowhere/KEYS.md:1":       "",
		"docs/KEYS.md":            "",
		"see docs/KEYS.md:12 now": "",
	} {
		if got := s.Web(ref); got != want {
			t.Errorf("Web(%q)\n got %q\nwant %q", ref, got, want)
		}
	}
	if got := s.OnWeb(); !slices.Equal(got, []string{"top", "docs", "code", "spec", "all"}) {
		t.Errorf("OnWeb = %v, want the five folders that are on GitHub", got)
	}
}

// The address of a repository is taken from its origin: the owner and the
// name on GitHub, and nothing else that the origin holds. An origin
// anywhere else gives no link.
// References to lines of one file that are near each other come as one.
func TestJoined(t *testing.T) {
	good := func(refs ...string) []Cite {
		var cites []Cite
		for _, ref := range refs {
			cites = append(cites, Cite{Ref: ref, OK: true})
		}
		return cites
	}
	for name, c := range map[string]struct {
		cites []Cite
		want  []string
	}{
		"none":                 {nil, nil},
		"one":                  {good("docs/A.md:7"), []string{"docs/A.md:7"}},
		"near, out of order":   {good("docs/A.md:7", "docs/A.md:10", "docs/A.md:9"), []string{"docs/A.md:7-10"}},
		"the same twice":       {good("docs/A.md:7", "docs/A.md:7"), []string{"docs/A.md:7"}},
		"ranges that overlap":  {good("docs/A.md:8-11", "docs/A.md:9-11", "docs/A.md:3"), []string{"docs/A.md:3-11"}},
		"one inside another":   {good("docs/A.md:80-120", "docs/A.md:90"), []string{"docs/A.md:80-120"}},
		"forty lines between":  {good("docs/A.md:83-86", "docs/A.md:126"), []string{"docs/A.md:83-126"}},
		"too far":              {good("docs/A.md:83-86", "docs/A.md:127"), []string{"docs/A.md:83-86", "docs/A.md:127"}},
		"a chain":              {good("docs/A.md:10", "docs/A.md:101", "docs/A.md:83", "docs/A.md:93"), []string{"docs/A.md:10", "docs/A.md:83-101"}},
		"files as first named": {good("code/b.go:90", "docs/A.md:7", "code/b.go:2", "docs/A.md:9"), []string{"code/b.go:2", "code/b.go:90", "docs/A.md:7-9"}},
		"another dash":         {good("docs/A.md:7–9", "docs/A.md:12"), []string{"docs/A.md:7-12"}},
		"only the good ones": {[]Cite{{Ref: "docs/A.md:7", OK: true}, {Ref: "docs/A.md:9"}, {Ref: "not a reference", OK: true}},
			[]string{"docs/A.md:7"}},
	} {
		if got := Joined(c.cites); !slices.Equal(got, c.want) {
			t.Errorf("%s: Joined = %q, want %q", name, got, c.want)
		}
	}
}

func TestWebTakesOnlyOwnerAndNameFromTheOrigin(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/someone/client":                               "https://github.com/someone/client/blob/",
		"https://github.com/someone/client.git":                           "https://github.com/someone/client/blob/",
		"https://github.com/someone/client/":                              "https://github.com/someone/client/blob/",
		"git@github.com:someone/client.git":                               "https://github.com/someone/client/blob/",
		"ssh://git@github.com/someone/client.git":                         "https://github.com/someone/client/blob/",
		"https://someone:a-token-of-theirs@github.com/someone/client.git": "https://github.com/someone/client/blob/",
		"https://x-access-token@github.com/someone/client":                "https://github.com/someone/client/blob/",
		"https://gitlab.com/someone/client.git":                           "",
		"https://github.com.evil.example/someone/client":                  "",
		"https://evil.example/github.com/someone/client":                  "",
		"https://github.com/someone":                                      "",
		"https://github.com/someone/client/extra":                         "",
		"https://github.com/../client":                                    "",
		"/home/someone/client":                                            "",
		"":                                                                "",
	} {
		base := t.TempDir()
		checkout(t, base, map[string]string{
			"repo/.git/HEAD":   strings.Repeat("ab12", 10) + "\n",
			"repo/.git/config": origin(url),
			"repo/docs/A.md":   "a\n",
		})
		s, err := Open([]Folder{{Name: "docs", Path: filepath.Join(base, "repo", "docs")}})
		if err != nil {
			t.Fatal(err)
		}
		got := s.Web("docs/A.md:1")
		s.Close()
		if want == "" && got != "" || want != "" && !strings.HasPrefix(got, want) {
			t.Errorf("origin %q: Web = %q, want it to start with %q", url, got, want)
		}
		if strings.Contains(got, "token") || strings.Contains(got, "@") {
			t.Errorf("origin %q: the link holds more than the owner and the name: %q", url, got)
		}
	}
}

// A worktree keeps its own HEAD, and the configuration of the repository
// it belongs to.
func TestWebOfAWorktree(t *testing.T) {
	base := t.TempDir()
	checkout(t, base, map[string]string{
		"repo/.git/HEAD":                   strings.Repeat("ab12", 10) + "\n",
		"repo/.git/config":                 origin("https://github.com/someone/client.git"),
		"repo/.git/worktrees/wt/HEAD":      strings.Repeat("ef56", 10) + "\n",
		"repo/.git/worktrees/wt/commondir": "../..\n",
		"wt/.git":                          "gitdir: " + filepath.Join(base, "repo", ".git", "worktrees", "wt") + "\n",
		"wt/docs/A.md":                     "a\n",
	})
	s, err := Open([]Folder{{Name: "docs", Path: filepath.Join(base, "wt", "docs")}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, want := s.Web("docs/A.md:1"), "https://github.com/someone/client/blob/ef56ef56ef56/docs/A.md?plain=1#L1"; got != want {
		t.Errorf("Web = %q, want %q", got, want)
	}
}
