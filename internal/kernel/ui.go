package kernel

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"axk.sh/sherry/internal/notebook"
	"axk.sh/sherry/internal/runner"
	"axk.sh/sherry/internal/uiproto"
)

// uiSocketName is the file name of the `sherry ui` socket.
const uiSocketName = "ui.sock"

// uiIDSeparator joins the cell ID and the position of an input in its run.
const uiIDSeparator = "/"

// Errors of the `sherry ui` socket.
var (
	ErrNoRun   = errors.New("no such run")
	ErrNoInput = errors.New("no such input")
)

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

// closeUI stops the socket.
func (k *Kernel) closeUI() {
	if k.uiListener == nil {
		return
	}

	_ = k.uiListener.Close()
	_ = os.RemoveAll(k.uiDir)
}

// attachUI gives run a token and passes the socket to its environment.
func (k *Kernel) attachUI(run *activeRun, spec *runner.Spec) {
	if k.uiPath == "" {
		return
	}

	run.token = rand.Text()
	spec.Env = append(slices.Clone(spec.Env), uiproto.EnvSocket+"="+k.uiPath, uiproto.EnvRun+"="+run.token)
}

func (k *Kernel) serveUI(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	var reply uiproto.Reply

	req, err := uiproto.ReadRequest(conn)
	if err == nil {
		reply.Value, err = k.show(req)
	}

	if err != nil {
		reply.Error = err.Error()
	}

	if err := uiproto.WriteReply(conn, reply); err != nil {
		slog.Debug("ui reply", "error", err)
	}
}

// show records the element of req in the output of its run and returns the
// current value of an input element.
func (k *Kernel) show(req uiproto.Request) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	i := slices.IndexFunc(k.cells, func(c *cell) bool {
		return c.run != nil && c.run.token != "" && c.run.token == req.Run
	})
	if i < 0 {
		return "", ErrNoRun
	}

	c := k.cells[i]
	element := req.Element
	element.ID, element.Value = "", nil

	if element.Input() {
		// The position in the run names the input, so a rerun finds the
		// value that the browser set.
		element.ID = c.view.ID + uiIDSeparator + strconv.Itoa(c.run.inputs)
		c.run.inputs++

		value, ok := k.uiValues[element.ID]
		if !ok {
			value = element.Attrs[uiproto.AttrDefault]
		}

		element.Value = &value
	}

	k.record(c, LogEntry{Stream: runner.Stdout, Element: &element})

	if element.Value == nil {
		return "", nil
	}

	return *element.Value, nil
}

// SetUIValue stores the browser value of the input id and reruns its cell.
func (k *Kernel) SetUIValue(id, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	cellID, _, ok := strings.Cut(id, uiIDSeparator)
	if !ok {
		return fmt.Errorf("%q: %w", id, ErrNoInput)
	}

	c, _, err := k.find(cellID)
	if err != nil {
		return err
	}

	if old, ok := k.uiValues[id]; ok && old == value {
		return nil
	}

	k.uiValues[id] = value

	if c.kind() == notebook.KindCell {
		k.schedule(c)
		k.signal()
	}

	return nil
}
