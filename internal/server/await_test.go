package server_test

import (
	"context"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/server"
)

// TestAwaitTab checks that AwaitTab reports a tab that joined before or
// during the wait, and reports none when the wait ends first.
func TestAwaitTab(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		hub := server.NewHub()
		timer := make(chan time.Time, 1)
		after := func(time.Duration) <-chan time.Time { return timer }
		joins := rapid.Bool().Draw(t, "joins")

		if joins {
			server.Join(hub)
		} else {
			timer <- time.Time{}
		}

		if got := hub.AwaitTab(context.Background(), time.Second, after); got != joins {
			t.Fatalf("AwaitTab = %v, tab joined = %v", got, joins)
		}
	})
}
