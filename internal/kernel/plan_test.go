package kernel_test

import (
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/capture"
	"github.com/exlee/sherry/internal/kernel"
)

var names = []string{"a", "b", "c", "d"}

func nodeGen() *rapid.Generator[kernel.Node] {
	return rapid.Custom(func(t *rapid.T) kernel.Node {
		return kernel.Node{
			Inputs: rapid.SliceOfDistinct(rapid.SampledFrom(names), rapid.ID[string]).Draw(t, "inputs"),
			Calls:  rapid.SliceOfDistinct(rapid.SampledFrom(names), rapid.ID[string]).Draw(t, "calls"),
			Auto:   rapid.Bool().Draw(t, "auto"),
		}
	})
}

func keyGen() *rapid.Generator[capture.Key] {
	return rapid.Custom(func(t *rapid.T) capture.Key {
		return capture.Key{
			Kind: rapid.SampledFrom([]capture.Kind{capture.Var, capture.Func}).Draw(t, "kind"),
			Name: rapid.SampledFrom(names).Draw(t, "name"),
		}
	})
}

// TestAffected checks that Affected picks exactly the later nodes that read
// a changed key, in file order, and splits them by Auto.
func TestAffected(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		nodes := rapid.SliceOfN(nodeGen(), 0, 8).Draw(t, "nodes")
		from := rapid.IntRange(-1, len(nodes)).Draw(t, "from")
		changed := rapid.SliceOfN(keyGen(), 0, 4).Draw(t, "changed")

		rerun, stale := kernel.Affected(nodes, from, changed)

		if !slices.IsSorted(rerun) || !slices.IsSorted(stale) {
			t.Fatalf("unsorted %v %v", rerun, stale)
		}

		for index, node := range nodes {
			reads := index > from && slices.ContainsFunc(changed, node.Reads)

			if got := slices.Contains(rerun, index); got != (reads && node.Auto) {
				t.Fatalf("node %d rerun=%v, reads=%v auto=%v", index, got, reads, node.Auto)
			}

			if got := slices.Contains(stale, index); got != (reads && !node.Auto) {
				t.Fatalf("node %d stale=%v, reads=%v auto=%v", index, got, reads, node.Auto)
			}
		}
	})
}

// TestVarsAndFuncsAreSeparate checks that a changed variable never matches a
// call and a changed function never matches an input.
func TestVarsAndFuncsAreSeparate(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := rapid.SampledFrom(names).Draw(t, "name")

		if (kernel.Node{Calls: []string{name}}).Reads(capture.Key{Kind: capture.Var, Name: name}) {
			t.Fatalf("variable %s matched a call", name)
		}

		if (kernel.Node{Inputs: []string{name}}).Reads(capture.Key{Kind: capture.Func, Name: name}) {
			t.Fatalf("function %s matched an input", name)
		}
	})
}
