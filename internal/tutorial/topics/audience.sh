#!/usr/bin/env bash
# sherry tutorial: one notebook for several readers, with tags and conditions
#
# Send one notebook to several people. Each reader picks a role in the first
# cell and sees only the parts for that role. Try `sherry play` on a copy.

# %% cell: who
cell_who() {
# @option ROLE options=devops,vendor-admin,everyone default=everyone label="I am"
echo "%% output: markdown"
echo "# Release runbook"
echo "Pick your role above. Cells for other roles hide."
}

# %% cell: cluster tags=devops if [[ $ROLE == devops || $ROLE == everyone ]]
cell_cluster() {
# "if" starts a bash condition. It sees widgets, the environment and the outputs of
# earlier cells. When it fails, the cell does not run and play mode hides it.
NAMESPACE=release-$(date +%Y%m)
echo "Deploy to namespace $NAMESPACE"
}

# %% cell: vendor tags=vendor-admin if [[ $ROLE == vendor-admin || $ROLE == everyone ]]
cell_vendor() {
sherry render markdown "**Vendor admin:** allow the callback URL for ${NAMESPACE:-the new namespace}."
}

# %% cell: env-only tags=devops if [[ -n ${SHERRY_DEBUG:-} ]]
cell_env_only() {
# Shown only when sherry runs with SHERRY_DEBUG set in its environment:
#   SHERRY_DEBUG=1 sherry play runbook.sh
env | sort | head -20
}

# %% cell: done
cell_done() {
# A cell without a condition and tags shows for everyone. The tag buttons in the
# header filter tagged cells; the selection is in the URL (#tags=devops).
echo "Done. Hidden cells set nothing: NAMESPACE=${NAMESPACE:-unset}"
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
[ -n "${ROLE+set}" ] || ROLE=everyone
export ROLE
__sherry_cell who cell_who
if [[ $ROLE == devops || $ROLE == everyone ]]; then __sherry_cell cluster cell_cluster; else __sherry_last=; fi
if [[ $ROLE == vendor-admin || $ROLE == everyone ]]; then __sherry_cell vendor cell_vendor; else __sherry_last=; fi
if [[ -n ${SHERRY_DEBUG:-} ]]; then __sherry_cell env-only cell_env_only; else __sherry_last=; fi
__sherry_cell 'done' cell_done
