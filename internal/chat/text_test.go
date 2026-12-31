package chat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/apron-chat/apron-server-go/apron"
)

func TestErrClassKeepsConnectionTextOut(t *testing.T) {
	dial := errors.New(`dial tcp: lookup chat.example: no such host`)
	if got := errClass(dial); strings.Contains(got, "chat.example") {
		t.Errorf("errClass = %q", got)
	}
	if got := Describe(dial); strings.Contains(got, "chat.example") {
		t.Errorf("Describe = %q", got)
	}
	if got := errClass(&apron.Error{Code: apron.CodeDenied, Message: "no"}); !strings.Contains(got, "no") {
		t.Errorf("errClass of a reply = %q", got)
	}
	if got := errClass(context.DeadlineExceeded); got != "timed out" {
		t.Errorf("errClass of a timeout = %q", got)
	}
}
