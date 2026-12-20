package server_test

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/server"
)

func day(t *rapid.T, label string) time.Time {
	return time.Date(rapid.IntRange(2000, 2100).Draw(t, label+"-year"), time.Month(rapid.IntRange(1, 12).Draw(t, label+"-month")),
		rapid.IntRange(1, 28).Draw(t, label+"-day"), 0, 0, 0, 0, time.UTC)
}

// TestTokenStableThroughDay checks that a notebook keeps its token through a
// day and gets another token on another day or at another path.
func TestTokenStableThroughDay(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		path := "/" + rapid.StringN(1, 40, -1).Draw(t, "path")
		other := "/" + rapid.StringN(1, 40, -1).Draw(t, "other")
		secret := rapid.SliceOfN(rapid.Byte(), 32, 32).Draw(t, "secret")
		foreign := rapid.SliceOfN(rapid.Byte(), 32, 32).Draw(t, "foreign")
		start := day(t, "start")
		later := start.Add(time.Duration(rapid.Int64Range(0, int64(23*time.Hour)).Draw(t, "offset")))
		next := start.AddDate(0, 0, rapid.IntRange(1, 1000).Draw(t, "days"))

		if server.TokenFor(secret, path, start) != server.TokenFor(secret, path, later) {
			t.Fatal("token changed within a day")
		}

		if server.TokenFor(secret, path, start) == server.TokenFor(secret, path, next) {
			t.Fatal("token is the same on another day")
		}

		if path != other && server.TokenFor(secret, path, start) == server.TokenFor(secret, other, start) {
			t.Fatal("two notebooks share a token")
		}

		if !bytes.Equal(secret, foreign) && server.TokenFor(secret, path, start) == server.TokenFor(foreign, path, start) {
			t.Fatal("the token does not depend on the secret")
		}
	})
}

// TestPortInRange checks that every path gets a port in the preferred range.
func TestPortInRange(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		port := server.PortFor(rapid.String().Draw(t, "path"))
		if port < server.PortBase || port >= server.PortBase+server.PortRange {
			t.Fatalf("port %d out of range", port)
		}
	})
}

// TestSecretSharedAndPrivate checks that processes that start together get
// one key, and that a key that other users can read is replaced.
func TestSecretSharedAndPrivate(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "sherry")
	keys := make([][]byte, 16)

	var group sync.WaitGroup

	for i := range keys {
		group.Go(func() {
			key, err := server.Secret(dir)
			if err != nil {
				t.Error(err)
			}

			keys[i] = key
		})
	}

	group.Wait()

	for _, key := range keys {
		if len(key) == 0 || !bytes.Equal(key, keys[0]) {
			t.Fatal("processes got different keys")
		}
	}

	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("files %v, err %v", files, err)
	}

	path := filepath.Join(dir, files[0].Name())
	//nolint:gosec // The test opens the key to other users on purpose.
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	replaced, err := server.Secret(dir)
	if err != nil || bytes.Equal(replaced, keys[0]) {
		t.Fatalf("readable key stays in use, err %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("mode %v", info.Mode())
	}
}

// TestForeignHostRejected checks that a loopback connection with a valid
// token works only under an IP address or localhost.
func TestForeignHostRejected(t *testing.T) {
	t.Parallel()

	srv, err := server.New(server.Config{Hub: server.NewHub()})
	if err != nil {
		t.Fatal(err)
	}

	rapid.Check(t, func(rt *rapid.T) {
		foreign := rapid.Bool().Draw(rt, "foreign")
		loopback := rapid.Bool().Draw(rt, "loopback")
		host := rapid.SampledFrom([]string{"localhost", "LOCALHOST", "127.0.0.1", "[::1]"}).Draw(rt, "host")

		if foreign {
			host = rapid.StringMatching(`(127\.0\.0\.1|localhost|[a-z]{1,8})\.[a-z]{2,6}`).Draw(rt, "name")
		}

		local := &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1)}
		if loopback {
			local.IP = net.IPv4(127, 0, 0, 1)
		}

		ctx := context.WithValue(t.Context(), http.LocalAddrContextKey, net.Addr(local))
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
		req.Host = host + rapid.SampledFrom([]string{"", ":20000"}).Draw(rt, "port")
		//nolint:gosec // A request cookie has no attributes.
		req.AddCookie(&http.Cookie{Name: server.CookieName(req.Host), Value: srv.Token()})

		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)

		if rejected := rec.Code == http.StatusForbidden; rejected != (foreign && loopback) {
			rt.Fatalf("host %q, loopback %v: status %d", req.Host, loopback, rec.Code)
		}
	})
}
