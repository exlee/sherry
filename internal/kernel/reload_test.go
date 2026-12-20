package kernel_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/kernel"
	"github.com/exlee/sherry/internal/notebook"
)

// genNotebook draws a notebook from a small set of cells, so that sources
// repeat, move and vanish between draws.
func genNotebook(t *rapid.T, label string) string {
	cells := rapid.SliceOfN(rapid.SampledFrom([]string{"a", "b", "c", "d"}), 0, 6).Draw(t, label)

	var b strings.Builder
	for _, name := range cells {
		b.WriteString("# %% cell: " + name + "\necho " + name + "\n")
	}

	return b.String()
}

func writeFile(tb testing.TB, path, src string) {
	tb.Helper()

	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		tb.Fatal(err)
	}
}

func sources(snap kernel.Snapshot) []notebook.Cell {
	out := make([]notebook.Cell, 0, len(snap.Cells))
	for _, c := range snap.Cells {
		out = append(out, notebook.Cell{Marker: c.Marker, Body: c.Body})
	}

	return out
}

func TestReloadAppliesFileAndKeepsIDsOfUnchangedCells(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	rapid.Check(t, func(rt *rapid.T) {
		path := filepath.Join(dir, "nb.sh")
		before, after := genNotebook(rt, "before"), genNotebook(rt, "after")
		writeFile(t, path, before)

		k := kernel.New(kernel.Config{Path: path}, before)
		defer k.Close()

		old := map[notebook.Cell][]string{}

		for _, c := range k.Snapshot().Cells {
			src := notebook.Cell{Marker: c.Marker, Body: c.Body}
			old[src] = append(old[src], c.ID)
		}

		writeFile(t, path, after)

		if err := k.Reload(); err != nil {
			rt.Fatal(err)
		}

		snap := k.Snapshot()

		got, want := sources(snap), notebook.Load(after)
		if len(got) != len(want) {
			rt.Fatalf("cells: got %d, want %d", len(got), len(want))
		}

		for i := range want {
			if got[i].Marker != want[i].Marker || got[i].Body != want[i].Body {
				rt.Fatalf("cell %d: got %+v, want %+v", i, got[i], want[i])
			}
		}

		for _, c := range snap.Cells {
			src := notebook.Cell{Marker: c.Marker, Body: c.Body}
			if ids := old[src]; len(ids) > 0 {
				if c.ID != ids[0] {
					rt.Fatalf("cell %q: got ID %s, want kept ID %s", c.Body, c.ID, ids[0])
				}

				old[src] = ids[1:]
			}
		}
	})
}

func TestReloadIgnoresOwnSave(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "nb.sh")
	src := "# %% cell: a\necho a\n"
	writeFile(t, path, src)

	events := 0

	k := kernel.New(kernel.Config{Path: path, Emit: func(e kernel.Event) {
		if e.Type == kernel.EventNotebook {
			events++
		}
	}}, src)
	defer k.Close()

	cells := k.Snapshot().Cells
	if err := k.Save("tab", 0, []kernel.CellInput{{ID: cells[0].ID, Marker: cells[0].Marker, Body: changedBody}}); err != nil {
		t.Fatal(err)
	}

	saved := events

	if err := k.Reload(); err != nil {
		t.Fatal(err)
	}

	if events != saved {
		t.Fatalf("reload after own save emitted %d notebook events", events-saved)
	}
}

func TestWatchReloadsOnFileChange(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "nb.sh")
	src := "# %% cell: a\necho a\n"
	writeFile(t, path, src)

	views := make(chan kernel.Snapshot, 1)

	k := kernel.New(kernel.Config{Path: path, Emit: func(e kernel.Event) {
		if e.Type == kernel.EventNotebook {
			views <- *e.Notebook
		}
	}}, src)
	defer k.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	ticks := make(chan time.Time)

	go k.Watch(ctx, time.Second, func(time.Duration) <-chan time.Time { return ticks })

	// The first tick is taken after Watch read the start stamp.
	ticks <- time.Time{}

	changed := src + "# %% cell: b\necho b\n"
	writeFile(t, path, changed)

	ticks <- time.Time{}

	snap := <-views

	got, want := sources(snap), notebook.Load(changed)
	if len(got) != len(want) {
		t.Fatalf("cells: got %d, want %d", len(got), len(want))
	}
}
