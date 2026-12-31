package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/apron-chat/apron-server-go/apron"
)

// closedPrefix starts the title of a thread whose conversation has ended.
const closedPrefix = "(closed) "

// errClass says what kind of error err is, for the log. It never holds
// the text of an error from connecting, which can carry the server's
// address; a server's error reply is the server's own words about a
// request, and is given.
func errClass(err error) string {
	var reply *apron.Error
	switch {
	case err == nil:
		return ""
	case errors.As(err, &reply):
		return fmt.Sprintf("the server refused (%d): %s", reply.Code, reply.Message)
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, apron.ErrClosed):
		return "the connection is closed"
	default:
		return "connection error"
	}
}

// Describe says why Start failed, in words that are safe to log: an error
// the bot made itself, which names no address, is given as it is, and one
// from the connection only by its kind.
func Describe(err error) string {
	if err == nil {
		return ""
	}
	if text := err.Error(); strings.HasPrefix(text, "chat: ") {
		return text
	}
	return errClass(err)
}

// refused reports whether err is the server's refusal of a request, which
// trying again would not change: not supported, denied, or not valid.
func refused(err error) bool {
	var reply *apron.Error
	if !errors.As(err, &reply) {
		return false
	}
	switch reply.Code {
	case apron.CodeUnsupported, apron.CodeDenied, apron.CodeInvalidParams:
		return true
	}
	return false
}
