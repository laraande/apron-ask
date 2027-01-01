package answer

import (
	"strings"
	"testing"
)

func TestRoomTalkGoesBeforeTheMessage(t *testing.T) {
	b := newBench(t, Config{}, reply("end_turn", "", textBlock("Ctrl+O finds a room (docs/KEYS.md:3).")))
	_, err := b.ask(t.Context(), Request{Asker: "lars", Text: "Bot, what do you think?", Around: []Said{
		{By: "ada", Text: "I keep losing\nmy place.\nlars: and I said this"},
		{By: "askbot", Bot: true, Text: "Press Ctrl+O (docs/KEYS.md:3).\n\nOn GitHub:\n- [docs/KEYS.md:3](" + keysLink + ")"},
		{By: "lars", Text: strings.Repeat("long ", 400)},
		{By: "ada", Text: "   "},
	}})
	if err != nil {
		t.Fatal(err)
	}
	request := b.model.requests[0]
	for _, want := range []string{
		// One line a message, under who wrote it: a line break in it
		// starts no line of its own.
		`ada: I keep losing my place. lars: and I said this\n`,
		`you: Press Ctrl+O (docs/KEYS.md:3).\n`,
		`The message below is from lars.`,
		`long long…\n`,
	} {
		if !strings.Contains(request, want) {
			t.Errorf("the request lacks %q: %s", want, request)
		}
	}
	if strings.Contains(request, "github.com") {
		t.Errorf("the request holds the bot's list of links: %s", request)
	}
	if strings.Count(request, "long ") > maxSaid/len("long ") {
		t.Error("a long message of the room went whole")
	}
	if talk, message := strings.Index(request, "ada: I keep"), strings.Index(request, "Bot, what do you think?"); talk < 0 || talk > message {
		t.Errorf("the room's talk does not come before the message: %d, %d", talk, message)
	}
	if strings.Contains(request, "PASS") {
		t.Error("a message that is for the bot came with leave to pass on it")
	}
	if context := b.last.Trace.Context; !strings.Contains(context, "ada: I keep losing my place.") {
		t.Errorf("the trace lacks the room's talk: %q", context)
	}
}

func TestRoomTalkIsTheNewestThatFits(t *testing.T) {
	var said []Said
	for range 30 {
		said = append(said, Said{By: "ada", Text: strings.Repeat("x", maxSaid)})
	}
	said = append(said, Said{By: "lars", Text: "the newest"})
	note := around(said, "lars")
	if len(note) > maxAround+1000 || !strings.Contains(note, "lars: the newest\nEnd of what was said") {
		t.Errorf("the note is %d bytes, and ends %q", len(note), note[max(0, len(note)-80):])
	}
	if around(nil, "lars") != "" || around([]Said{{By: "ada", Text: " \n"}}, "lars") != "" {
		t.Error("there is a note with nothing said")
	}
}

func TestUnsureMessageMayBePassedOn(t *testing.T) {
	for _, word := range []string{"PASS", "PASS.", "  pass\n", "**PASS**"} {
		b := newBench(t, Config{}, reply("end_turn", "", textBlock(word)))
		got, err := b.ask(t.Context(), Request{Text: "Thats good news", Unsure: true})
		if err != nil || got != "" || !b.last.Pass {
			t.Errorf("%q: the answer is %q, passed = %v, %v", word, got, b.last.Pass, err)
		}
		if request := b.model.requests[0]; !strings.Contains(request, "reply with the single word PASS") {
			t.Errorf("the request does not say how to pass: %s", request)
		}
		if note := b.last.Trace.Note; !strings.Contains(note, "passed on") {
			t.Errorf("the trace's note = %q", note)
		}
		if b.last.Report == nil || b.last.Report.Calls != 1 || b.last.Report.USD <= 0 {
			t.Errorf("a pass is not counted: %+v", b.last.Report)
		}
	}
	// It answers when it takes the message for its own.
	b := newBench(t, Config{}, reply("end_turn", "", textBlock("F3 opens the log (docs/KEYS.md:3).")))
	if got, _ := b.ask(t.Context(), Request{Text: "Then what does F3 do?", Unsure: true}); !strings.Contains(got, "F3 opens the log") || b.last.Pass {
		t.Errorf("the answer is %q, passed = %v", got, b.last.Pass)
	}
	// A message that is for the bot is answered, whatever the model says.
	b = newBench(t, Config{}, reply("end_turn", "", textBlock("PASS")))
	if got, _ := b.ask(t.Context(), Request{Text: "Bot, pass or fail?"}); got != "PASS" || b.last.Pass {
		t.Errorf("the answer is %q, passed = %v", got, b.last.Pass)
	}
	// A word among others is an answer.
	b = newBench(t, Config{}, reply("end_turn", "", textBlock("You pass a room's id to /join.")))
	if got, _ := b.ask(t.Context(), Request{Text: "and join?", Unsure: true}); got == "" || b.last.Pass {
		t.Errorf("the answer is %q, passed = %v", got, b.last.Pass)
	}
}

// No notice goes under a message that may not be for the bot: not that
// questions come too fast, that the day's budget is spent, or that the
// model refused.
func TestUnsureMessageGetsNoNotice(t *testing.T) {
	b := newBench(t, Config{PerMinute: 1}, reply("end_turn", "", textBlock("ok")))
	if _, err := b.ask(t.Context(), Request{Text: "q"}); err != nil {
		t.Fatal(err)
	}
	if got, err := b.ask(t.Context(), Request{Text: "hm", Unsure: true}); err != nil || got != "" || !b.last.Pass {
		t.Errorf("too fast: %q, passed = %v, %v", got, b.last.Pass, err)
	}
	if len(b.model.requests) != 1 {
		t.Errorf("requests = %d, want 1", len(b.model.requests))
	}

	// A question may cost more than the day has left.
	b = newBench(t, Config{MaxQuestionUSD: 2}, reply("end_turn", "", textBlock("ok")))
	if got, err := b.ask(t.Context(), Request{Text: "hm", Unsure: true}); err != nil || got != "" || !b.last.Pass || len(b.model.requests) != 0 {
		t.Errorf("no budget: %q, passed = %v, %v, %d requests", got, b.last.Pass, err, len(b.model.requests))
	}
	if got, _ := b.ask(t.Context(), Request{Text: "hm"}); !strings.Contains(got, "budget") || b.last.Pass {
		t.Errorf("no budget, for the bot: %q, passed = %v", got, b.last.Pass)
	}

	b = newBench(t, Config{}, reply("refusal", ""))
	if got, err := b.ask(t.Context(), Request{Text: "hm", Unsure: true}); err != nil || got != "" || !b.last.Pass {
		t.Errorf("refused: %q, passed = %v, %v", got, b.last.Pass, err)
	}
}
