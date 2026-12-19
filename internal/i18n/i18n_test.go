package i18n_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/i18n"
)

// verb matches a fmt verb with its flags, width and precision.
var verb = regexp.MustCompile(`%[-+# 0]*[0-9]*(?:\.[0-9]+)?[a-zA-Z%]`)

func TestEnglishHasEveryKeyAndNoOther(t *testing.T) {
	t.Parallel()

	en := i18n.Catalogs()[i18n.Fallback]
	keys := i18n.Keys()

	for _, key := range keys {
		if en[key] == "" {
			t.Errorf("%s has no English message", key)
		}
	}

	for key := range en {
		if !slices.Contains(keys, key) {
			t.Errorf("%s is in the English catalog but not in Keys", key)
		}
	}
}

func TestLocalesHaveEnglishKeysWithTheSameVerbs(t *testing.T) {
	t.Parallel()

	catalogs := i18n.Catalogs()
	en := catalogs[i18n.Fallback]

	for tag, messages := range catalogs {
		for key, message := range messages {
			english, ok := en[key]
			if !ok {
				t.Errorf("%s: %s is not in the English catalog", tag, key)
			}

			if got, want := verb.FindAllString(message, -1), verb.FindAllString(english, -1); !slices.Equal(got, want) {
				t.Errorf("%s: %s has verbs %v, English has %v", tag, key, got, want)
			}
		}
	}
}

func TestMissingMessageFallsBackToEnglish(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		key := rapid.SampledFrom(i18n.Keys()).Draw(t, "key")
		tag := rapid.StringMatching(`[a-z]{2}-[A-Z]{2}`).Draw(t, "tag")
		catalogs := i18n.Catalogs()
		catalogs[tag] = map[i18n.Key]string{}

		got := i18n.New(catalogs, tag).T(key)
		if want := i18n.New(catalogs, i18n.Fallback).T(key); got != want {
			t.Fatalf("%s in %s: got %q, want %q", key, tag, got, want)
		}
	})
}

func TestUnknownLocaleGetsEnglish(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		catalogs := i18n.Catalogs()
		tag := rapid.String().Filter(func(s string) bool {
			_, ok := catalogs[s]

			return !ok
		}).Draw(t, "tag")

		if got := i18n.New(catalogs, tag).Lang(); got != i18n.Fallback {
			t.Fatalf("%q got %q", tag, got)
		}
	})
}

func lang() *rapid.Generator[string] { return rapid.StringMatching(`[a-z]{2,3}`) }

func region() *rapid.Generator[string] { return rapid.StringMatching(`[A-Z]{2}`) }

func TestNegotiateReturnsAvailableOrFallback(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		wanted := rapid.SliceOf(rapid.String()).Draw(t, "wanted")
		available := rapid.SliceOf(lang()).Draw(t, "available")

		if got := i18n.Negotiate(wanted, available); !slices.Contains(available, got) && got != i18n.Fallback {
			t.Fatalf("got %q", got)
		}
	})
}

func TestNegotiateTakesFirstWantedBaseLanguage(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		first, reg := lang().Draw(t, "first"), region().Draw(t, "region")
		rest := rapid.SliceOf(lang()).Draw(t, "rest")
		tag := first + "-" + reg

		if rapid.Bool().Draw(t, "upper") {
			tag = strings.ToUpper(tag)
		}

		if got := i18n.Negotiate(append([]string{tag}, rest...), append(rest, first)); got != first {
			t.Fatalf("got %q, want %q", got, first)
		}
	})
}

func TestNegotiatePrefersExactRegion(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		tag := lang().Draw(t, "lang") + "-" + region().Draw(t, "region")
		base, _, _ := strings.Cut(tag, "-")

		if got := i18n.Negotiate([]string{tag}, []string{base, tag}); got != tag {
			t.Fatalf("got %q, want %q", got, tag)
		}
	})
}

// Locale variables, most specific first.
const (
	lcAll      = "LC_ALL"
	lcMessages = "LC_MESSAGES"
	langVar    = "LANG"
)

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestFromEnvTurnsLocaleNamesIntoTags(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		l, reg := lang().Draw(t, "lang"), region().Draw(t, "region")
		encoding := rapid.SampledFrom([]string{"", ".UTF-8", ".ISO8859-1"}).Draw(t, "encoding")
		modifier := rapid.SampledFrom([]string{"", "@euro"}).Draw(t, "modifier")
		name := rapid.SampledFrom([]string{lcAll, lcMessages, langVar}).Draw(t, "var")

		got := i18n.FromEnv(env(map[string]string{name: l + "_" + reg + encoding + modifier}))
		if want := []string{l + "-" + reg}; !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
}

func TestFromEnvOrder(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		all, messages, lng := lang().Draw(t, "all"), lang().Draw(t, "messages"), lang().Draw(t, "lang")
		language := rapid.SliceOfN(lang(), 1, -1).Draw(t, "language")
		vars := map[string]string{lcAll: all, lcMessages: messages, langVar: lng, "LANGUAGE": strings.Join(language, ":")}

		if got, want := i18n.FromEnv(env(vars)), slices.Concat(language, []string{all}); !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}

		delete(vars, lcAll)

		if got := i18n.FromEnv(env(vars)); got[len(got)-1] != messages {
			t.Fatalf("LC_MESSAGES: got %v", got)
		}
	})
}

func TestFromEnvPOSIXWantsNothing(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		posix := rapid.SampledFrom([]string{"C", "POSIX", "C.UTF-8"}).Draw(t, "posix")
		language := lang().Draw(t, "language")

		if got := i18n.FromEnv(env(map[string]string{langVar: posix, "LANGUAGE": language})); len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})
}

func TestTFillsArguments(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		arg := rapid.StringMatching(`[a-z/]{1,20}`).Draw(t, "arg")

		if got := i18n.T(i18n.EditingAt, arg); !strings.Contains(got, arg) {
			t.Fatalf("%q lacks %q", got, arg)
		}
	})
}
