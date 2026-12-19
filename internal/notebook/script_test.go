package notebook_test

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/notebook"
	"github.com/exlee/sherry/internal/shellast"
)

// shebang is the first line of a script.
const shebang = "#!/usr/bin/env bash\n"

func bodyGen() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		lines := rapid.SliceOfN(rapid.SampledFrom([]string{
			"echo hi", "# comment", "", "x=1", "  }", "cat <<EOF\n}\nEOF", "f() {\n  echo f\n}", "# @text NAME default=a",
			"echo \"${CELL[fetch]}\"",
		}), 0, 5).Draw(t, "lines")

		return strings.Join(lines, "\n") + rapid.SampledFrom([]string{"", "\n", "\n\n"}).Draw(t, "end")
	})
}

func markerGen() *rapid.Generator[string] {
	return rapid.SampledFrom([]string{
		"# %% cell: fetch\n", "### fetch:\n", "# %% pty: shell\n", "### setup:\n", "### 'my cell!':\n",
		"### deploy: tags=devops if=[[ $ROLE == devops ]]\n", "# %%\n", "### cell: bad kind=\n", "### cell setup:\n",
		"### show: tags=a,b if=[[ -n $x ]] || true\n",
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
// wrote, in any order, with canonical bodies and markers of the same header,
// and that saving again is stable.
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

		left := slices.Clone(loaded)

		for _, cell := range cells {
			index := slices.IndexFunc(left, func(got notebook.Cell) bool {
				return sameMarker(got.Marker, cell.Marker) && notebook.Canonical(got.Body) == notebook.Canonical(cell.Body)
			})
			if index < 0 {
				t.Fatalf("cell %q does not load back from:\n%s\nloaded %q", cell, src, loaded)
			}

			left = slices.Delete(left, index, index+1)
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

// TestSaveSetsOnlyDeclaredDefaults checks that the saved script assigns a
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

		saved, err := notebook.Save([]notebook.Cell{{Marker: notebook.MarkerPrefix + " c:\n", Body: line + "\necho \"$" + name + "\"\n"}})
		if err != nil {
			t.Fatal(err)
		}

		if assigns := strings.Contains(saved, name+"="); assigns != withDefault {
			t.Fatalf("default %v, script assigns %v:\n%s", withDefault, assigns, saved)
		}
	})
}

// TestCellEndListsIO checks that every saved cell is followed by an end
// line whose inputs are the required reads of the body, and whose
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

// TestSaveOrdersByInputs checks that the saved script puts every cell after
// the cell that sets its inputs, whatever the editor order, and that Load
// drops the sherry block.
func TestSaveOrdersByInputs(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		count := rapid.IntRange(1, 6).Draw(t, "count")
		editor := rapid.Permutation(rapid.Just(seq(count)).Example()).Draw(t, "editor")
		cells := make([]notebook.Cell, 0, count)

		for _, rank := range editor {
			var body strings.Builder

			body.WriteString("V" + strconv.Itoa(rank) + "=1\n")

			for _, read := range rapid.SliceOfNDistinct(rapid.IntRange(0, count-1), 0, 3, rapid.ID).Draw(t, "reads") {
				if read < rank {
					body.WriteString("echo \"$V" + strconv.Itoa(read) + "\"\n")
				}
			}

			if rapid.Bool().Draw(t, "quote") && rank > 0 {
				body.WriteString("echo \"${CELL[c0]}\"\n")
			}

			cells = append(cells, notebook.Cell{Marker: notebook.MarkerPrefix + " c" + strconv.Itoa(rank) + ":\n", Body: body.String()})
		}

		src, err := notebook.Save(cells)
		if err != nil {
			t.Fatal(err)
		}

		set := map[string]bool{}

		for _, cell := range notebook.Load(src) {
			if notebook.IsGenerated(cell.Marker) {
				t.Fatalf("Load kept %q", cell.Marker)
			}

			analysis := shellast.Analyze(cell.Body)
			for _, input := range notebook.Inputs(analysis) {
				if !set[input] {
					t.Fatalf("cell %q reads %s before a cell sets it\n%s", cell.Marker, input, src)
				}
			}

			for _, output := range notebook.Outputs(analysis) {
				set[output] = true
			}
		}
	})
}

func seq(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}

	return out
}
