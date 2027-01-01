package chat

import (
	"fmt"
	"testing"
)

func TestApronLinks(t *testing.T) {
	for text, want := range map[string]string{
		// Both forms of a link to a message (PROTOCOL.md, A.4).
		"see https://link.apron.chat/#server=wss://chat.example/ws&room=general&message=1724803200042 there": "[{wss://chat.example/ws general 1724803200042}]",
		"apron:?server=wss://chat.example/ws&room=general&message=1724803200042":                             "[{wss://chat.example/ws general 1724803200042}]",
		// Without a server it is a link into the server it was written on.
		"apron:?room=ops&message=7": "[{ ops 7}]",
		// What ends a link in a sentence or in markdown is no part of it.
		"(https://link.apron.chat/#room=ops&message=7).":             "[{ ops 7}]",
		"[this](https://link.apron.chat/#room=ops&message=7)":        "[{ ops 7}]",
		"<apron:?room=ops&message=7>, and `apron:?room=a&message=8`": "[{ ops 7} { a 8}]",
		// The first value of a key that comes twice, unknown keys left out, and an escaped value.
		"apron:?room=ops&room=other&message=7&message=9&x=y": "[{ ops 7}]",
		"apron:?room=a%20b&message=7":                        "[{ a b 7}]",
		// Each once, in their order.
		"apron:?room=b&message=2 apron:?room=a&message=1 apron:?room=b&message=2": "[{ b 2} { a 1}]",
		// No link to a message: a room, a person, an invite, a sign-in, a message that is none, another address.
		"https://link.apron.chat/#server=wss://chat.example/ws&room=general":   "[]",
		"apron:?room=general&user=ada":                                         "[]",
		"https://link.apron.chat/#server=wss://chat.example/ws&token=inv_Qm7x": "[]",
		"apron:?room=general&message=7&token=Hk41x9":                           "[]",
		"apron:?room=general&message=soon":                                     "[]",
		"apron:?room=general&message=-4":                                       "[]",
		"apron:?room=general&message=0":                                        "[]",
		"apron:?message=7":                                                     "[]",
		"https://link.apron.chat/other#room=general&message=7":                 "[]",
		"https://example.org/#room=general&message=7":                          "[]",
		"no link at all": "[]",
	} {
		if got := fmt.Sprint(apronLinks(text)); got != want {
			t.Errorf("%q: links = %s, want %s", text, got, want)
		}
	}
}

func TestSameServer(t *testing.T) {
	for _, c := range []struct {
		link, own string
		want      bool
	}{
		{"wss://chat.example/ws", "wss://chat.example/ws", true},
		{"wss://chat.example/", "wss://chat.example", true},
		{"wss://Chat.Example/ws/", "wss://chat.example/ws", true},
		{"ws://127.0.0.1:8080/ws", "ws://127.0.0.1:8080/ws", true},
		{"wss://chat.example/ws", "wss://other.example/ws", false},
		{"wss://chat.example.evil.org/ws", "wss://chat.example/ws", false},
		{"wss://chat.example/ws", "ws://chat.example/ws", false},
		{"wss://chat.example:8443/ws", "wss://chat.example/ws", false},
		{"wss://chat.example/other", "wss://chat.example/ws", false},
		{"wss://user@chat.example/ws", "wss://chat.example/ws", false},
		{"chat.example/ws", "wss://chat.example/ws", false},
		{"wss://chat.example/ws", "", false},
		{"", "", false},
		{"%zz", "wss://chat.example/ws", false},
	} {
		if got := sameServer(c.link, c.own); got != c.want {
			t.Errorf("sameServer(%q, %q) = %v", c.link, c.own, got)
		}
	}
}
