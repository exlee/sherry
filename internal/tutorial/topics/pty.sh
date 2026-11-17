#!/usr/bin/env bash
# sherry tutorial: terminal cells for interactive programs
#
# A "# %% pty:" cell runs in a terminal. Press run, click the terminal and
# type. Terminal cells never rerun on their own; they turn "stale" when an
# input changes.

# %% sherry run %%
# run queues a cell; the sherry runners at the end run the queue.
__sherry_order=()
run() { __sherry_order+=("$@"); }

# %% cell config:
cell_config() {
# @text GREETING default="hi from the notebook"
export LOG_DIR=${TMPDIR:-/tmp}
}
# %% cellend config: inputs= outputs=LOG_DIR

# %% pty shell:
cell_shell() {
# An interactive shell. Widget values and exported variables such as
# LOG_DIR reach the programs that the cell starts.
echo "$GREETING"
bash -i
}
# %% cellend shell: inputs=GREETING outputs=

# %% pty monitor:
cell_monitor() {
# Full-screen programs work too. Quit with q.
top
}
# %% cellend monitor: inputs= outputs=

# %% main:
[ -n "${GREETING+set}" ] || GREETING='hi from the notebook'
export GREETING
run config
run shell
run monitor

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
    config) __sherry_fn=cell_config __sherry_key=config __sherry_kind=cell __sherry_in='' __sherry_cond='' __sherry_pre='' ;;
    shell) __sherry_fn=cell_shell __sherry_key=shell __sherry_kind=pty __sherry_in=GREETING __sherry_cond='' __sherry_pre='' ;;
    monitor) __sherry_fn=cell_monitor __sherry_key=monitor __sherry_kind=pty __sherry_in='' __sherry_cond='' __sherry_pre='' ;;
    *) return 1 ;;
  esac
}
__sherry_main
