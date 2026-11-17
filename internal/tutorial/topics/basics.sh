#!/usr/bin/env bash
# sherry tutorial: cells, the setup cell and how outputs flow between cells
#
# Every "# %%" line starts a cell. Each cell runs in a fresh bash process.
# Variables, exports and functions that a cell sets are passed to the cells
# below it. The chips above each editor show what a cell reads and sets.

# %% sherry run %%
# run queues a cell; the sherry runners at the end run the queue.
__sherry_order=()
run() { __sherry_order+=("$@"); }

# %% setup:
# The setup cell runs before every cell. Put shared options here.
set -o pipefail

# %% cell produce:
cell_produce() {
# This cell sets a variable, exports one and defines a function.
GREETING="hello"
export TARGET="world"
shout() { echo "${1^^}!"; }
echo "produced GREETING, TARGET and shout()"
}
# %% cellend produce: inputs= outputs=GREETING,TARGET,shout

# %% cell consume:
cell_consume() {
# This cell reads what the cell above set. Edit GREETING above and run
# "produce" again: this cell reruns because its input changed.
shout "$GREETING $TARGET"
}
# %% cellend consume: inputs=GREETING,TARGET outputs=

# %% cell quote:
cell_quote() {
# ${CELL[name]} holds the stdout of an earlier cell. Rerun "produce": this
# cell reruns when that stdout changes. A plain `bash basics.sh` run fills
# CELL too.
echo "produce said: ${CELL[produce]}"
}
# %% cellend quote: inputs= outputs=

# %% cell independent:
cell_independent() {
# Reads nothing from other cells, so it never reruns on its own.
date +%H:%M:%S
}
# %% cellend independent: inputs= outputs=

# %% main:
run produce
run consume
run quote
run independent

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
    produce) __sherry_fn=cell_produce __sherry_key=produce __sherry_kind=cell __sherry_in='' __sherry_cond='' __sherry_pre='' ;;
    consume) __sherry_fn=cell_consume __sherry_key=consume __sherry_kind=cell __sherry_in='GREETING TARGET' __sherry_cond='' __sherry_pre='' ;;
    quote) __sherry_fn=cell_quote __sherry_key=quote __sherry_kind=cell __sherry_in='' __sherry_cond='' __sherry_pre='' ;;
    independent) __sherry_fn=cell_independent __sherry_key=independent __sherry_kind=cell __sherry_in='' __sherry_cond='' __sherry_pre='' ;;
    *) return 1 ;;
  esac
}
__sherry_main
