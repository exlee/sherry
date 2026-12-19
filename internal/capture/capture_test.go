package capture_test

import (
	"maps"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/capture"
)

func keyGen() *rapid.Generator[capture.Key] {
	return rapid.Custom(func(t *rapid.T) capture.Key {
		return capture.Key{
			Kind: rapid.SampledFrom([]capture.Kind{capture.Var, capture.Func}).Draw(t, "kind"),
			Name: rapid.StringMatching(`[a-c][0-9]?`).Draw(t, "name"),
		}
	})
}

func snapGen() *rapid.Generator[capture.Snapshot] {
	return rapid.Custom(func(t *rapid.T) capture.Snapshot {
		decl := rapid.OneOf(
			rapid.StringMatching(`declare -(-|x|a) [a-c]="[^\x00]{0,6}"`),
			rapid.StringMatching(`[a-c] \(\) \n\{ [^\x00]{0,6}\n\}`),
		)

		return rapid.MapOfN(keyGen(), decl, 0, 8).Draw(t, "snap")
	})
}

func deltaGen() *rapid.Generator[capture.Delta] {
	return rapid.Custom(func(t *rapid.T) capture.Delta {
		return capture.Diff(snapGen().Draw(t, "before"), snapGen().Draw(t, "after"))
	})
}

// TestEncodeParseRoundTrip checks ParseSnapshot(s.Encode()) == s.
func TestEncodeParseRoundTrip(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		snap := snapGen().Draw(t, "snap")

		got, err := capture.ParseSnapshot(snap.Encode())
		if err != nil || !maps.Equal(got, snap) {
			t.Fatalf("got %v (%v), want %v", got, err, snap)
		}
	})
}

// TestDiffApply checks that applying Diff(before, after) to before gives
// after, for snapshots without read-only variables.
func TestDiffApply(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		before := snapGen().Draw(t, "before")
		after := snapGen().Draw(t, "after")

		if got := capture.Diff(before, after).Apply(before); !maps.Equal(got, after) {
			t.Fatalf("apply(diff) = %v, want %v", got, after)
		}
	})
}

// TestThenComposes checks that d.Then(e) applied once equals d then e.
func TestThenComposes(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		base := snapGen().Draw(t, "base")
		first := deltaGen().Draw(t, "first")
		second := deltaGen().Draw(t, "second")

		want := second.Apply(first.Apply(base))
		if got := first.Then(second).Apply(base); !maps.Equal(got, want) {
			t.Fatalf("composed %v, stepwise %v", got, want)
		}
	})
}

// TestChangedMatchesApply checks that Changed names exactly the keys whose
// value differs after applying either delta to an empty snapshot.
func TestChangedMatchesApply(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		first := deltaGen().Draw(t, "first")
		second := deltaGen().Draw(t, "second")
		changed := first.Changed(second)

		for _, key := range append(first.Keys(), second.Keys()...) {
			a, aok := first.Set[key]
			b, bok := second.Set[key]
			differs := aok != bok || a != b || slices.Contains(first.Unset, key) != slices.Contains(second.Unset, key)

			if differs != slices.Contains(changed, key) {
				t.Fatalf("key %v differs=%v, changed=%v", key, differs, changed)
			}
		}
	})
}

// TestReadOnlyIsSkipped checks that read-only variables never enter a delta.
func TestReadOnlyIsSkipped(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		key := keyGen().Draw(t, "key")
		decl := "declare -r" + rapid.StringMatching(`[ax]?`).Draw(t, "flags") + " " + key.Name + "=1"

		delta := capture.Diff(capture.Snapshot{}, capture.Snapshot{key: decl})
		if len(delta.Keys()) != 0 {
			t.Fatalf("read-only %q in delta %v", decl, delta)
		}
	})
}

func FuzzParseSnapshot(f *testing.F) {
	f.Add([]byte("v\x00X\x00declare -- X=\"1\"\x00"))
	f.Add([]byte("f\x00g\x00g () \n{ :\n}\x00"))

	f.Fuzz(func(t *testing.T, data []byte) {
		snap, err := capture.ParseSnapshot(data)
		if err != nil {
			return
		}

		again, err := capture.ParseSnapshot(snap.Encode())
		if err != nil || !maps.Equal(again, snap) {
			t.Fatalf("re-encode of %q: %v (%v)", data, again, err)
		}
	})
}
