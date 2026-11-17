package uiproto

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
)

// Environment variables of a cell run in the editor. `sherry ui` sends its
// element to the socket instead of stdout, so the element reaches the
// output also from inside $(...).
const (
	EnvSocket = "SHERRY_SOCKET"
	EnvRun    = "SHERRY_RUN"
)

// VarPrefix starts the names of the variables that hold `sherry ui` input
// values.
const VarPrefix = "REF_"

// VarName returns the variable that the editor exports with the value of
// input id. `sherry ui text_input` prints the name; cells read the value
// with ${!NAME}.
func VarName(id string) string {
	return VarPrefix + id
}

// IDLen is the length of a hashed input ID.
const IDLen = 8

// InputID returns the stable ID of an input: its name= attribute, or a
// hash of its attributes. The ID, and so the variable name, is the same in
// the editor, outside it and on every run, so the variable can also be
// set by hand.
func (e Element) InputID() string {
	if name := e.Attrs[AttrName]; name != "" {
		return name
	}

	hash := sha256.New()
	hash.Write([]byte(e.Kind))

	for _, key := range slices.Sorted(maps.Keys(e.Attrs)) {
		_, _ = fmt.Fprintf(hash, "\x00%s\x00%s", key, e.Attrs[key]) // A hash never fails to write.
	}

	return base32.StdEncoding.EncodeToString(hash.Sum(nil))[:IDLen]
}

// Request is one element that `sherry ui` sends to the socket.
type Request struct {
	Run     string  `json:"run"`
	Element Element `json:"element"`
}

// Reply answers a Request. Value is the current value of an input.
type Reply struct {
	Value string `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

// ErrRejected is returned when the editor refuses an element.
var ErrRejected = errors.New("editor rejected the element")

// Send shows element in the run of the editor at socket and returns the
// current value of an input element.
func Send(ctx context.Context, socket, run string, element Element) (string, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socket)
	if err != nil {
		return "", fmt.Errorf("connect to the editor: %w", err)
	}
	defer func() { _ = conn.Close() }()

	if err := json.NewEncoder(conn).Encode(Request{Run: run, Element: element}); err != nil {
		return "", fmt.Errorf("send ui element: %w", err)
	}

	var reply Reply

	err = decodeLimited(conn, &reply)
	if err != nil {
		return "", fmt.Errorf("read ui reply: %w", err)
	}

	if reply.Error != "" {
		return "", fmt.Errorf("%w: %s", ErrRejected, reply.Error)
	}

	return reply.Value, nil
}

// ReadRequest reads the request of one `sherry ui` connection.
func ReadRequest(r io.Reader) (Request, error) {
	var req Request

	err := decodeLimited(r, &req)

	return req, err
}

// WriteReply answers one `sherry ui` connection.
func WriteReply(w io.Writer, reply Reply) error {
	if err := json.NewEncoder(w).Encode(reply); err != nil {
		return fmt.Errorf("write ui reply: %w", err)
	}

	return nil
}

func decodeLimited(r io.Reader, value any) error {
	return json.NewDecoder(io.LimitReader(r, MaxPayload)).Decode(value) //nolint:wrapcheck // Callers wrap.
}
