package words_test

import (
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/words"
)

// TestQuoteSplitRoundTrip checks that any list of quoted words splits back
// into the same list.
func TestQuoteSplitRoundTrip(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		input := rapid.SliceOfN(rapid.StringMatching(`[^\x00]{0,12}`), 1, 6).Draw(t, "words")

		quoted := make([]string, 0, len(input))

		for _, word := range input {
			q, err := words.Quote(word)
			if err != nil {
				t.Skip("unquotable word")
			}

			quoted = append(quoted, q)
		}

		got, err := words.Split(strings.Join(quoted, " "))
		if err != nil {
			t.Fatalf("split: %v", err)
		}

		if !slices.Equal(got, input) {
			t.Fatalf("got %q, want %q", got, input)
		}
	})
}

// TestSplitRejectsExpansions checks that a word with a parameter expansion
// is never returned as a literal.
func TestSplitRejectsExpansions(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := rapid.StringMatching(`[A-Za-z_][A-Za-z0-9_]{0,8}`).Draw(t, "name")
		form := rapid.SampledFrom([]string{"$%s", "${%s}", "\"$%s\"", "x=$%s", "$(%s)"}).Draw(t, "form")

		if _, err := words.Split(strings.ReplaceAll(form, "%s", name)); err == nil {
			t.Fatalf("expansion %q accepted", form)
		}
	})
}

// TestKeyValue checks that KeyValue inverts key=value joins for identifiers.
func TestKeyValue(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		key := rapid.StringMatching(`[A-Za-z_][A-Za-z0-9_]{0,8}`).Draw(t, "key")
		value := rapid.String().Draw(t, "value")

		gotKey, gotValue, ok := words.KeyValue(key + "=" + value)
		if !ok || gotKey != key || gotValue != value {
			t.Fatalf("KeyValue(%q=%q) = %q, %q, %v", key, value, gotKey, gotValue, ok)
		}
	})
}

func FuzzSplit(f *testing.F) {
	f.Add(`cell: fetch type=pty`)
	f.Add(`slider COUNT min=1 max="5 0" default='x'`)
	f.Add(`a=b c$d`)

	f.Fuzz(func(t *testing.T, line string) {
		got, err := words.Split(line)
		if err != nil {
			return
		}

		quoted := make([]string, 0, len(got))

		for _, word := range got {
			q, err := words.Quote(word)
			if err != nil {
				return
			}

			quoted = append(quoted, q)
		}

		again, err := words.Split(strings.Join(quoted, " "))
		if err != nil || !slices.Equal(again, got) {
			t.Fatalf("requoted split of %q: got %q (%v), want %q", line, again, err, got)
		}
	})
}

// TestSplitRawKeepsExpansions checks that SplitRaw returns a word with an
// expansion as its shell text, and literal words as their value.
func TestSplitRawKeepsExpansions(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := rapid.StringMatching(`[A-Za-z_][A-Za-z0-9_]{0,8}`).Draw(t, "name")
		form := rapid.SampledFrom([]string{"$%s", "${%s}", "\"$%s\"", "x=$%s", "x=\"a,${%s:-b}\"", "\"$(echo $%s)\""}).Draw(t, "form")
		first := rapid.StringMatching(`[a-z]{1,6}`).Draw(t, "first")
		word := strings.ReplaceAll(form, "%s", name)

		got, err := words.SplitRaw(first + " " + word)
		if err != nil || len(got) != 2 {
			t.Fatalf("SplitRaw: %+v, %v", got, err)
		}

		if !got[0].Literal || got[0].Value != first || got[0].Raw != first {
			t.Fatalf("literal word %+v", got[0])
		}

		if got[1].Literal || got[1].Raw != word {
			t.Fatalf("expansion word %+v, want raw %q", got[1], word)
		}
	})
}
