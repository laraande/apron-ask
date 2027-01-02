package main

import (
	"strings"
	"testing"
)

func TestEvalArgs(t *testing.T) {
	for _, c := range []struct {
		args       []string
		path, only string
		ok         bool
	}{
		{nil, "eval/apron.toml", "", true},
		{[]string{"mine.toml"}, "mine.toml", "", true},
		{[]string{"--only", "2.0 be released"}, "eval/apron.toml", "2.0 be released", true},
		{[]string{"-only", "jump", "mine.toml"}, "mine.toml", "jump", true},
		{[]string{"mine.toml", "--only=jump to"}, "mine.toml", "jump to", true},
		{[]string{"--only"}, "", "", false},
		{[]string{"a.toml", "b.toml"}, "", "", false},
		{[]string{"--all"}, "", "", false},
	} {
		path, only, ok := evalArgs(c.args)
		if ok != c.ok || ok && (path != c.path || only != c.only) {
			t.Errorf("evalArgs(%q) = %q, %q, %v", c.args, path, only, ok)
		}
	}
}

func TestNewsOf(t *testing.T) {
	text := "# Title\n\nWhat this file is.\n\n## v0.2.0\n\n- Newer.\n- And more.\n\n## v0.1.0\n\n- The first.\n"
	for version, want := range map[string]string{
		"v0.2.0": "- Newer.\n- And more.",
		"v0.1.0": "- The first.",
		"v0.3.0": "",
		"dev":    "",
		"":       "",
	} {
		if got := newsOf(text, version); got != want {
			t.Errorf("newsOf(%q) = %q, want %q", version, got, want)
		}
	}
}

// Each version the file names says something, in few enough words to post
// in a room.
func TestChangesHasNewsForEachVersion(t *testing.T) {
	versions := 0
	for line := range strings.SplitSeq(changes, "\n") {
		version, ok := strings.CutPrefix(line, "## ")
		if !ok {
			continue
		}
		versions++
		if !release.MatchString(version) {
			t.Errorf("the heading %q is not a version's tag, such as v0.3.0", line)
		}
		if news := newsOf(changes, version); news == "" || len(news) > 1500 {
			t.Errorf("the news of %s is %d bytes, want some and at most 1500", version, len(news))
		}
	}
	if versions == 0 {
		t.Error("CHANGES.md names no version")
	}
}
