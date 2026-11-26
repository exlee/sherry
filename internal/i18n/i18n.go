// Package i18n holds the message catalogs of the command line and of the
// server messages that reach the page. English is complete. Another locale
// may leave messages out; those fall back to English. Messages use fmt
// verbs for their arguments.
//
// The locale comes from LANGUAGE, LC_ALL, LC_MESSAGES and LANG, as in
// gettext. A catalog is locales/TAG.json, keyed by Key.
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
)

// Fallback is the locale of the complete catalog.
const Fallback = "en"

// Key names a message.
type Key string

// Messages of the command line.
const (
	Usage           Key = "usage"
	BadUsage        Key = "bad_usage"
	UnknownCommand  Key = "unknown_command"
	UINeedsKind     Key = "ui_needs_kind"
	RenderNeedsMode Key = "render_needs_mode"
	EditNeedsFile   Key = "edit_needs_file"
	PlayNeedsFile   Key = "play_needs_file"
	Unexpected      Key = "unexpected"
	SeeTutorial     Key = "see_tutorial"
	TutorialCopied  Key = "tutorial_copied"
	EditingAt       Key = "editing_at"
	PlayingAt       Key = "playing_at"
	Stopping        Key = "stopping"
	Abandoned       Key = "abandoned"
	CellsStuck      Key = "cells_stuck"
	GoroutineDump   Key = "goroutine_dump"
	ThemeError      Key = "theme_error"
	FlagAddr        Key = "flag_addr"
	FlagTheme       Key = "flag_theme"
	FlagBash        Key = "flag_bash"
	FlagNoOpen      Key = "flag_no_open"
	FlagRun         Key = "flag_run"
	FlagOut         Key = "flag_out"
)

// Messages of the server.
const (
	Forbidden      Key = "forbidden"
	BadMessage     Key = "bad_message"
	ReadOnly       Key = "read_only"
	UnknownMessage Key = "unknown_message"
)

// Keys returns every message key.
func Keys() []Key {
	return []Key{
		Usage, BadUsage, UnknownCommand, UINeedsKind, RenderNeedsMode, EditNeedsFile, PlayNeedsFile,
		Unexpected, SeeTutorial, TutorialCopied, EditingAt, PlayingAt, Stopping, Abandoned, CellsStuck,
		GoroutineDump, ThemeError, FlagAddr, FlagTheme, FlagBash, FlagNoOpen, FlagRun, FlagOut,
		Forbidden, BadMessage, ReadOnly, UnknownMessage,
	}
}

//go:embed locales/*.json
var files embed.FS

// Catalogs returns the catalog of every locale by tag. A catalog that does
// not parse panics: the catalogs are part of the binary.
func Catalogs() map[string]map[Key]string {
	entries, err := files.ReadDir("locales")
	if err != nil {
		panic(err)
	}

	catalogs := make(map[string]map[Key]string, len(entries))

	for _, entry := range entries {
		data, err := files.ReadFile(path.Join("locales", entry.Name()))
		if err != nil {
			panic(err)
		}

		var messages map[Key]string
		if err := json.Unmarshal(data, &messages); err != nil {
			panic(fmt.Errorf("i18n: %s: %w", entry.Name(), err))
		}

		catalogs[strings.TrimSuffix(entry.Name(), ".json")] = messages
	}

	return catalogs
}

// Catalog looks up messages in one locale, then in English.
type Catalog struct {
	lang     string
	messages map[Key]string
	fallback map[Key]string
}

// New returns the catalog of lang among catalogs; an unknown lang gets
// English.
func New(catalogs map[string]map[Key]string, lang string) *Catalog {
	messages, ok := catalogs[lang]
	if !ok {
		lang = Fallback
		messages = catalogs[Fallback]
	}

	return &Catalog{lang: lang, messages: messages, fallback: catalogs[Fallback]}
}

// Lang returns the tag of the catalog.
func (c *Catalog) Lang() string { return c.lang }

// T returns the message of key with args filled in. A key that no catalog
// has comes back as itself.
func (c *Catalog) T(key Key, args ...any) string {
	message, ok := c.messages[key]
	if !ok {
		message, ok = c.fallback[key]
	}

	if !ok {
		message = string(key)
	}

	if len(args) == 0 {
		return message
	}

	return fmt.Sprintf(message, args...)
}

// FromEnv returns the wanted locales, most wanted first, as language tags:
// "pt_BR.UTF-8" becomes "pt-BR". The C and POSIX locales want nothing.
func FromEnv(getenv func(string) string) []string {
	var raw []string

	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := getenv(name); value != "" {
			raw = append(raw, value)

			break
		}
	}

	// gettext reads LANGUAGE only when the locale is not C.
	if len(raw) == 0 || isPOSIX(raw[0]) {
		return nil
	}

	if language := getenv("LANGUAGE"); language != "" {
		raw = append(strings.Split(language, ":"), raw...)
	}

	var wanted []string

	for _, value := range raw {
		if tag := toTag(value); tag != "" && !isPOSIX(tag) {
			wanted = append(wanted, tag)
		}
	}

	return wanted
}

func isPOSIX(value string) bool {
	return value == "C" || value == "POSIX" || strings.HasPrefix(value, "C.")
}

// toTag drops the encoding and the modifier of a locale name and turns
// "_" into "-".
func toTag(value string) string {
	value, _, _ = strings.Cut(value, "@")
	value, _, _ = strings.Cut(value, ".")

	return strings.ReplaceAll(value, "_", "-")
}

// Negotiate returns the first wanted tag that available has, compared
// without case; a wanted tag with a region also matches its base language.
// Without a match it returns Fallback.
func Negotiate(wanted, available []string) string {
	for _, tag := range wanted {
		base, _, _ := strings.Cut(tag, "-")
		for _, candidate := range []string{tag, base} {
			if i := slices.IndexFunc(available, func(a string) bool { return strings.EqualFold(a, candidate) }); i >= 0 {
				return available[i]
			}
		}
	}

	return Fallback
}

// current is the catalog of the process locale.
//
//nolint:gochecknoglobals // One locale per process, read once at start.
var current = func() *Catalog {
	catalogs := Catalogs()
	available := make([]string, 0, len(catalogs))

	for tag := range catalogs {
		available = append(available, tag)
	}

	slices.Sort(available)

	return New(catalogs, Negotiate(FromEnv(os.Getenv), available))
}()

// T returns the message of key in the process locale.
func T(key Key, args ...any) string { return current.T(key, args...) }

// Lang returns the tag of the process locale.
func Lang() string { return current.Lang() }
