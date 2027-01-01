package chat

import "testing"

func TestHasWord(t *testing.T) {
	for _, c := range []struct {
		text, word string
		want       bool
	}{
		{"Maybe the bot knows", "bot", true},
		{"what do you think, Bot?", "bot", true},
		{"The BOT's answer was wrong", "bot", true},
		{"bot", "bot", true},
		{"How do bots join a room?", "bot", false},
		{"I am no robot", "bot", false},
		{"my irc-bot is down", "bot", false},
		{"ask bot_7 about it", "bot", false},
		{"ask bot_7 about it", "bot_7", true},
		{"is the Docs Bot here?", " docs bot ", true},
		{"anything", "", false},
		{"", "bot", false},
	} {
		if got := hasWord(c.text, c.word); got != c.want {
			t.Errorf("hasWord(%q, %q) = %v, want %v", c.text, c.word, got, c.want)
		}
	}
}
