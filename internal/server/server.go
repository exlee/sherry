// Package server serves the notebook editor to the browser.
//
// The page and its assets are embedded. One WebSocket per tab carries kernel
// events to the browser and editor actions back. Access needs the random
// token from the URL that `sherry edit` prints; the token is kept in a cookie.
package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/exlee/sherry/internal/i18n"
	"github.com/exlee/sherry/internal/kernel"
	"github.com/exlee/sherry/internal/runner"
	"github.com/exlee/sherry/internal/theme"
)

//go:embed dist
var dist embed.FS

// PortBase and PortRange bound the port that PortFor picks.
const (
	PortBase  = 20000
	PortRange = 10000
)

// tokenBytes is the size of an access token.
const tokenBytes = 16

// cookiePrefix starts the name of the cookie that holds the access token.
const cookiePrefix = "sherry_token"

// TokenParam is the query parameter that carries the token on first visit.
const TokenParam = "token"

// ClientBuffer is the number of messages queued per browser tab. A tab that
// falls further behind is disconnected; it reconnects and gets a snapshot.
const ClientBuffer = 4096

// WriteTimeout bounds one WebSocket write.
const WriteTimeout = 10 * time.Second

// MaxMessage is the largest message a browser may send.
const MaxMessage = 16 << 20

// Message types sent by the browser.
const (
	MsgSave   = "save"
	MsgRun    = "run"
	MsgRunAll = "runAll"
	MsgTags   = "tags"
	MsgStop   = "stop"
	MsgWidget = "widget"
	MsgInput  = "input"
	MsgResize = "resize"
)

// MsgHello is the first message to a new tab.
const MsgHello = "hello"

// ErrUnknownMessage is returned for a message type the server does not know.
var ErrUnknownMessage = errors.New(i18n.T(i18n.UnknownMessage))

// ErrReadOnly is returned for a save in play mode.
var ErrReadOnly = errors.New(i18n.T(i18n.ReadOnly))

// ClientMessage is one action from the browser.
type ClientMessage struct {
	Type  string             `json:"type"`
	Cell  string             `json:"cell,omitempty"`
	Cells []kernel.CellInput `json:"cells,omitempty"`
	Name  string             `json:"name,omitempty"`
	Value string             `json:"value,omitempty"`
	Data  []byte             `json:"data,omitempty"`
	Size  runner.Size        `json:"size"`
	// Client names the connection that saves, and Base is the last notebook
	// revision that it has seen.
	Client string `json:"client,omitempty"`
	Base   int    `json:"base,omitempty"`
	// Tags are the tags selected in the tab that sent runAll or tags.
	Tags []string `json:"tags,omitempty"`
}

// Hello is the first message to a new tab.
type Hello struct {
	Type     string          `json:"type"`
	Notebook kernel.Snapshot `json:"notebook"`
	Themes   []theme.Theme   `json:"themes"`
	Theme    string          `json:"theme"`
	// Play locks the page in play mode: the code is hidden and saves fail.
	Play bool `json:"play"`
}

// Kernel is the part of the kernel that the server uses.
type Kernel interface {
	SnapshotAnd(fn func()) kernel.Snapshot
	Save(client string, base int, cells []kernel.CellInput) error
	Run(id string, size runner.Size) error
	RunAll(tags []string)
	SetTags(tags []string)
	Stop(id string) error
	SetWidget(name, value string) error
	Input(id string, data []byte) error
	Resize(id string, size runner.Size) error
}

// Hub fans kernel events out to every connected tab.
type Hub struct {
	mu      sync.Mutex
	clients map[*client]bool
	emptied chan struct{}
	joined  chan struct{}
}

type client struct {
	send chan []byte
	gone chan struct{}
	once sync.Once
}

func (c *client) drop() { c.once.Do(func() { close(c.gone) }) }

// NewHub returns an empty hub.
func NewHub() *Hub {
	return &Hub{clients: map[*client]bool{}, emptied: make(chan struct{}, 1), joined: make(chan struct{}, 1)}
}

// Emit sends an event to every tab. It never blocks.
func (h *Hub) Emit(event kernel.Event) {
	data, err := json.Marshal(event)
	if err != nil {
		slog.Error("encode event", "error", err)

		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	for c := range h.clients {
		select {
		case c.send <- data:
		default:
			c.drop()
		}
	}
}

// StopWhenAbandoned calls stop when the last tab leaves and no tab comes
// back within grace. A hub that never had a tab never stops. after is the
// clock, normally time.After.
func (h *Hub) StopWhenAbandoned(
	ctx context.Context, grace time.Duration, after func(time.Duration) <-chan time.Time, stop func(),
) {
	left := false

	for {
		if !left {
			select {
			case <-ctx.Done():
				return
			case <-h.emptied:
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-after(grace):
		}

		var abandoned bool

		abandoned, left = h.settle()
		if abandoned {
			stop()

			return
		}
	}
}

// AwaitTab reports whether a tab joined, or joins within wait. after is the
// clock, normally time.After.
func (h *Hub) AwaitTab(ctx context.Context, wait time.Duration, after func(time.Duration) <-chan time.Time) bool {
	select {
	case <-h.joined:
		return true
	case <-after(wait):
		return false
	case <-ctx.Done():
		return false
	}
}

func (h *Hub) add(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.clients[c] = true

	select {
	case h.joined <- struct{}{}:
	default:
	}
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	delete(h.clients, c)

	if len(h.clients) == 0 {
		select {
		case h.emptied <- struct{}{}:
		default:
		}
	}
}

// settle reports whether the hub has no tabs and no tab left since the last
// check. The second result is true when the last tab left again, which restarts the grace.
func (h *Hub) settle() (bool, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	select {
	case <-h.emptied:
		return false, len(h.clients) == 0
	default:
		return len(h.clients) == 0, false
	}
}

// Server is the HTTP handler of the editor.
type Server struct {
	kernel Kernel
	hub    *Hub
	themes []theme.Theme
	theme  string
	token  string
	play   bool
	assets http.Handler
}

// Config configures a server.
type Config struct {
	Kernel Kernel
	Hub    *Hub
	Themes []theme.Theme
	Theme  string
	// Token is the access token; a random one is made when empty.
	Token string
	// Play serves the notebook read-only, without the code.
	Play bool
}

// TokenFor returns the access token of the notebook at the absolute path abs
// on the date of day. The token stays the same for one notebook through one
// day, so an open tab can reconnect to a restarted sherry. Only a holder of
// secret can compute it.
func TokenFor(secret []byte, abs string, day time.Time) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(abs + "\x00" + day.Format(time.DateOnly)))

	return hex.EncodeToString(mac.Sum(nil)[:tokenBytes])
}

// PortFor returns the port that sherry tries first for the notebook at the
// absolute path abs, so that a restarted sherry has the same URL.
func PortFor(abs string) int {
	sum := sha256.Sum256([]byte(abs))

	return PortBase + int(binary.BigEndian.Uint16(sum[:]))%PortRange
}

// New returns the editor handler.
func New(cfg Config) (*Server, error) {
	token := cfg.Token
	if token == "" {
		raw := make([]byte, tokenBytes)
		if _, err := rand.Read(raw); err != nil {
			return nil, fmt.Errorf("token: %w", err)
		}

		token = hex.EncodeToString(raw)
	}

	assets, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil, fmt.Errorf("assets: %w", err)
	}

	return &Server{
		kernel: cfg.Kernel,
		hub:    cfg.Hub,
		themes: cfg.Themes,
		theme:  cfg.Theme,
		token:  token,
		play:   cfg.Play,
		assets: http.FileServerFS(assets),
	}, nil
}

// CookieName returns the name of the token cookie for the Host header host.
// A browser sends the cookies of one host to all of its ports, so the name
// has the port: each open notebook keeps its own cookie.
func CookieName(host string) string {
	if _, port, err := net.SplitHostPort(host); err == nil {
		return cookiePrefix + "_" + port
	}

	return cookiePrefix
}

// Token returns the access token.
func (s *Server) Token() string { return s.token }

// ServeHTTP routes editor requests.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !localHost(r) || !s.authorized(r) {
		http.Error(w, i18n.T(i18n.Forbidden), http.StatusForbidden)

		return
	}

	if r.URL.Query().Has(TokenParam) {
		// The editor runs on plain HTTP on localhost, so the cookie cannot be Secure.
		//nolint:gosec // See above.
		http.SetCookie(w, &http.Cookie{
			Name: CookieName(r.Host), Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		})
		http.Redirect(w, r, "/", http.StatusSeeOther)

		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")

	if r.URL.Path == "/ws" {
		s.serveWS(w, r)

		return
	}

	s.assets.ServeHTTP(w, r)
}

// Dispatch applies one browser action to the kernel.
func (s *Server) Dispatch(msg ClientMessage) error {
	var err error

	switch msg.Type {
	case MsgSave:
		if s.play {
			err = ErrReadOnly

			break
		}

		err = s.kernel.Save(msg.Client, msg.Base, msg.Cells)
		// The tab gets the newer notebook as an event, merges it and saves again.
		if errors.Is(err, kernel.ErrStale) {
			err = nil
		}
	case MsgRun:
		err = s.kernel.Run(msg.Cell, msg.Size)
	case MsgRunAll:
		s.kernel.RunAll(msg.Tags)
	case MsgTags:
		s.kernel.SetTags(msg.Tags)
	case MsgStop:
		err = s.kernel.Stop(msg.Cell)
	case MsgWidget:
		err = s.kernel.SetWidget(msg.Name, msg.Value)
	case MsgInput:
		err = s.kernel.Input(msg.Cell, msg.Data)
	case MsgResize:
		err = s.kernel.Resize(msg.Cell, msg.Size)
	default:
		err = fmt.Errorf("%q: %w", msg.Type, ErrUnknownMessage)
	}

	if err != nil {
		return fmt.Errorf("%s: %w", msg.Type, err)
	}

	return nil
}

// localHost reports whether the Host header of a loopback connection is an
// IP address or localhost. Any other name is a site whose DNS record points
// at this machine (DNS rebinding).
func localHost(r *http.Request) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || !local.IP.IsLoopback() {
		return true
	}

	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}

	return strings.EqualFold(host, "localhost") || net.ParseIP(strings.Trim(host, "[]")) != nil
}

func (s *Server) authorized(r *http.Request) bool {
	matches := func(value string) bool {
		return subtle.ConstantTimeCompare([]byte(value), []byte(s.token)) == 1
	}

	if cookie, err := r.Cookie(CookieName(r.Host)); err == nil && matches(cookie.Value) {
		return true
	}

	return matches(r.URL.Query().Get(TokenParam))
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}

	conn.SetReadLimit(MaxMessage)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	c := &client{send: make(chan []byte, ClientBuffer), gone: make(chan struct{})}

	// Register while the kernel is locked for the snapshot: the tab gets
	// every event after the snapshot and none before it.
	snap := s.kernel.SnapshotAnd(func() { s.hub.add(c) })
	defer s.hub.remove(c)

	hello, err := json.Marshal(Hello{Type: MsgHello, Notebook: snap, Themes: s.themes, Theme: s.theme, Play: s.play})
	if err != nil {
		_ = conn.Close(websocket.StatusInternalError, "encode hello")

		return
	}

	go s.writeLoop(ctx, cancel, conn, c, hello)

	s.readLoop(ctx, conn, c)
	_ = conn.CloseNow()
}

func (s *Server) writeLoop(
	ctx context.Context, cancel context.CancelFunc, conn *websocket.Conn, c *client, hello []byte,
) {
	defer cancel()

	write := func(data []byte) bool {
		wctx, wcancel := context.WithTimeout(ctx, WriteTimeout)
		defer wcancel()

		return conn.Write(wctx, websocket.MessageText, data) == nil
	}

	if !write(hello) {
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-c.gone:
			_ = conn.Close(websocket.StatusTryAgainLater, "client too slow")

			return
		case data := <-c.send:
			if !write(data) {
				return
			}
		}
	}
}

func (s *Server) readLoop(ctx context.Context, conn *websocket.Conn, c *client) {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}

		var msg ClientMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			s.reply(c, kernel.Event{Type: kernel.EventError, Error: i18n.T(i18n.BadMessage, err)})

			continue
		}

		if err := s.Dispatch(msg); err != nil {
			s.reply(c, kernel.Event{Type: kernel.EventError, Cell: msg.Cell, Error: err.Error()})
		}
	}
}

func (s *Server) reply(c *client, event kernel.Event) {
	data, err := json.Marshal(event)
	if err != nil {
		return
	}

	select {
	case c.send <- data:
	default:
		c.drop()
	}
}
