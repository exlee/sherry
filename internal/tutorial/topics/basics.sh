#!/usr/bin/env bash
# sherry tutorial: cells, the setup cell and how outputs flow between cells
#
# Every "### NAME:" line starts a cell. Each cell runs in a fresh bash process.
# Variables, exports and functions that a cell sets are passed to the cells
# below it. The chips above each editor show what a cell reads and sets.

### sherry:
# CELL[name] holds the stdout of a cell that a later cell reads. CELL needs bash 4.
declare -A CELL 2>/dev/null || { echo 'sherry: this script needs bash 4 or later' >&2; exit 1; }

### setup:
# The setup cell runs before every cell. Put shared options here.
set -o pipefail
##/ inputs= outputs=

### produce:
__sherry_stdout=$(mktemp)
{
# This cell sets a variable, exports one and defines a function.
GREETING="hello"
export TARGET="world"
shout() { echo "${1^^}!"; }
echo "produced GREETING, TARGET and shout()"
} > >(tee "$__sherry_stdout"); wait "$!" 2>/dev/null
CELL[produce]=$(<"$__sherry_stdout")
rm -f "$__sherry_stdout"
##/ inputs= outputs=GREETING,TARGET,shout

### consume:
if [[ -z ${GREETING+set} || -z ${TARGET+set} ]]; then
  echo 'sherry: cell consume waits for GREETING TARGET' >&2
else
# This cell reads what the cell above set. Edit GREETING above and run
# "produce" again: this cell reruns because its input changed.
shout "$GREETING $TARGET"
fi
##/ inputs=GREETING,TARGET outputs=

### quote:
# ${CELL[name]} holds the stdout of an earlier cell. Rerun "produce": this
# cell reruns when that stdout changes. A plain `bash basics.sh` run fills
# CELL too.
echo "produce said: ${CELL[produce]}"
##/ inputs= outputs=

### independent:
# Reads nothing from other cells, so it never reruns on its own.
date +%H:%M:%S
##/ inputs= outputs=
