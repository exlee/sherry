//go:build integration

package notebook_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/notebook"
	"github.com/exlee/sherry/internal/words"
)

// setupMarker opens a setup cell.
const setupMarker = notebook.MarkerPrefix + " setup:\n"

// TestSavedScriptRuns checks that the saved file runs as a plain bash
// script: the widget default applies when the environment has no value,
// conditions pick the cells, and variables flow from cell to cell.
func TestSavedScriptRuns(t *testing.T) {
	t.Parallel()

	const devops = "devops"

	cells := []notebook.Cell{
		{Body: shebang},
		{Marker: setupMarker, Body: "set -u\n"},
		{Marker: "# %% cell: who\n", Body: "# @option ROLE options=" + devops + ",vendor default=" + devops + "\nSTEP=who\n"},
		{Marker: "# %% cell: ops if [[ $ROLE == " + devops + " ]]\n", Body: "STEP=\"$STEP,ops\"\n"},
		{Marker: "# %% cell: vendor if [[ $ROLE == vendor ]]\n", Body: "STEP=\"$STEP,vendor\"\n"},
		{Marker: "# %% cell: report\n", Body: "echo \"$STEP\"\n"},
	}

	src, err := notebook.Save(cells)
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "nb.sh")
	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}

	rapid.Check(t, func(rt *rapid.T) {
		role := rapid.SampledFrom([]string{"", devops, "vendor", "other"}).Draw(rt, "role")

		cmd := exec.CommandContext(t.Context(), "bash", path)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")}

		if role != "" {
			cmd.Env = append(cmd.Env, "ROLE="+role)
		}

		out, err := cmd.CombinedOutput()
		if err != nil {
			rt.Fatalf("bash: %v\n%s", err, out)
		}

		want := "who"

		switch role {
		case "", devops:
			want += ",ops"
		case "vendor":
			want += ",vendor"
		}

		if got := strings.TrimSpace(string(out)); got != want {
			rt.Fatalf("ROLE=%q printed %q, want %q", role, got, want)
		}
	})
}

// TestSavedScriptExpandsDefaults checks that a default with an expansion
// reads the variable that an earlier cell sets, and that the environment
// still wins.
func TestSavedScriptExpandsDefaults(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		first := rapid.StringMatching(`[a-z]{1,5}`).Draw(rt, "first")
		env := rapid.SampledFrom([]string{"", "fromenv"}).Draw(rt, "env")

		cells := []notebook.Cell{
			{Marker: "# %% cell: list\n", Body: "OPTS=" + first + ",other\n"},
			{Marker: "# %% cell: pick\n", Body: "# @option PICK " + notebook.AttrOptions + `="$OPTS" ` + notebook.AttrDefault + `="${OPTS%%,*}"` + "\necho \"$PICK\"\n"},
		}

		src, err := notebook.Save(cells)
		if err != nil {
			rt.Fatal(err)
		}

		cmd := exec.CommandContext(t.Context(), "bash", "-c", src)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")}

		want := first

		if env != "" {
			cmd.Env = append(cmd.Env, "PICK="+env)
			want = env
		}

		out, err := cmd.CombinedOutput()
		if err != nil {
			rt.Fatalf("bash: %v\n%s", err, out)
		}

		if got := strings.TrimSpace(string(out)); got != want {
			rt.Fatalf("printed %q, want %q\n%s", got, want, src)
		}
	})
}

// TestSavedScriptCellOutputs checks that the saved script gives a cell the
// stdout of an earlier cell in ${CELL[name]}, as sherry does, and that
// variables still flow out of the captured cell.
func TestSavedScriptCellOutputs(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		lines := rapid.SliceOfN(rapid.StringMatching(`[a-z ]{0,8}`), 1, 3).Draw(rt, "lines")
		name := rapid.StringMatching(`[a-z][a-z0-9_.-]{0,6}`).Draw(rt, "name")
		stdout := strings.Join(lines, "\n")

		quoted, err := words.Quote(stdout)
		if err != nil {
			rt.Fatal(err)
		}

		marker := "# %% cell: " + name + "\n"

		header, err := notebook.ParseMarker(marker)
		if err != nil {
			rt.Fatal(err)
		}

		key, err := words.Quote(header.Name)
		if err != nil {
			rt.Fatal(err)
		}

		cells := []notebook.Cell{
			{Marker: setupMarker, Body: "set -u\n"},
			{Marker: marker, Body: "SEEN=yes\nprintf '%s\\n' " + quoted + "\n"},
			{Marker: "# %% cell: last\n", Body: "printf '%s\\0' \"${CELL[" + key + "]}\" \"$SEEN\" >&2\n"},
		}

		src, err := notebook.Save(cells)
		if err != nil {
			rt.Fatal(err)
		}

		var stderr strings.Builder

		cmd := exec.CommandContext(t.Context(), "bash", "-c", src)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
		cmd.Stderr = &stderr

		out, err := cmd.Output()
		if err != nil {
			rt.Fatalf("bash: %v\n%s\n%s", err, stderr.String(), src)
		}

		if got, want := string(out), stdout+"\n"; got != want {
			rt.Fatalf("stdout %q, want %q", got, want)
		}

		trimmed := strings.TrimRight(stdout, "\n")
		want := trimmed + "\x00yes\x00"

		if got := stderr.String(); got != want {
			rt.Fatalf("CELL, SEEN = %q, want %q\n%s", got, want, src)
		}
	})
}

// TestSavedScriptDefersCells checks that a cell that reads a variable runs
// after the cell that sets it, whatever the editor order, and that the
// script reports a cell whose input no cell sets.
func TestSavedScriptDefersCells(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		value := rapid.StringMatching(`[a-z]{1,6}`).Draw(rt, "value")
		blocked := rapid.Bool().Draw(rt, "blocked")

		cells := []notebook.Cell{
			{Marker: "# %% cell reader:\n", Body: "echo \"read $X\"\n"},
			{Marker: "# %% cell writer:\n", Body: "X=" + value + "\necho wrote\n"},
			{Marker: "# %% cell quote:\n", Body: "echo \"quote ${CELL[reader]}\"\n"},
		}

		if blocked {
			cells = append(cells, notebook.Cell{Marker: "# %% cell stuck:\n", Body: "echo \"$NEVER_SET\"\n"})
		}

		src, err := notebook.Save(cells)
		if err != nil {
			rt.Fatal(err)
		}

		var stderr strings.Builder

		cmd := exec.CommandContext(t.Context(), "bash", "-c", src)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
		cmd.Stderr = &stderr

		out, err := cmd.Output()
		if err != nil {
			rt.Fatalf("bash: %v\n%s\n%s", err, stderr.String(), src)
		}

		if want := "wrote\nread " + value + "\nquote read " + value + "\n"; string(out) != want {
			rt.Fatalf("stdout %q, want %q\n%s", out, want, src)
		}

		if blocked && !strings.Contains(stderr.String(), "NEVER_SET") {
			rt.Fatalf("stderr %q does not name the missing input", stderr.String())
		}
	})
}

// TestSavedScriptFiltersTags checks that the saved script runs the cells as
// the page shows them for the tags in notebook.TagsEnv: with tags selected,
// only cells that have a selected tag run, and cells without tags always run.
func TestSavedScriptFiltersTags(t *testing.T) {
	t.Parallel()

	pool := []string{"devops", "sre", "vendor"}

	rapid.Check(t, func(rt *rapid.T) {
		tagSets := rapid.SliceOfN(rapid.SliceOfNDistinct(rapid.SampledFrom(pool), 0, len(pool), rapid.ID[string]), 1, 4).
			Draw(rt, "cells")
		selected := rapid.SliceOfNDistinct(rapid.SampledFrom(pool), 0, len(pool), rapid.ID[string]).Draw(rt, "selected")

		cells := make([]notebook.Cell, 0, len(tagSets))

		var want strings.Builder

		for index, tags := range tagSets {
			name := "c" + strconv.Itoa(index)
			marker := "# %% cell " + name + ":"

			if len(tags) > 0 {
				marker += " " + notebook.TagsAttr + "=" + strings.Join(tags, ",")
			}

			cells = append(cells, notebook.Cell{Marker: marker + "\n", Body: "echo " + name + "\n"})

			if len(selected) == 0 || len(tags) == 0 || slices.ContainsFunc(tags, func(tag string) bool {
				return slices.Contains(selected, tag)
			}) {
				want.WriteString(name + "\n")
			}
		}

		src, err := notebook.Save(cells)
		if err != nil {
			rt.Fatal(err)
		}

		cmd := exec.CommandContext(t.Context(), "bash", "-c", src)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")}

		if len(selected) > 0 {
			cmd.Env = append(cmd.Env, notebook.TagsEnv+"="+strings.Join(selected, ","))
		}

		out, err := cmd.CombinedOutput()
		if err != nil {
			rt.Fatalf("bash: %v\n%s\n%s", err, out, src)
		}

		if string(out) != want.String() {
			rt.Fatalf("selected %v printed %q, want %q\n%s", selected, out, want.String(), src)
		}
	})
}

// TestSavedScriptFailsReaderOfSkippedCell checks that a cell that reads the
// CELL output of a cell that the tags filtered out stops the script with an
// error that names both cells, and that the reader runs when the producer ran.
func TestSavedScriptFailsReaderOfSkippedCell(t *testing.T) {
	t.Parallel()

	const producer, reader = "maker", "taker"

	rapid.Check(t, func(rt *rapid.T) {
		value := rapid.StringMatching(`[a-z]{1,6}`).Draw(rt, "value")
		selected := rapid.SampledFrom([]string{"", "test", "devops", "test,devops"}).Draw(rt, "selected")

		cells := []notebook.Cell{
			{Marker: "### " + producer + ": " + notebook.TagsAttr + "=test\n", Body: "echo -n " + value + "\n"},
			{Marker: "### " + reader + ": " + notebook.TagsAttr + "=devops\n", Body: "echo \"got ${CELL[" + producer + "]}\"\n"},
		}

		src, err := notebook.Save(cells)
		if err != nil {
			rt.Fatal(err)
		}

		var stderr strings.Builder

		cmd := exec.CommandContext(t.Context(), "bash", "-c", src)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
		cmd.Stderr = &stderr

		if selected != "" {
			cmd.Env = append(cmd.Env, notebook.TagsEnv+"="+selected)
		}

		out, err := cmd.Output()

		if selected == "devops" {
			if err == nil || strings.Contains(string(out), "got") {
				rt.Fatalf("reader ran without its producer: %v %q\n%s", err, out, src)
			}

			if msg := stderr.String(); !strings.Contains(msg, producer) || !strings.Contains(msg, reader) {
				rt.Fatalf("stderr %q does not name both cells", msg)
			}

			return
		}

		if err != nil {
			rt.Fatalf("bash: %v\n%s\n%s", err, stderr.String(), src)
		}
	})
}

// TestSavedScriptStopsWithoutAssoc checks that a script that needs CELL stops
// before its first cell on a bash without associative arrays. A stub of
// declare stands in for the old bash: it rejects -A as bash 3.2 does.
func TestSavedScriptStopsWithoutAssoc(t *testing.T) {
	t.Parallel()

	src, err := notebook.Save([]notebook.Cell{
		{Body: shebang},
		{Marker: "### first:\n", Body: "echo ran\n"},
		{Marker: "### second:\n", Body: "echo \"${CELL[first]}\"\n"},
	})
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	stub := filepath.Join(dir, "stub.sh")
	path := filepath.Join(dir, "nb.sh")

	if err := os.WriteFile(stub, []byte("declare() { [[ $1 != -A ]] && builtin declare \"$@\"; }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr strings.Builder

	cmd := exec.CommandContext(t.Context(), "bash", path)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "BASH_ENV=" + stub}
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err == nil || stdout.Len() > 0 || stderr.Len() == 0 {
		t.Fatalf("err %v, stdout %q, stderr %q", err, stdout.String(), stderr.String())
	}
}
