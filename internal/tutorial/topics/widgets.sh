#!/usr/bin/env bash
# sherry tutorial: input widgets and the cells that rerun when they change
#
# A "# @type NAME key=value" line declares a widget. The value is exported
# as $NAME to every cell. Changing a widget reruns the cells that read it.

# %% cell: inputs
cell_inputs() {
# @slider   COUNT  min=1 max=20 step=1 default=5 label="How many"
# @number   SCALE  min=0 max=10 step=0.5 default=1.5
# @text     NAME   default="sherry"
# @textarea NOTE   default="multi-line text"
# @select   COLOR  options=red,green,blue default=green
# @checkbox LOUD   default=false
echo "COUNT=$COUNT SCALE=$SCALE NAME=$NAME COLOR=$COLOR LOUD=$LOUD"
}

# %% cell: uses-count
cell_uses_count() {
# Reads COUNT: moving the slider reruns this cell.
seq -s ' ' "$COUNT"
}

# %% cell: uses-flag
cell_uses_flag() {
# A checkbox is "true" or "false", so it works as a command.
if $LOUD; then echo "${NAME^^} IN ${COLOR^^}"; else echo "$NAME in $COLOR"; fi
}

# %% cell: derived
cell_derived() {
# Outputs chain: TOTAL changes when COUNT or SCALE changes, and the next
# cell reruns because it reads TOTAL.
TOTAL=$(echo "$COUNT * $SCALE" | bc)
}

# %% cell: uses-derived
cell_uses_derived() {
echo "total: $TOTAL"
}

# %% main:
[ -n "${COUNT+set}" ] || COUNT=5
export COUNT
[ -n "${SCALE+set}" ] || SCALE=1.5
export SCALE
[ -n "${NAME+set}" ] || NAME=sherry
export NAME
[ -n "${NOTE+set}" ] || NOTE='multi-line text'
export NOTE
[ -n "${COLOR+set}" ] || COLOR=green
export COLOR
[ -n "${LOUD+set}" ] || LOUD=false
export LOUD
cell_inputs
cell_uses_count
cell_uses_flag
cell_derived
cell_uses_derived
