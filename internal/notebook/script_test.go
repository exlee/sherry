package notebook_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"axk.sh/sherry/internal/notebook"
	"axk.sh/sherry/internal/shellast"
)

// shebang is the first line of a script.
const shebang = "#!/usr/bin/env bash\n"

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

// sameMarker reports whether two markers parse to the same header, or are
// the same text when they do not parse.
func sameMarker(a, b string) bool {
	ha, errA := notebook.ParseMarker(a)
	hb, errB := notebook.ParseMarker(b)

	if errA != nil || errB != nil || a == "" || b == "" {
		return a == b
	}

	return ha.Kind == hb.Kind && ha.Name == hb.Name && ha.Cond == hb.Cond && maps.Equal(ha.Attrs, hb.Attrs)
}

// TestSaveLoadRoundTrip checks that Load gives back the cells that Save
// wrote, with canonical bodies and markers of the same header, and that saving again is stable.
func TestSaveLoadRoundTrip(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		var cells []notebook.Cell

		if preamble := rapid.SampledFrom([]string{"", shebang, "#!/bin/bash\nset -u\n"}).Draw(t, "preamble"); preamble != "" {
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
			if !sameMarker(loaded[i].Marker, cell.Marker) || notebook.Canonical(loaded[i].Body) != notebook.Canonical(cell.Body) {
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

// TestCellEndListsIO checks that every saved cell function is followed by a
// cellend marker whose inputs are the required reads of the body, and whose
// outputs are the outputs of the last run when one is given.
func TestCellEndListsIO(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		body := bodyGen().Draw(t, "body") + rapid.SampledFrom([]string{"", "echo \"$IN\"\n", "OUT=$IN\n"}).Draw(t, "io")
		runs := map[int][]string{}

		ran := rapid.Bool().Draw(t, "ran")
		if ran {
			runs[0] = rapid.SliceOfNDistinct(rapid.StringMatching(`[A-Z]{1,4}`), 0, 3, rapid.ID).Draw(t, "outputs")
		}

		src, err := notebook.SaveOutputs([]notebook.Cell{{Marker: "# %% cell x:\n", Body: body}}, runs)
		if err != nil {
			t.Fatal(err)
		}

		var ends []notebook.End

		for _, cell := range notebook.Parse(src) {
			if end, ok := notebook.ParseEnd(cell.Marker); ok {
				ends = append(ends, end)
			}
		}

		if len(ends) != 1 {
			t.Fatalf("%d cellend markers, want 1\n%s", len(ends), src)
		}

		analysis := shellast.Analyze(notebook.Canonical(body))

		wantOut := notebook.Outputs(analysis)
		if ran {
			wantOut = runs[0]
		}

		if !slices.Equal(ends[0].Inputs, notebook.Inputs(analysis)) || !slices.Equal(ends[0].Outputs, wantOut) {
			t.Fatalf("cellend %+v, want inputs %q outputs %q\n%s", ends[0], notebook.Inputs(analysis), wantOut, src)
		}
	})
}

// TestSherryCodeIsFencedOff checks that the saved script keeps the sherry
// helpers in the runners block at the end, that the only other sherry code
// is the start block, and that Load drops both blocks.
func TestSherryCodeIsFencedOff(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		var cells []notebook.Cell

		if rapid.Bool().Draw(t, "shebang") {
			cells = append(cells, notebook.Cell{Body: shebang})
		}

		for range rapid.IntRange(0, 4).Draw(t, "count") {
			cells = append(cells, notebook.Cell{Marker: markerGen().Draw(t, "marker"), Body: bodyGen().Draw(t, "body")})
		}

		src, err := notebook.Save(cells)
		if err != nil {
			t.Fatal(err)
		}

		raw := notebook.Parse(src)
		if last := raw[len(raw)-1]; !notebook.IsRunners(last.Marker) {
			t.Fatalf("last block %q, want the runners block\n%s", last.Marker, src)
		}

		starts := 0

		for _, cell := range raw[:len(raw)-1] {
			if notebook.IsStart(cell.Marker) {
				starts++

				continue
			}

			if strings.Contains(cell.Body, notebook.HelperPrefix) {
				t.Fatalf("block %q holds sherry helpers\n%s", cell.Marker, src)
			}
		}

		if starts != 1 {
			t.Fatalf("%d start blocks, want 1\n%s", starts, src)
		}

		for _, cell := range notebook.Load(src) {
			if notebook.IsStart(cell.Marker) || notebook.IsRunners(cell.Marker) {
				t.Fatalf("Load kept %q", cell.Marker)
			}
		}
	})
}
