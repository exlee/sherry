#!/usr/bin/env bash
# sherry tutorial: one notebook for several readers, with tags and conditions
#
# Send one notebook to several people. Each reader picks a role in the first
# cell and sees only the parts for that role. Try `sherry play` on a copy.

# %% sherry run %%
# run queues a cell; the sherry runners at the end run the queue.
__sherry_order=()
run() { __sherry_order+=("$@"); }

# %% cell who:
cell_who() {
# @option ROLE options=devops,vendor-admin,everyone default=everyone label="I am"
echo "%% output: markdown"
echo "# Release runbook"
echo "Pick your role above. Cells for other roles hide."
}
# %% cellend who: inputs= outputs=

# %% cell cluster: tags=devops if=[[ $ROLE == devops || $ROLE == everyone ]]
cell_cluster() {
# "if" starts a bash condition. It sees widgets, the environment and the outputs of
# earlier cells. When it fails, the cell does not run and play mode hides it.
NAMESPACE=release-$(date +%Y%m)
echo "Deploy to namespace $NAMESPACE"
}
# %% cellend cluster: inputs= outputs=NAMESPACE

# %% cell vendor: tags=vendor-admin if=[[ $ROLE == vendor-admin || $ROLE == everyone ]]
cell_vendor() {
sherry render markdown "**Vendor admin:** allow the callback URL for ${NAMESPACE:-the new namespace}."
}
# %% cellend vendor: inputs= outputs=

# %% cell env-only: tags=devops if=[[ -n ${SHERRY_DEBUG:-} ]]
cell_env_only() {
# Shown only when sherry runs with SHERRY_DEBUG set in its environment:
#   SHERRY_DEBUG=1 sherry play runbook.sh
env | sort | head -20
}
# %% cellend env-only: inputs= outputs=

# %% cell 'done':
cell_done() {
# A cell without a condition and tags shows for everyone. The tag buttons in the
# header filter tagged cells; the selection is in the URL (#tags=devops).
echo "Done. Hidden cells set nothing: NAMESPACE=${NAMESPACE:-unset}"
}
# %% cellend 'done': inputs= outputs=

# %% main:
[ -n "${ROLE+set}" ] || ROLE=everyone
export ROLE
run who
run cluster
run vendor
run env-only
run 'done'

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
    who) __sherry_fn=cell_who __sherry_key=who __sherry_kind=cell __sherry_in='' __sherry_cond='' __sherry_pre='' ;;
    cluster) __sherry_fn=cell_cluster __sherry_key=cluster __sherry_kind=cell __sherry_in='' __sherry_cond='[[ $ROLE == devops || $ROLE == everyone ]]' __sherry_pre='' ;;
    vendor) __sherry_fn=cell_vendor __sherry_key=vendor __sherry_kind=cell __sherry_in='' __sherry_cond='[[ $ROLE == vendor-admin || $ROLE == everyone ]]' __sherry_pre='' ;;
    env-only) __sherry_fn=cell_env_only __sherry_key=env-only __sherry_kind=cell __sherry_in='' __sherry_cond='[[ -n ${SHERRY_DEBUG:-} ]]' __sherry_pre='' ;;
    'done') __sherry_fn=cell_done __sherry_key='done' __sherry_kind=cell __sherry_in='' __sherry_cond='' __sherry_pre='' ;;
    *) return 1 ;;
  esac
}
__sherry_main
