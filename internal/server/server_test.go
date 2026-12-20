package server_test

import (
	"errors"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/kernel"
	"github.com/exlee/sherry/internal/runner"
	"github.com/exlee/sherry/internal/server"
)

// fakeKernel counts saves and accepts every other action.
type fakeKernel struct{ saves int }

func (k *fakeKernel) SnapshotAnd(fn func()) kernel.Snapshot {
	fn()

	return kernel.Snapshot{}
}

func (k *fakeKernel) Save(string, int, []kernel.CellInput) error {
	k.saves++

	return nil
}

func (k *fakeKernel) Run(string, runner.Size) error    { return nil }
func (k *fakeKernel) RunAll([]string)                  {}
func (k *fakeKernel) SetTags([]string)                 {}
func (k *fakeKernel) Stop(string) error                { return nil }
func (k *fakeKernel) SetWidget(string, string) error   { return nil }
func (k *fakeKernel) Input(string, []byte) error       { return nil }
func (k *fakeKernel) Resize(string, runner.Size) error { return nil }

// TestPlayRejectsSaves checks that play mode never writes the notebook and
// still dispatches every other action; edit mode saves.
func TestPlayRejectsSaves(t *testing.T) {
	t.Parallel()

	types := []string{
		server.MsgSave, server.MsgRun, server.MsgRunAll, server.MsgStop,
		server.MsgWidget, server.MsgInput, server.MsgResize, server.MsgTags,
	}

	rapid.Check(t, func(rt *rapid.T) {
		play := rapid.Bool().Draw(rt, "play")
		msgType := rapid.SampledFrom(types).Draw(rt, "type")
		body := rapid.String().Draw(rt, "body")

		k := &fakeKernel{}

		srv, err := server.New(server.Config{Kernel: k, Hub: server.NewHub(), Play: play})
		if err != nil {
			rt.Fatal(err)
		}

		err = srv.Dispatch(server.ClientMessage{Type: msgType, Cells: []kernel.CellInput{{Body: body}}})

		saving := msgType == server.MsgSave

		switch {
		case saving && play:
			if !errors.Is(err, server.ErrReadOnly) || k.saves != 0 {
				rt.Fatalf("play save: err %v, saves %d", err, k.saves)
			}
		case saving:
			if err != nil || k.saves != 1 {
				rt.Fatalf("edit save: err %v, saves %d", err, k.saves)
			}
		case err != nil:
			rt.Fatalf("%s: %v", msgType, err)
		}
	})
}
