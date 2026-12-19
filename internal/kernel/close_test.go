package kernel_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/exlee/sherry/internal/kernel"
	"github.com/exlee/sherry/internal/runner"
)

// stubborn is a run that ignores cancellation and exits only when killed.
type stubborn struct {
	killed     chan struct{}
	once       sync.Once
	started    chan struct{}
	ignoreKill bool
}

func (s *stubborn) Write([]byte) error       { return nil }
func (s *stubborn) Resize(runner.Size) error { return nil }
func (s *stubborn) Kill()                    { s.once.Do(func() { close(s.killed) }) }

func (s *stubborn) Wait() runner.Result {
	close(s.started)

	if s.ignoreKill {
		select {}
	}

	<-s.killed

	return runner.Result{Exit: -1}
}

func startStubborn(proc *stubborn) kernel.StartFunc {
	return func(context.Context, runner.Spec, runner.Output) (kernel.Process, error) {
		return proc, nil
	}
}

func closeWithin(t *testing.T, k *kernel.Kernel, limit time.Duration) bool {
	t.Helper()

	done := make(chan bool, 1)

	go func() { done <- k.Close() }()

	select {
	case stopped := <-done:
		return stopped
	case <-time.After(limit):
		t.Fatalf("Close blocked on a run that ignores cancellation")

		return false
	}
}

// TestCloseKillsStubbornRun checks that Close kills a run that ignores
// cancellation, so Ctrl-C always ends sherry.
func TestCloseKillsStubbornRun(t *testing.T) {
	t.Parallel()

	proc := &stubborn{killed: make(chan struct{}), started: make(chan struct{})}
	grace := 10 * time.Millisecond
	k := kernel.New(kernel.Config{Start: startStubborn(proc), CloseGrace: grace}, "# %% cell: a\necho a\n")

	k.RunAll(nil)
	<-proc.started

	if !closeWithin(t, k, 100*grace) {
		t.Fatalf("Close reported a run that did not stop, but the run was killed")
	}
}

// TestCloseGivesUp checks that Close returns even when a killed run never
// ends.
func TestCloseGivesUp(t *testing.T) {
	t.Parallel()

	proc := &stubborn{killed: make(chan struct{}), started: make(chan struct{}), ignoreKill: true}
	grace := 10 * time.Millisecond
	k := kernel.New(kernel.Config{Start: startStubborn(proc), CloseGrace: grace}, "# %% cell: a\necho a\n")

	k.RunAll(nil)
	<-proc.started

	if closeWithin(t, k, 100*grace) {
		t.Fatalf("Close reported success for a run that never ended")
	}
}
