package kernel

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"axk.sh/sherry/internal/runner"
	"axk.sh/sherry/internal/uiproto"
)

// uiSocketName is the file name of the `sherry ui` socket.
const uiSocketName = "ui.sock"

// Errors of the `sherry ui` socket.
var (
	ErrNoRun   = errors.New("no such run")
	ErrNoInput = errors.New("no such input")
	ErrNoReply = errors.New("the run ended before an answer")
)

// uiInput is a blocking element that waits for the browser.
type uiInput struct {
	cell  *cell
	reply chan string
}

// openUI starts the socket that `sherry ui` in the cells sends elements to.
// Without the socket, `sherry ui` falls back to stdout.
func (k *Kernel) openUI() {
	dir, err := os.MkdirTemp("", "sherry-ui-")
	if err != nil {
		slog.Warn("ui socket", "error", err)

		return
	}

	path := filepath.Join(dir, uiSocketName)

	listener, err := (&net.ListenConfig{}).Listen(k.ctx, "unix", path)
	if err != nil {
		_ = os.RemoveAll(dir)

		slog.Warn("ui socket", "error", err)

		return
	}

	k.uiDir, k.uiPath, k.uiListener = dir, path, listener

	k.wg.Go(func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}

			k.wg.Go(func() { k.serveUI(conn) })
		}
	})
}

// closeUI stops the socket. Waiting connections end with their runs.
func (k *Kernel) closeUI() {
	if k.uiListener == nil {
		return
	}

	_ = k.uiListener.Close()
	_ = os.RemoveAll(k.uiDir)
}

// attachUI gives run a token and passes the socket to its environment.
func (k *Kernel) attachUI(ctx context.Context, run *activeRun, spec *runner.Spec) {
	run.done = ctx.Done()

	if k.uiPath == "" {
		return
	}

	run.token = rand.Text()
	spec.Env = append(slices.Clone(spec.Env), uiproto.EnvSocket+"="+k.uiPath, uiproto.EnvRun+"="+run.token)
}

func (k *Kernel) serveUI(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	reply := func(r uiproto.Reply) {
		if err := uiproto.WriteReply(conn, r); err != nil {
			slog.Debug("ui reply", "error", err)
		}
	}

	req, err := uiproto.ReadRequest(conn)
	if err != nil {
		reply(uiproto.Reply{Error: err.Error()})

		return
	}

	id, answer, done, err := k.show(req)
	if err != nil {
		reply(uiproto.Reply{Error: err.Error()})

		return
	}

	if answer == nil {
		reply(uiproto.Reply{})

		return
	}

	select {
	case value := <-answer:
		reply(uiproto.Reply{Value: value})
	case <-done:
		k.mu.Lock()
		delete(k.inputs, id)
		k.mu.Unlock()

		reply(uiproto.Reply{Error: ErrNoReply.Error()})
	}
}

// show records the element of req in the output of its run. For a blocking
// element it returns the ID and the channel of the answer; done closes when
// the run ends.
func (k *Kernel) show(req uiproto.Request) (string, <-chan string, <-chan struct{}, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	i := slices.IndexFunc(k.cells, func(c *cell) bool {
		return c.run != nil && c.run.token != "" && c.run.token == req.Run
	})
	if i < 0 {
		return "", nil, nil, ErrNoRun
	}

	c := k.cells[i]
	element := req.Element
	element.ID, element.Answer = "", nil

	var answer chan string

	if element.Blocking() {
		k.nextInput++
		element.ID = "i" + strconv.Itoa(k.nextInput)
		answer = make(chan string, 1)
		k.inputs[element.ID] = &uiInput{cell: c, reply: answer}
	}

	k.record(c, LogEntry{Stream: runner.Stdout, Element: &element})

	return element.ID, answer, c.run.done, nil
}

// Answer passes the browser answer to the blocking element id.
func (k *Kernel) Answer(id, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	input, ok := k.inputs[id]
	if !ok {
		return fmt.Errorf("%q: %w", id, ErrNoInput)
	}

	delete(k.inputs, id)

	input.reply <- value

	// Snapshots share the elements, so the answered element is a copy.
	log := input.cell.view.Log
	for i, entry := range log {
		if entry.Element != nil && entry.Element.ID == id {
			answered := *entry.Element
			answered.Answer = &value
			log[i].Element = &answered
			k.cfg.Emit(Event{Type: EventAnswer, Cell: input.cell.view.ID, Element: &answered})
		}
	}

	return nil
}
