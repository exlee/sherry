#!/usr/bin/env bash
# sherry tutorial: one notebook for several readers, with tags and conditions
#
# Send one notebook to several people. Each reader picks a role in the first
# cell and sees only the parts for that role. Try `sherry play` on a copy.

# %% cell: who
cell_who() {
# @select ROLE options=devops,vendor-admin,everyone default=everyone label="I am"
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
[ -n "${ROLE+set}" ] || ROLE=everyone
export ROLE
cell_who
if [[ $ROLE == devops || $ROLE == everyone ]]; then cell_cluster; fi
if [[ $ROLE == vendor-admin || $ROLE == everyone ]]; then cell_vendor; fi
if [[ -n ${SHERRY_DEBUG:-} ]]; then cell_env_only; fi
cell_done
