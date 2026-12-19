package server_test

import (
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
		start := day(t, "start")
		later := start.Add(time.Duration(rapid.Int64Range(0, int64(23*time.Hour)).Draw(t, "offset")))
		next := start.AddDate(0, 0, rapid.IntRange(1, 1000).Draw(t, "days"))

		if server.TokenFor(path, start) != server.TokenFor(path, later) {
			t.Fatal("token changed within a day")
		}

		if server.TokenFor(path, start) == server.TokenFor(path, next) {
			t.Fatal("token is the same on another day")
		}

		if path != other && server.TokenFor(path, start) == server.TokenFor(other, start) {
			t.Fatal("two notebooks share a token")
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
