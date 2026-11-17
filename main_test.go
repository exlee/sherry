package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"axk.sh/sherry/internal/notebook"
	"axk.sh/sherry/internal/shellast"
	"axk.sh/sherry/internal/tutorial"
	"axk.sh/sherry/internal/uiproto"
)

// TestEditCreatesEmptyNotebook checks that a missing file becomes a valid
// notebook with one empty cell, not a tutorial.
func TestEditCreatesEmptyNotebook(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "new.sh")

	src, err := readOrCreate(path)
	if err != nil {
		t.Fatal(err)
	}

	saved, err := os.ReadFile(path)
	if err != nil || string(saved) != src {
		t.Fatalf("file %q (%v), returned %q", saved, err, src)
	}

	statements := 0

	for _, cell := range notebook.Parse(src) {
		if _, err := notebook.ParseMarker(cell.Marker); err != nil {
			t.Fatal(err)
		}

		statements += shellast.Analyze(cell.Body).Statements
	}

	if statements != 0 {
		t.Fatalf("new notebook has %d statements, want none", statements)
	}
}

// TestPlayNeverCreatesFile checks that `sherry play` fails on a missing
// file and leaves no file behind.
func TestPlayNeverCreatesFile(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "missing.sh")

	if err := run([]string{"play", "-no-open", path}, nil, io.Discard, io.Discard); err == nil {
		t.Fatal("play opened a missing file")
	}

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("play created %s: %v", path, err)
	}
}

// TestTutorialListsTopics checks that `sherry tutorial` names every topic.
func TestTutorialListsTopics(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	if err := run([]string{"tutorial"}, nil, &out, io.Discard); err != nil {
		t.Fatal(err)
	}

	for _, topic := range tutorial.List() {
		if !strings.Contains(out.String(), topic.Name) {
			t.Fatalf("listing %q misses %s", out.String(), topic.Name)
		}
	}
}

// TestTutorialNeverOverwrites checks that -out refuses an existing file and
// leaves its content alone.
func TestTutorialNeverOverwrites(t *testing.T) {
	t.Parallel()

	topics := tutorial.List()

	rapid.Check(t, func(rt *rapid.T) {
		topic := rapid.SampledFrom(topics).Draw(rt, "topic")
		content := rapid.String().Draw(rt, "content")

		path := filepath.Join(t.TempDir(), "mine.sh")
		if err := os.WriteFile(path, []byte(content), newFileMode); err != nil {
			rt.Fatal(err)
		}

		err := run([]string{"tutorial", topic.Name, "-no-open", "-out", path}, nil, io.Discard, io.Discard)
		if err == nil {
			rt.Fatalf("tutorial overwrote %s", path)
		}

		if got, _ := os.ReadFile(path); string(got) != content {
			rt.Fatalf("file changed to %q", got)
		}
	})
}

// TestRenderPrefersStdin checks that `sherry render` prints standard input
// when there is some, and the arguments otherwise.
func TestRenderPrefersStdin(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		mode := rapid.SampledFrom(uiproto.OutputModes()).Draw(rt, "mode")
		input := rapid.String().Draw(rt, "input")
		words := rapid.SliceOf(rapid.StringMatching(`[a-z]{1,6}`)).Draw(rt, "words")

		var out bytes.Buffer
		if err := run(slices.Concat([]string{"render", mode}, words), strings.NewReader(input), &out, io.Discard); err != nil {
			rt.Fatal(err)
		}

		content := input
		if content == "" {
			content = strings.Join(words, " ")
		}

		want, err := uiproto.Render(mode, content)
		if err != nil || out.String() != want {
			rt.Fatalf("render printed %q, want %q (%v)", out.String(), want, err)
		}
	})
}

// TestTextInputNameOutsideEditor checks that text_input outside the editor
// prints the same variable name as the editor uses, on every call.
func TestTextInputNameOutsideEditor(t *testing.T) {
	t.Setenv(uiproto.EnvSocket, "")

	rapid.Check(t, func(rt *rapid.T) {
		args := []string{"ui", string(uiproto.KindTextInput), "label=" + rapid.StringMatching(`[a-z ]{0,8}`).Draw(rt, "label")}
		if rapid.Bool().Draw(rt, "named") {
			args = append(args, "name="+rapid.StringMatching(`[A-Za-z0-9_]{1,8}`).Draw(rt, "name"))
		}

		element, err := uiproto.ParseArgs(args[1], args[2:], "")
		if err != nil {
			rt.Fatal(err)
		}

		for range 2 {
			var out bytes.Buffer

			if err := run(args, nil, &out, io.Discard); err != nil {
				rt.Fatal(err)
			}

			if got := strings.TrimSuffix(out.String(), "\n"); got != uiproto.VarName(element.InputID()) {
				rt.Fatalf("printed %q, want %q", got, uiproto.VarName(element.InputID()))
			}
		}
	})
}
