package main

import (
	"strings"
	"testing"
)

func TestEvalArgs(t *testing.T) {
	for _, c := range []struct {
		args []string
		want evalOptions
		ok   bool
	}{
		{nil, evalOptions{path: "eval/apron.toml"}, true},
		{[]string{"mine.toml"}, evalOptions{path: "mine.toml"}, true},
		{[]string{"--only", "2.0 be released"}, evalOptions{path: "eval/apron.toml", only: "2.0 be released"}, true},
		{[]string{"-only", "jump", "mine.toml"}, evalOptions{path: "mine.toml", only: "jump"}, true},
		{[]string{"mine.toml", "--only=jump to"}, evalOptions{path: "mine.toml", only: "jump to"}, true},
		{[]string{"--only=--x"}, evalOptions{path: "eval/apron.toml", only: "--x"}, true},
		{[]string{"--spent=/kept/steps.usd", "--max-usd=0.50", "--only=jump"},
			evalOptions{path: "eval/apron.toml", only: "jump", spent: "/kept/steps.usd", max: 0.5}, true},
		{[]string{"--spent", "steps.usd", "--max-usd", "1"}, evalOptions{path: "eval/apron.toml", spent: "steps.usd", max: 1}, true},
		{[]string{"--only"}, evalOptions{}, false},
		{[]string{"a.toml", "b.toml"}, evalOptions{}, false},
		{[]string{"--all"}, evalOptions{}, false},
		// A limit and where the count is kept go together, and a limit is an amount.
		{[]string{"--spent=steps.usd"}, evalOptions{}, false},
		{[]string{"--max-usd=1"}, evalOptions{}, false},
		{[]string{"--spent=steps.usd", "--max-usd=0"}, evalOptions{}, false},
		{[]string{"--spent=steps.usd", "--max-usd=-1"}, evalOptions{}, false},
		{[]string{"--spent=steps.usd", "--max-usd=plenty"}, evalOptions{}, false},
		{[]string{"--spent=", "--max-usd=1"}, evalOptions{}, false},
	} {
		got, ok := evalArgs(c.args)
		if ok != c.ok || ok && got != c.want {
			t.Errorf("evalArgs(%q) = %+v, %v, want %+v", c.args, got, ok, c.want)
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
