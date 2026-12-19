package server_test

import (
	"context"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/server"
)

// fakeClock hands out timers that fire only when the test fires them.
type fakeClock struct{ timers chan chan time.Time }

func (f fakeClock) after(time.Duration) <-chan time.Time {
	timer := make(chan time.Time, 1)
	f.timers <- timer

	return timer
}

// TestStopWhenAbandoned joins and leaves tabs at random. The watcher stops
// only when a full grace passes on a hub without tabs.
func TestStopWhenAbandoned(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		hub := server.NewHub()
		clock := fakeClock{timers: make(chan chan time.Time)}
		stopped := make(chan struct{})

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		done := make(chan struct{})

		go func() {
			defer close(done)

			hub.StopWhenAbandoned(ctx, time.Second, clock.after, func() { close(stopped) })
		}()

		var tabs []func()

		for range rapid.IntRange(1, 20).Draw(t, "steps") {
			if len(tabs) == 0 || rapid.Bool().Draw(t, "join") {
				tabs = append(tabs, server.Join(hub))

				continue
			}

			tabs[len(tabs)-1]()
			tabs = tabs[:len(tabs)-1]

			if len(tabs) > 0 {
				continue
			}

			timer := <-clock.timers

			if rapid.Bool().Draw(t, "rejoin") {
				tabs = append(tabs, server.Join(hub))

				timer <- time.Time{}

				continue
			}

			timer <- time.Time{}

			<-stopped
			<-done

			return
		}

		cancel()
		<-done

		select {
		case <-stopped:
			t.Fatal("stopped while a tab was open or before any tab left")
		default:
		}
	})
}
