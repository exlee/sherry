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
	"strings"

	"axk.sh/sherry/internal/capture"
	"axk.sh/sherry/internal/runner"
	"axk.sh/sherry/internal/uiproto"
)

// uiSocketName is the file name of the `sherry ui` socket.
const uiSocketName = "ui.sock"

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

// uiInput is one `sherry ui` input.
type uiInput struct {
	cell  *cell
	value string
	// typed is set once the browser sent a value; until then the value
	// follows the default.
	typed bool
}

// show records the element of req in the output of its run. For an input
// it returns the variable name that stands for the value.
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

	if !element.Input() {
		k.record(c, LogEntry{Stream: runner.Stdout, Element: &element})

		return "", nil
	}

	id := element.InputID()
	if _, ok := k.uiInputs[id]; !ok {
		k.uiInputs[id] = &uiInput{}
	}

	input := k.uiInputs[id]
	input.cell = c

	if !input.typed {
		input.value = element.Attrs[uiproto.AttrDefault]
	}

	value := input.value
	element.ID, element.Value = id, &value
	k.record(c, LogEntry{Stream: runner.Stdout, Element: &element})

	return uiproto.VarName(id), nil
}

// uiVars maps the variable name of every input to its value.
func (k *Kernel) uiVars() map[string]string {
	vars := make(map[string]string, len(k.uiInputs))
	for id, input := range k.uiInputs {
		vars[uiproto.VarName(id)] = input.value
	}

	return vars
}

// SetUIValue stores the browser value of the input id. The cell of the
// input does not rerun; the cells that read a variable holding its name
// rerun with the new value.
func (k *Kernel) SetUIValue(id, value string) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	input, ok := k.uiInputs[id]
	if !ok {
		return fmt.Errorf("%q: %w", id, ErrNoInput)
	}

	if input.typed && input.value == value {
		return nil
	}

	input.value, input.typed = value, true

	// Snapshots share the elements, so the log gets a copy.
	log := input.cell.view.Log
	for i, entry := range log {
		if entry.Element != nil && entry.Element.ID == id {
			updated := *entry.Element
			updated.Value = &value
			log[i].Element = &updated
		}
	}

	k.propagateVar(uiproto.VarName(id))
	k.signal()

	return nil
}

// propagateVar reruns the readers of name and of the variables that hold
// name, such as RESULT in RESULT=$(sherry ui text_input).
func (k *Kernel) propagateVar(name string) {
	from := -1

	var (
		keys  []capture.Key
		setup bool
	)

	for index, c := range k.cells {
		if !c.hasDelta {
			continue
		}

		for key, decl := range c.delta.Set {
			if key.Kind != capture.Var || !strings.Contains(decl, name) {
				continue
			}

			if from < 0 {
				from = index
			}

			keys = append(keys, key)
			setup = setup || k.setupReads(key)
		}
	}

	if len(keys) > 0 {
		k.propagate(from, keys, setup)
	}
}
