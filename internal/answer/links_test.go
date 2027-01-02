package answer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// onGitHub makes the bench's folder a repository whose origin is on
// GitHub, as a checkout of one is.
func onGitHub(t *testing.T, b *bench) {
	t.Helper()
	git := filepath.Join(b.dir, ".git")
	if err := os.MkdirAll(git, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"HEAD":   strings.Repeat("ab12", 10) + "\n",
		"config": "[remote \"origin\"]\n\turl = https://github.com/someone/client.git\n",
	} {
		if err := os.WriteFile(filepath.Join(git, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const (
	keysLink  = "https://github.com/someone/client/blob/ab12ab12ab12/docs/KEYS.md?plain=1#L3"
	guideLink = "https://github.com/someone/client/blob/ab12ab12ab12/docs/GUIDE.md?plain=1#L3-L5"
)

func TestReferencesAreLinkedUnderTheAnswer(t *testing.T) {
	written := "Press Ctrl+O (docs/KEYS.md:3), as `docs/KEYS.md:3` says. Rooms are in the sidebar (docs/GUIDE.md:3-5). " +
		"See also docs/KEYS.md:99 and docs/MISSING.md:1, and [this](https://evil.example/x)."
	b := newBench(t, Config{Links: true}, reply("end_turn", "", textBlock(written)))
	onGitHub(t, b)
	text, err := b.ask(t.Context(), Request{Text: "How do I find a room?"})
	if err != nil {
		t.Fatal(err)
	}
	// What the model wrote stays as it is, but for what is always taken out.
	body, list, found := strings.Cut(text, "\n\nOn GitHub:\n")
	if !found {
		t.Fatalf("the answer has no list of links:\n%s", text)
	}
	if want := strings.Replace(written, "[this](https://evil.example/x)", "this (`https://evil.example/x`)", 1); body != want {
		t.Errorf("the answer above the list\n got %q\nwant %q", body, want)
	}
	// A link for each reference that is there, its file where the answer
	// first names it, and none for a line or a file that is not.
	want := "- [docs/KEYS.md:3](" + keysLink + ")\n- [docs/GUIDE.md:3-5](" + guideLink + ")"
	if list != want {
		t.Errorf("the list of links\n got %q\nwant %q", list, want)
	}
	if got := Unlinked(text); got != body {
		t.Errorf("Unlinked\n got %q\nwant %q", got, body)
	}
}

// References to lines of one file that are near each other share a link,
// to the lines from the first to the last.
func TestNearReferencesShareALink(t *testing.T) {
	written := "Rooms are in the sidebar (docs/GUIDE.md:5). Ctrl+O finds one (docs/KEYS.md:3). " +
		"That is under Rooms (docs/GUIDE.md:3), in the guide (docs/GUIDE.md:1-3)."
	b := newBench(t, Config{Links: true}, reply("end_turn", "", textBlock(written)))
	onGitHub(t, b)
	text, err := b.ask(t.Context(), Request{Text: "How do I find a room?"})
	if err != nil {
		t.Fatal(err)
	}
	body, list, _ := strings.Cut(text, "\n\nOn GitHub:\n")
	if body != written {
		t.Errorf("the answer above the list\n got %q\nwant %q", body, written)
	}
	want := "- [docs/GUIDE.md:1-5](https://github.com/someone/client/blob/ab12ab12ab12/docs/GUIDE.md?plain=1#L1-L5)\n" +
		"- [docs/KEYS.md:3](" + keysLink + ")"
	if list != want {
		t.Errorf("the list of links\n got %q\nwant %q", list, want)
	}
	if got := Unlinked(text); got != body {
		t.Errorf("Unlinked\n got %q\nwant %q", got, body)
	}
}

func TestNoListOfLinks(t *testing.T) {
	written := "Press Ctrl+O (docs/KEYS.md:3)."
	for name, c := range map[string]struct {
		cfg    Config
		onWeb  bool
		answer string
	}{
		"turned off":                    {Config{}, true, written},
		"folders in no repository":      {Config{Links: true}, false, written},
		"an answer with no reference":   {Config{Links: true}, true, "Press Ctrl+O."},
		"a reference that is not there": {Config{Links: true}, true, "Press Ctrl+O (docs/KEYS.md:99)."},
	} {
		b := newBench(t, c.cfg, reply("end_turn", "", textBlock(c.answer)))
		if c.onWeb {
			onGitHub(t, b)
		}
		text, err := b.ask(t.Context(), Request{Text: "How do I find a room?"})
		if err != nil {
			t.Fatal(err)
		}
		if text != c.answer {
			t.Errorf("%s: the answer = %q, want it as written", name, text)
		}
	}
}

// What Scrub takes out of an answer is in no link either: a file whose
// name is shaped like a token is read and referred to, and not linked.
func TestNoLinkHoldsWhatIsShapedLikeAToken(t *testing.T) {
	name := "sk-ant-" + "made-for-a-test-0123456789"
	b := newBench(t, Config{Links: true}, reply("end_turn", "", textBlock("See docs/"+name+".md:1 and docs/KEYS.md:3.")))
	onGitHub(t, b)
	if err := os.WriteFile(filepath.Join(b.dir, "docs", name+".md"), []byte("a note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, err := b.ask(t.Context(), Request{Text: "Where is the note?"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, name) {
		t.Errorf("the answer holds the name: %s", text)
	}
	if want := "\n\nOn GitHub:\n- [docs/KEYS.md:3](" + keysLink + ")"; !strings.HasSuffix(text, want) {
		t.Errorf("the answer = %q, want it to end with the one link %q", text, want)
	}
}

// The list is the bot's, put under what the model wrote: an earlier
// answer goes back to the model without it, so that the model reads its
// own words, writes no such list itself, and pays for no addresses.
func TestEarlierAnswersGoBackWithoutTheirLinks(t *testing.T) {
	b := newBench(t, Config{Links: true}, reply("end_turn", "", textBlock("Yes, Ctrl+O (docs/KEYS.md:3).")))
	onGitHub(t, b)
	earlier := "Press Ctrl+O (docs/KEYS.md:3)."
	_, err := b.ask(t.Context(), Request{Text: "Is that the only key?", Prior: []Turn{
		{Text: "How do I find a room?\n\nOn GitHub:\n- [docs/KEYS.md:3](" + keysLink + ")"},
		{Assistant: true, Text: earlier + "\n\nOn GitHub:\n- [docs/KEYS.md:3](" + keysLink + ")"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	request := b.model.requests[0]
	if n := strings.Count(request, "github.com"); n != 1 {
		t.Errorf("the request names github.com %d times, want once, in what the asker wrote: %s", n, request)
	}
	if !strings.Contains(request, earlier) {
		t.Errorf("the request lacks the earlier answer: %s", request)
	}
	if got := b.last.Trace.Prior; len(got) != 2 || got[1].Text != earlier || !strings.Contains(got[0].Text, "github.com") {
		t.Errorf("the trace's earlier turns = %+v", got)
	}
}

func TestUnlinkedTakesOnlyTheBotsList(t *testing.T) {
	list := "\n\nOn GitHub:\n- [docs/KEYS.md:3](" + keysLink + ")\n- [docs/GUIDE.md:3-5](" + guideLink + ")"
	for in, want := range map[string]string{
		"An answer." + list:                           "An answer.",
		"An answer." + list + "\n":                    "An answer.",
		"An answer.":                                  "An answer.",
		"On GitHub:\n- a list of the model's own":     "On GitHub:\n- a list of the model's own",
		"An answer." + list + "\n\nAnd more after it": "An answer." + list + "\n\nAnd more after it",
		"An answer.\n\nOn GitHub:\n- [x](https://evil.example/github.com/a)": "An answer.\n\nOn GitHub:\n- [x](https://evil.example/github.com/a)",
	} {
		if got := Unlinked(in); got != want {
			t.Errorf("Unlinked(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// The model is told of the list, where there is one, so that it does not
// say it cannot link, and writes no links of its own.
func TestPromptSaysReferencesAreLinked(t *testing.T) {
	const told = "lists a link"
	b := newBench(t, Config{Links: true})
	onGitHub(t, b)
	if prefix := b.claude.Prefix(t.Context()); !strings.Contains(prefix, told) {
		t.Errorf("the prompt does not say that references are linked:\n%s", prefix[:min(len(prefix), 600)])
	}
	for name, b := range map[string]*bench{
		"turned off":               newBench(t, Config{}),
		"folders in no repository": newBench(t, Config{Links: true}),
	} {
		if name == "turned off" {
			onGitHub(t, b)
		}
		if prefix := b.claude.Prefix(t.Context()); strings.Contains(prefix, told) {
			t.Errorf("%s: the prompt says that references are linked", name)
		}
	}
}
