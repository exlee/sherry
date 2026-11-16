#!/usr/bin/env bash
# sherry tutorial: input widgets and the cells that rerun when they change
#
# A "# @type NAME key=value" line declares a widget. The value is exported
# as $NAME to every cell. Changing a widget reruns the cells that read it.

# %% cell: inputs
# @slider   COUNT  min=1 max=20 step=1 default=5 label="How many"
# @number   SCALE  min=0 max=10 step=0.5 default=1.5
# @text     NAME   default="sherry"
# @textarea NOTE   default="multi-line text"
# @select   COLOR  options=red,green,blue default=green
# @checkbox LOUD   default=false
echo "COUNT=$COUNT SCALE=$SCALE NAME=$NAME COLOR=$COLOR LOUD=$LOUD"

# %% cell: uses-count
# Reads COUNT: moving the slider reruns this cell.
seq -s ' ' "$COUNT"

# %% cell: uses-flag
# A checkbox is "true" or "false", so it works as a command.
if $LOUD; then echo "${NAME^^} IN ${COLOR^^}"; else echo "$NAME in $COLOR"; fi

# %% cell: derived
# Outputs chain: TOTAL changes when COUNT or SCALE changes, and the next
# cell reruns because it reads TOTAL.
TOTAL=$(echo "$COUNT * $SCALE" | bc)

# %% cell: uses-derived
echo "total: $TOTAL"
