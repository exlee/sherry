// Package theme loads the color themes of the editor.
//
// A theme is a JSON file with UI colors, applied as CSS variables, and
// terminal colors, passed to xterm.js. Built-in themes are embedded; users
// add or override themes with JSON files in the user theme directory.
package theme

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

//go:embed themes/*.json
var builtin embed.FS

// UIKeys are the colors every theme defines for the page and the editor.
func UIKeys() []string {
	return []string{
		"bg", "surface", "surfaceAlt", "border", "text", "muted", "accent", "accentText",
		"success", "warning", "danger", "selection",
		"keyword", "string", "comment", "variable", "number", "operator",
	}
}

// TerminalKeys are the xterm.js theme colors every theme defines.
func TerminalKeys() []string {
	return []string{
		"background", "foreground", "cursor", "selectionBackground",
		"black", "red", "green", "yellow", "blue", "magenta", "cyan", "white",
		"brightBlack", "brightRed", "brightGreen", "brightYellow",
		"brightBlue", "brightMagenta", "brightCyan", "brightWhite",
	}
}

// Default is the theme used when none is chosen.
const Default = "dark"

// Theme errors.
var (
	ErrMissingKey = errors.New("theme misses color")
	ErrBadColor   = errors.New("theme color is not #rgb, #rrggbb or #rrggbbaa")
	ErrNoName     = errors.New("theme has no name")
	ErrNotFound   = errors.New("theme not found")
)

var colorRe = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)

// Theme is one color theme.
type Theme struct {
	Name     string            `json:"name"`
	Dark     bool              `json:"dark"`
	UI       map[string]string `json:"ui"`
	Terminal map[string]string `json:"terminal"`
}

// Validate checks that every key is present and every color is valid.
func (t Theme) Validate() error {
	if t.Name == "" {
		return ErrNoName
	}

	for _, group := range []struct {
		colors map[string]string
		keys   []string
	}{{t.UI, UIKeys()}, {t.Terminal, TerminalKeys()}} {
		for _, key := range group.keys {
			color, ok := group.colors[key]
			if !ok {
				return fmt.Errorf("theme %s: %w %s", t.Name, ErrMissingKey, key)
			}

			if !colorRe.MatchString(color) {
				return fmt.Errorf("theme %s %s=%q: %w", t.Name, key, color, ErrBadColor)
			}
		}
	}

	return nil
}

// Parse decodes and validates one theme file.
func Parse(data []byte) (Theme, error) {
	var t Theme
	if err := json.Unmarshal(data, &t); err != nil {
		return t, fmt.Errorf("parse theme: %w", err)
	}

	return t, t.Validate()
}

// UserDir returns the directory for user themes.
func UserDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}

	return filepath.Join(dir, "sherry", "themes")
}

// Load returns the built-in themes and the themes in dir, sorted by name.
// A user theme replaces a built-in theme of the same name. Invalid user
// themes are skipped and reported in the error list.
func Load(dir string) ([]Theme, []error) {
	themes := map[string]Theme{}

	var errs []error

	entries, _ := fs.ReadDir(builtin, "themes")
	for _, entry := range entries {
		data, err := fs.ReadFile(builtin, "themes/"+entry.Name())
		if err == nil {
			var t Theme

			t, err = Parse(data)
			if err == nil {
				themes[t.Name] = t
			}
		}

		if err != nil {
			errs = append(errs, fmt.Errorf("built-in %s: %w", entry.Name(), err))
		}
	}

	if dir != "" {
		files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		for _, file := range files {
			data, err := os.ReadFile(file) //nolint:gosec // The user theme directory is trusted input.
			if err == nil {
				var t Theme

				t, err = Parse(data)
				if err == nil {
					themes[t.Name] = t
				}
			}

			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", file, err))
			}
		}
	}

	names := slices.Sorted(maps.Keys(themes))
	out := make([]Theme, 0, len(names))

	for _, name := range names {
		out = append(out, themes[name])
	}

	return out, errs
}

// Find returns the theme with the given name.
func Find(themes []Theme, name string) (Theme, error) {
	for _, t := range themes {
		if strings.EqualFold(t.Name, name) {
			return t, nil
		}
	}

	return Theme{}, fmt.Errorf("%q: %w", name, ErrNotFound)
}
