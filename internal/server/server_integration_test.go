//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"axk.sh/sherry/internal/kernel"
	"axk.sh/sherry/internal/server"
	"axk.sh/sherry/internal/theme"
	"axk.sh/sherry/internal/uiproto"
)

const notebook = `# %% cell: greet
# @text WHO default=world
echo "hello $WHO"
sherry ui link https://example.test "docs"
`

func start(t *testing.T) (*httptest.Server, *server.Server) {
	t.Helper()

	return startSource(t, notebook)
}

func startSource(t *testing.T, notebook string) (*httptest.Server, *server.Server) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "nb.sh")
	if err := os.WriteFile(path, []byte(notebook), 0o600); err != nil {
		t.Fatal(err)
	}

	bin := filepath.Join(t.TempDir(), "sherry")
	if out, err := goBuild(t, "go", "build", "-o", bin, "axk.sh/sherry"); err != nil {
		t.Fatalf("build sherry: %v\n%s", err, out)
	}

	hub := server.NewHub()
	k := kernel.New(kernel.Config{Path: path, Bin: bin, Env: []string{"PATH=" + os.Getenv("PATH")}, Emit: hub.Emit}, notebook)

	t.Cleanup(func() { k.Close() })

	themes, _ := theme.Load("")

	srv, err := server.New(server.Config{Kernel: k, Hub: hub, Themes: themes, Theme: theme.Default})
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	return ts, srv
}

// TestTokenRequired checks that the page needs the token and that the token
// URL sets the cookie.
func TestTokenRequired(t *testing.T) {
	t.Parallel()

	ts, srv := start(t)

	resp, err := get(t, http.DefaultClient, ts.URL+"/")
	if err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("no token: status %d", resp.StatusCode)
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	resp, err = get(t, client, ts.URL+"/?"+server.TokenParam+"="+srv.Token())
	if err != nil {
		t.Fatal(err)
	}

	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusSeeOther || len(resp.Cookies()) == 0 || resp.Cookies()[0].Name != server.CookieName {
		t.Fatalf("token visit: status %d cookies %v", resp.StatusCode, resp.Cookies())
	}
}

// TestRunOverWebSocket checks the round trip: hello, run, text output, the
// UI element from `sherry ui`, and a widget change that reruns the cell.
func TestRunOverWebSocket(t *testing.T) {
	t.Parallel()

	ts, srv := start(t)
	ctx := t.Context()

	header := http.Header{"Cookie": {server.CookieName + "=" + srv.Token()}}

	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.CloseNow() }()

	if resp.Body != nil {
		_ = resp.Body.Close()
	}

	var hello server.Hello

	read(t, conn, &hello)

	if hello.Type != server.MsgHello || len(hello.Notebook.Cells) != 1 || len(hello.Themes) == 0 {
		t.Fatalf("hello %+v", hello)
	}

	id := hello.Notebook.Cells[0].ID

	send(t, conn, server.ClientMessage{Type: server.MsgRun, Cell: id})
	text, element := collect(t, conn, id)

	if !strings.Contains(text, "hello world") || element == nil || element.Kind != uiproto.KindLink {
		t.Fatalf("output %q element %+v", text, element)
	}

	send(t, conn, server.ClientMessage{Type: server.MsgWidget, Name: "WHO", Value: "sherry"})

	if text, _ := collect(t, conn, id); !strings.Contains(text, "hello sherry") {
		t.Fatalf("rerun output %q", text)
	}
}

// askNotebook reads a text_input inside command substitution, so the
// element cannot travel on stdout.
const askNotebook = `# %% cell: ask
RESULT=$(sherry ui text_input placeholder="Insert result" default=1)
echo "got $RESULT"
`

// TestTextInputAnswer checks that `sherry ui text_input` in $(...) shows its
// element through the socket, waits for the browser answer and prints it.
func TestTextInputAnswer(t *testing.T) {
	t.Parallel()

	ts, srv := startSource(t, askNotebook)
	conn := dial(t, ts, srv)

	var hello server.Hello

	read(t, conn, &hello)

	id := hello.Notebook.Cells[0].ID
	answer := "two words"

	send(t, conn, server.ClientMessage{Type: server.MsgRun, Cell: id})

	for {
		var event kernel.Event

		read(t, conn, &event)

		if event.Type == kernel.EventError {
			t.Fatalf("cell error: %s", event.Error)
		}

		if event.Type == kernel.EventOutput && event.Element != nil && event.Element.Blocking() {
			send(t, conn, server.ClientMessage{Type: server.MsgAnswer, Name: event.Element.ID, Value: answer})

			break
		}
	}

	if text, _ := collectRunning(t, conn, id); !strings.Contains(text, "got "+answer) {
		t.Fatalf("output %q", text)
	}
}

func dial(t *testing.T, ts *httptest.Server, srv *server.Server) *websocket.Conn {
	t.Helper()

	header := http.Header{"Cookie": {server.CookieName + "=" + srv.Token()}}

	conn, resp, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(ts.URL, "http")+"/ws", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = conn.CloseNow() })

	if resp.Body != nil {
		_ = resp.Body.Close()
	}

	return conn
}

func goBuild(t *testing.T, name string, args ...string) ([]byte, error) {
	t.Helper()

	out, err := exec.CommandContext(t.Context(), name, args...).CombinedOutput()
	if err != nil {
		return out, fmt.Errorf("%s: %w", name, err)
	}

	return out, nil
}

func get(t *testing.T, client *http.Client, url string) (*http.Response, error) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get: %w", err)
	}

	return resp, nil
}

func read(t *testing.T, conn *websocket.Conn, v any) {
	t.Helper()

	_, data, err := conn.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
}

func send(t *testing.T, conn *websocket.Conn, msg server.ClientMessage) {
	t.Helper()

	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}

	if err := conn.Write(t.Context(), websocket.MessageText, data); err != nil {
		t.Fatal(err)
	}
}

// collect reads events until the cell finishes and returns its text and
// the last UI element.
func collect(t *testing.T, conn *websocket.Conn, id string) (string, *uiproto.Element) {
	t.Helper()

	return collectFrom(t, conn, id, false)
}

// collectRunning is collect for a cell that already runs.
func collectRunning(t *testing.T, conn *websocket.Conn, id string) (string, *uiproto.Element) {
	t.Helper()

	return collectFrom(t, conn, id, true)
}

func collectFrom(t *testing.T, conn *websocket.Conn, id string, running bool) (string, *uiproto.Element) {
	t.Helper()

	var (
		text    strings.Builder
		element *uiproto.Element
	)

	for {
		var event kernel.Event

		read(t, conn, &event)

		if event.Cell != id {
			continue
		}

		switch event.Type {
		case kernel.EventClear:
			text.Reset()

			element = nil
		case kernel.EventOutput:
			text.Write(event.Data)

			if event.Element != nil {
				element = event.Element
			}
		case kernel.EventError:
			t.Fatalf("cell error: %s", event.Error)
		case kernel.EventStatus:
			if event.Status == kernel.StatusRunning {
				running = true
			}

			if running && (event.Status == kernel.StatusDone || event.Status == kernel.StatusFailed) {
				return text.String(), element
			}
		default:
		}
	}
}
