#!/usr/bin/env bash
# sherry tutorial: input widgets and the cells that rerun when they change
#
# A "# @type NAME key=value" line declares a widget. The value is exported
# as $NAME to every cell. Changing a widget reruns the cells that read it.

# %% sherry run %%
# run queues a cell; the sherry runners at the end run the queue.
__sherry_order=()
run() { __sherry_order+=("$@"); }

# %% cell inputs:
cell_inputs() {
# @slider   COUNT  min=1 max=20 step=1 default=5 label="How many"
# @number   SCALE  min=0 max=10 step=0.5 default=1.5
# @text     NAME   default="sherry"
# @textarea NOTE   default="multi-line text"
# @option   COLOR  options="red=Red,green=Green,blue=Blue" default=green
# @checkbox LOUD   default=false
echo "COUNT=$COUNT SCALE=$SCALE NAME=$NAME COLOR=$COLOR LOUD=$LOUD"
}
# %% cellend inputs: inputs=COLOR,COUNT,LOUD,NAME,SCALE outputs=

# %% cell uses-count:
cell_uses_count() {
# Reads COUNT: moving the slider reruns this cell.
seq -s ' ' "$COUNT"
}
# %% cellend uses-count: inputs=COUNT outputs=

# %% cell uses-flag:
cell_uses_flag() {
# A checkbox is "true" or "false", so it works as a command.
if $LOUD; then echo "${NAME^^} IN ${COLOR^^}"; else echo "$NAME in $COLOR"; fi
}
# %% cellend uses-flag: inputs=COLOR,LOUD,NAME outputs=

# %% cell derived:
cell_derived() {
# Outputs chain: TOTAL changes when COUNT or SCALE changes, and the next
# cell reruns because it reads TOTAL.
TOTAL=$(echo "$COUNT * $SCALE" | bc)
}
# %% cellend derived: inputs=COUNT,SCALE outputs=TOTAL

# %% cell uses-derived:
cell_uses_derived() {
echo "total: $TOTAL"
}
# %% cellend uses-derived: inputs=TOTAL outputs=

# %% cell picks:
cell_picks() {
# options= takes "value=Label" items. search= adds a search box.
# A multiselect value joins the picked values with commas.
# @toggle      BOLD     default=true label="Bold"
# @radio       SIZE     options="s=Small,m=Medium,l=Large" default=m
# @multiselect TOPPINGS options="cheese=Cheese,ham=Ham,olive=Olives,pepper=Peppers,onion=Onions" default=cheese,olive search=on label="Toppings"
echo "size=$SIZE toppings=$TOPPINGS bold=$BOLD"
}
# %% cellend picks: inputs=BOLD,SIZE,TOPPINGS outputs=

# %% cell choices:
cell_choices() {
FRUITS="apple,pear,plum"
}
# %% cellend choices: inputs= outputs=FRUITS

# %% cell pick:
cell_pick() {
# Attribute values can read variables: FRUITS comes from the cell above.
# Changing FRUITS updates the options and reruns this cell.
# validate= is bash code that checks a new value. A failing exit status
# rejects the value, and the output shows under the widget.
# @option FRUIT  options="$FRUITS" default="${FRUITS%%,*}" label="Fruit"
# @text   AMOUNT label="Amount" placeholder="a whole number" default=1 validate='[[ $AMOUNT =~ ^[0-9]+$ ]] || { echo "$AMOUNT is not a whole number"; false; }'
echo "result: $AMOUNT x $FRUIT"
}
# %% cellend pick: inputs=AMOUNT,FRUIT outputs=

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
[ -n "${BOLD+set}" ] || BOLD=true
export BOLD
[ -n "${SIZE+set}" ] || SIZE=m
export SIZE
[ -n "${TOPPINGS+set}" ] || TOPPINGS=cheese,olive
export TOPPINGS
[ -n "${AMOUNT+set}" ] || AMOUNT=1
export AMOUNT
run inputs
run uses-count
run uses-flag
run derived
run uses-derived
run picks
run choices
run pick

# %% sherry runners %%
declare -A CELL=() 2>/dev/null || true
__sherry_last=
__sherry_queue=()
__sherry_try() {
  local __sherry_fn= __sherry_key= __sherry_kind= __sherry_in= __sherry_cond= __sherry_pre= __sherry_v __sherry_out __sherry_rc
  __sherry_meta "$1" || { printf 'sherry: no cell %s\n' "$1" >&2; return 1; }
  [[ -z $__sherry_pre ]] || eval "$__sherry_pre"
  for __sherry_v in $__sherry_in; do
    [[ -n ${!__sherry_v+set} ]] || { __sherry_wait=1; return 0; }
  done
  if [[ -n $__sherry_cond ]] && ! ( eval "$__sherry_cond" ); then __sherry_last=; return 0; fi
  if [[ $__sherry_kind == pty ]]; then __sherry_last=; "$__sherry_fn"; return; fi
  __sherry_out=$(mktemp) || return
  : "$__sherry_last"; "$__sherry_fn" > >(tee "$__sherry_out"); __sherry_rc=$?
  [[ -z ${!-} ]] || wait "$!" 2>/dev/null
  __sherry_last=$(<"$__sherry_out")
  rm -f "$__sherry_out"
  [[ -z $__sherry_key || ${BASH_VERSINFO[0]} -lt 4 ]] || CELL[$__sherry_key]=$__sherry_last
  return "$__sherry_rc"
}
__sherry_run() {
  local __sherry_rc __sherry_more=1 __sherry_n
  __sherry_wait=
  __sherry_try "$1"; __sherry_rc=$?
  if [[ -n $__sherry_wait ]]; then __sherry_queue+=("$1"); return 0; fi
  while [[ -n $__sherry_more && ${#__sherry_queue[@]} -gt 0 ]]; do
    __sherry_more=
    set -- "${__sherry_queue[@]}"
    __sherry_queue=()
    for __sherry_n; do
      __sherry_wait=
      __sherry_try "$__sherry_n"
      if [[ -n $__sherry_wait ]]; then __sherry_queue+=("$__sherry_n"); else __sherry_more=1; fi
    done
  done
  return "$__sherry_rc"
}
__sherry_end() {
  local __sherry_n __sherry_fn= __sherry_key= __sherry_kind= __sherry_in= __sherry_cond= __sherry_pre= __sherry_v __sherry_miss
  [[ ${#__sherry_queue[@]} -gt 0 ]] || return 0
  for __sherry_n in "${__sherry_queue[@]}"; do
    __sherry_meta "$__sherry_n"
    __sherry_miss=
    for __sherry_v in $__sherry_in; do [[ -n ${!__sherry_v+set} ]] || __sherry_miss+=" $__sherry_v"; done
    printf 'sherry: cell %s waits for%s\n' "$__sherry_n" "$__sherry_miss" >&2
  done
  return 1
}
__sherry_main() {
  local __sherry_n
  for __sherry_n in ${__sherry_order[@]+"${__sherry_order[@]}"}; do __sherry_run "$__sherry_n"; done
  __sherry_end
}
__sherry_meta() {
  case $1 in
    inputs) __sherry_fn=cell_inputs __sherry_key=inputs __sherry_kind=cell __sherry_in='COLOR COUNT LOUD NAME SCALE' __sherry_cond='' __sherry_pre='' ;;
    uses-count) __sherry_fn=cell_uses_count __sherry_key=uses-count __sherry_kind=cell __sherry_in=COUNT __sherry_cond='' __sherry_pre='' ;;
    uses-flag) __sherry_fn=cell_uses_flag __sherry_key=uses-flag __sherry_kind=cell __sherry_in='COLOR LOUD NAME' __sherry_cond='' __sherry_pre='' ;;
    derived) __sherry_fn=cell_derived __sherry_key=derived __sherry_kind=cell __sherry_in='COUNT SCALE' __sherry_cond='' __sherry_pre='' ;;
    uses-derived) __sherry_fn=cell_uses_derived __sherry_key=uses-derived __sherry_kind=cell __sherry_in=TOTAL __sherry_cond='' __sherry_pre='' ;;
    picks) __sherry_fn=cell_picks __sherry_key=picks __sherry_kind=cell __sherry_in='BOLD SIZE TOPPINGS' __sherry_cond='' __sherry_pre='' ;;
    choices) __sherry_fn=cell_choices __sherry_key=choices __sherry_kind=cell __sherry_in='' __sherry_cond='' __sherry_pre='' ;;
    pick) __sherry_fn=cell_pick __sherry_key=pick __sherry_kind=cell __sherry_in='AMOUNT FRUIT' __sherry_cond='' __sherry_pre=$'[ -n "${FRUIT+set}" ] || FRUIT="${FRUITS%%,*}"\nexport FRUIT\n' ;;
    *) return 1 ;;
  esac
}
__sherry_main
