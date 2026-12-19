package kernel

import (
	"slices"

	"github.com/exlee/sherry/internal/capture"
	"github.com/exlee/sherry/internal/runner"
)

// LastKey is $_, which holds the stdout of the previous cell.
var LastKey = capture.Key{Kind: capture.Var, Name: "_"} //nolint:gochecknoglobals // Read-only key.

// CellKey is $CELL, the stdout of the earlier cells by name.
var CellKey = capture.Key{Kind: capture.Var, Name: runner.CellVar} //nolint:gochecknoglobals // Read-only key.

// Node is the scheduling view of one cell.
type Node struct {
	// Inputs are the variables the cell reads before it assigns them.
	Inputs []string
	// Calls are the command names the cell runs.
	Calls []string
	// Auto is false for cells that never rerun on their own, such as PTY
	// cells. They are reported as stale instead.
	Auto bool
}

// Reads reports whether the node depends on key.
func (n Node) Reads(key capture.Key) bool {
	switch key.Kind {
	case capture.Var:
		return slices.Contains(n.Inputs, key.Name)
	case capture.Func:
		return slices.Contains(n.Calls, key.Name)
	}

	return false
}

// Affected returns the indices after from of the nodes that read any of the
// changed keys, split into cells to rerun and cells to mark stale. Pass
// from = -1 for a widget change, which can affect every cell.
func Affected(nodes []Node, from int, changed []capture.Key) ([]int, []int) {
	var rerun, stale []int

	for index := max(from+1, 0); index < len(nodes); index++ {
		node := nodes[index]

		if !slices.ContainsFunc(changed, node.Reads) {
			continue
		}

		if node.Auto {
			rerun = append(rerun, index)
		} else {
			stale = append(stale, index)
		}
	}

	return rerun, stale
}
