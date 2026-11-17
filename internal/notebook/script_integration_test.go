//go:build integration

package notebook_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"axk.sh/sherry/internal/notebook"
)

// TestSavedScriptRuns checks that the saved file runs as a plain bash
// script: the widget default applies when the environment has no value,
// conditions pick the cells, and variables flow from cell to cell.
func TestSavedScriptRuns(t *testing.T) {
	t.Parallel()

	const devops = "devops"

	cells := []notebook.Cell{
		{Body: "#!/usr/bin/env bash\n"},
		{Marker: "# %% setup:\n", Body: "set -u\n"},
		{Marker: "# %% cell: who\n", Body: "# @select ROLE options=" + devops + ",vendor default=" + devops + "\nSTEP=who\n"},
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
			{Marker: "# %% cell: pick\n", Body: "# @select PICK " + notebook.AttrOptions + `="$OPTS" ` + notebook.AttrDefault + `="${OPTS%%,*}"` + "\necho \"$PICK\"\n"},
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
