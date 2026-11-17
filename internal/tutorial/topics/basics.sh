#!/usr/bin/env bash
# sherry tutorial: cells, the setup cell and how outputs flow between cells
#
# Every "# %%" line starts a cell. Each cell runs in a fresh bash process.
# Variables, exports and functions that a cell sets are passed to the cells
# below it. The chips above each editor show what a cell reads and sets.

# %% setup:
# The setup cell runs before every cell. Put shared options here.
set -o pipefail

# %% cell: produce
cell_produce() {
# This cell sets a variable, exports one and defines a function.
GREETING="hello"
export TARGET="world"
shout() { echo "${1^^}!"; }
echo "produced GREETING, TARGET and shout()"
}

# %% cell: consume
cell_consume() {
# This cell reads what the cell above set. Edit GREETING above and run
# "produce" again: this cell reruns because its input changed.
shout "$GREETING $TARGET"
}

# %% cell: quote
cell_quote() {
# ${CELL[name]} holds the stdout of an earlier cell. Rerun "produce": this
# cell reruns when that stdout changes. A plain `bash basics.sh` run has
# no CELL array, so this cell prints an empty quote there.
echo "produce said: ${CELL[produce]}"
}

# %% cell: independent
cell_independent() {
# Reads nothing from other cells, so it never reruns on its own.
date +%H:%M:%S
}

# %% main:
cell_produce
cell_consume
cell_quote
cell_independent
