package chat

import (
	"sync/atomic"
	"testing"
	"time"
)

// The bot's library does not wait for a handler when it closes, so a
// message can reach a room's queue while the bot stops, or after. Close
// waits for what was queued before it, and nothing is started after.
func TestNoWorkIsStartedOnceTheBotIsClosing(t *testing.T) {
	s := &Service{queues: map[string]*queue{}}
	var ran atomic.Int32
	slow := func() {
		time.Sleep(20 * time.Millisecond)
		ran.Add(1)
	}
	s.enqueue("room", slow)
	s.enqueue("room", slow)
	s.enqueue("thread", slow)
	s.finish()
	if n := ran.Load(); n != 3 {
		t.Fatalf("closing waited for %d of the 3 pieces of work queued before it", n)
	}

	late := func() { ran.Add(1) }
	s.enqueue("room", late)
	s.enqueue("another thread", late)
	s.work.Wait()
	if n := ran.Load(); n != 3 {
		t.Errorf("%d pieces of work were started after the bot closed", n-3)
	}
	if len(s.queues) != 0 {
		t.Errorf("queues were made after the bot closed: %d", len(s.queues))
	}
}
