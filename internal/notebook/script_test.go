package notebook_test

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"axk.sh/sherry/internal/notebook"
)

func bodyGen() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		lines := rapid.SliceOfN(rapid.SampledFrom([]string{
			"echo hi", "# comment", "", "x=1", "  }", "cat <<EOF\n}\nEOF", "f() {\n  echo f\n}", "# @text NAME default=a",
		}), 0, 5).Draw(t, "lines")

		return strings.Join(lines, "\n") + rapid.SampledFrom([]string{"", "\n", "\n\n"}).Draw(t, "end")
	})
}

func markerGen() *rapid.Generator[string] {
	return rapid.SampledFrom([]string{
		"# %% cell: fetch\n", "# %% cell: fetch\n", "# %% pty: shell\n", "# %% setup:\n", "# %% cell: my cell!\n",
		"# %% cell: deploy tags=devops if [[ $ROLE == devops ]]\n", "# %%\n", "# %% cell: bad kind=\n",
	})
}

// TestSaveLoadRoundTrip checks that Load gives back the cells that Save
// wrote, with canonical bodies, and that saving again is stable.
func TestSaveLoadRoundTrip(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		var cells []notebook.Cell

		if preamble := rapid.SampledFrom([]string{"", "#!/usr/bin/env bash\n", "#!/bin/bash\nset -u\n"}).Draw(t, "preamble"); preamble != "" {
			cells = append(cells, notebook.Cell{Body: preamble})
		}

		for range rapid.IntRange(0, 6).Draw(t, "count") {
			cells = append(cells, notebook.Cell{Marker: markerGen().Draw(t, "marker"), Body: bodyGen().Draw(t, "body")})
		}

		src, err := notebook.Save(cells)
		if err != nil {
			t.Fatal(err)
		}

		loaded := notebook.Load(src)
		if len(loaded) != len(cells) {
			t.Fatalf("%q loads %d cells, want %d", src, len(loaded), len(cells))
		}

		for i, cell := range cells {
			if loaded[i].Marker != cell.Marker || notebook.Canonical(loaded[i].Body) != notebook.Canonical(cell.Body) {
				t.Fatalf("cell %d loads as %q, want %q\nsource:\n%s", i, loaded[i], cell, src)
			}
		}

		again, err := notebook.Save(loaded)
		if err != nil || again != src {
			t.Fatalf("second save differs (%v):\n%s\n---\n%s", err, src, again)
		}
	})
}

// TestLoadKeepsUnwrappedFiles checks that a file from before the function
// format loads unchanged.
func TestLoadKeepsUnwrappedFiles(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		cells := []notebook.Cell{{Marker: markerGen().Draw(t, "marker"), Body: bodyGen().Draw(t, "body")}}
		if strings.HasPrefix(cells[0].Body, notebook.FuncPrefix) {
			t.Skip("looks wrapped")
		}

		src := notebook.Format(cells)
		if got := notebook.Format(notebook.Load(src)); got != src {
			t.Fatalf("load changed %q to %q", src, got)
		}
	})
}

// TestSaveSetsOnlyDeclaredDefaults checks that the main block assigns a
// widget only when the widget declares a default; the others stay unset.
func TestSaveSetsOnlyDeclaredDefaults(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := rapid.StringMatching(`W[A-Z]{0,6}`).Draw(t, "name")
		line := "# @text " + name
		withDefault := rapid.Bool().Draw(t, "default")

		if withDefault {
			line += " " + notebook.AttrDefault + "=" + rapid.StringMatching(`[a-z]{1,5}`).Draw(t, "value")
		}

		saved, err := notebook.Save([]notebook.Cell{{Marker: notebook.MarkerPrefix + " cell: c\n", Body: line + "\necho \"$" + name + "\"\n"}})
		if err != nil {
			t.Fatal(err)
		}

		_, main, _ := strings.Cut(saved, notebook.MainMarker)
		if assigns := strings.Contains(main, name+"="); assigns != withDefault {
			t.Fatalf("default %v, main block assigns %v:\n%s", withDefault, assigns, main)
		}
	})
}
