#!/usr/bin/env bash
# sherry tutorial: terminal cells for interactive programs
#
# A "# %% pty:" cell runs in a terminal. Press run, click the terminal and
# type. Terminal cells never rerun on their own; they turn "stale" when an
# input changes.

# %% cell: config
cell_config() {
# @text GREETING default="hi from the notebook"
export LOG_DIR=${TMPDIR:-/tmp}
}

# %% pty: shell
cell_shell() {
# An interactive shell. Widget values and exported variables such as
# LOG_DIR reach the programs that the cell starts.
echo "$GREETING"
bash -i
}

# %% pty: monitor
cell_monitor() {
# Full-screen programs work too. Quit with q.
top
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
[ -n "${GREETING+set}" ] || GREETING='hi from the notebook'
export GREETING
__sherry_cell config cell_config
__sherry_last=; cell_shell
__sherry_last=; cell_monitor
