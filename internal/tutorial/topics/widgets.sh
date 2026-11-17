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
# @option   COLOR  options="red=Red,green=Green,blue=Blue" default=green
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

# %% cell: picks
cell_picks() {
# options= takes "value=Label" items. search= adds a search box.
# A multiselect value joins the picked values with commas.
# @toggle      BOLD     default=true label="Bold"
# @radio       SIZE     options="s=Small,m=Medium,l=Large" default=m
# @multiselect TOPPINGS options="cheese=Cheese,ham=Ham,olive=Olives,pepper=Peppers,onion=Onions" default=cheese,olive search=on label="Toppings"
echo "size=$SIZE toppings=$TOPPINGS bold=$BOLD"
}

# %% cell: choices
cell_choices() {
FRUITS="apple,pear,plum"
}

# %% cell: pick
cell_pick() {
# Attribute values can read variables: FRUITS comes from the cell above.
# Changing FRUITS updates the options and reruns this cell.
# validate= is bash code that checks a new value. A failing exit status
# rejects the value, and the output shows under the widget.
# @option FRUIT  options="$FRUITS" default="${FRUITS%%,*}" label="Fruit"
# @text   AMOUNT label="Amount" placeholder="a whole number" default=1 validate='[[ $AMOUNT =~ ^[0-9]+$ ]] || { echo "$AMOUNT is not a whole number"; false; }'
echo "result: $AMOUNT x $FRUIT"
}

# %% main:
declare -A CELL=() 2>/dev/null || true
__sherry_last=
__sherry_cell() {
  local __sherry_out __sherry_rc
  __sherry_out=$(mktemp) || return
  : "$__sherry_last"; "$2" > >(tee "$__sherry_out"); __sherry_rc=$?
  [[ -z ${!-} ]] || wait "$!" 2>/dev/null
  __sherry_last=$(<"$__sherry_out")
  rm -f "$__sherry_out"
  [[ -z $1 || ${BASH_VERSINFO[0]} -lt 4 ]] || CELL[$1]=$__sherry_last
  return "$__sherry_rc"
}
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
[ -n "${BOLD+set}" ] || BOLD=true
export BOLD
[ -n "${SIZE+set}" ] || SIZE=m
export SIZE
[ -n "${TOPPINGS+set}" ] || TOPPINGS=cheese,olive
export TOPPINGS
[ -n "${AMOUNT+set}" ] || AMOUNT=1
export AMOUNT
__sherry_cell inputs cell_inputs
__sherry_cell uses-count cell_uses_count
__sherry_cell uses-flag cell_uses_flag
__sherry_cell derived cell_derived
__sherry_cell uses-derived cell_uses_derived
__sherry_cell picks cell_picks
__sherry_cell choices cell_choices
[ -n "${FRUIT+set}" ] || FRUIT="${FRUITS%%,*}"
export FRUIT
__sherry_cell pick cell_pick
