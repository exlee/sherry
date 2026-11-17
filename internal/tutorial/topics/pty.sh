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
[ -n "${GREETING+set}" ] || GREETING='hi from the notebook'
export GREETING
cell_config
cell_shell
cell_monitor
