package theme_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/theme"
)

// TestBuiltinThemesValid checks that every embedded theme loads and that the
// default theme exists.
func TestBuiltinThemesValid(t *testing.T) {
	t.Parallel()

	themes, errs := theme.Load("")
	if len(errs) > 0 {
		t.Fatalf("built-in theme errors: %v", errs)
	}

	if _, err := theme.Find(themes, theme.Default); err != nil {
		t.Fatal(err)
	}
}

func colorGen() *rapid.Generator[string] {
	return rapid.StringMatching(`#([0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})`)
}

func themeGen() *rapid.Generator[theme.Theme] {
	return rapid.Custom(func(t *rapid.T) theme.Theme {
		colors := func(keys []string, label string) map[string]string {
			out := map[string]string{}
			for _, key := range keys {
				out[key] = colorGen().Draw(t, label+key)
			}

			return out
		}

		return theme.Theme{
			Name:     rapid.StringMatching(`[a-z][a-z-]{0,10}`).Draw(t, "name"),
			Dark:     rapid.Bool().Draw(t, "dark"),
			UI:       colors(theme.UIKeys(), "ui."),
			Terminal: colors(theme.TerminalKeys(), "term."),
		}
	})
}

// TestValidateRequiresEveryKey checks that a complete theme validates and
// that dropping any one key fails with ErrMissingKey.
func TestValidateRequiresEveryKey(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		th := themeGen().Draw(t, "theme")
		if err := th.Validate(); err != nil {
			t.Fatalf("complete theme: %v", err)
		}

		broken := th
		broken.UI = maps.Clone(th.UI)
		broken.Terminal = maps.Clone(th.Terminal)

		if rapid.Bool().Draw(t, "ui") {
			delete(broken.UI, rapid.SampledFrom(theme.UIKeys()).Draw(t, "key"))
		} else {
			delete(broken.Terminal, rapid.SampledFrom(theme.TerminalKeys()).Draw(t, "key"))
		}

		if err := broken.Validate(); !errors.Is(err, theme.ErrMissingKey) {
			t.Fatalf("missing key: got %v", err)
		}
	})
}

// TestUserThemeOverrides checks that a user theme file replaces the
// built-in theme of the same name and that a broken file is reported.
func TestUserThemeOverrides(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		dir := t.TempDir()
		th := themeGen().Draw(rt, "theme")
		th.Name = theme.Default

		data, err := json.Marshal(th)
		if err != nil {
			rt.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(dir, "mine.json"), data, 0o600); err != nil {
			rt.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{"), 0o600); err != nil {
			rt.Fatal(err)
		}

		themes, errs := theme.Load(dir)
		if len(errs) != 1 {
			rt.Fatalf("errors %v, want one for the broken file", errs)
		}

		got, err := theme.Find(themes, theme.Default)
		if err != nil || !maps.Equal(got.UI, th.UI) {
			rt.Fatalf("user theme not used: %v", err)
		}
	})
}
