#!/usr/bin/env bash
# sherry tutorial: terminal cells for interactive programs
#
# A "### pty NAME:" cell runs in a terminal. Press run, click the terminal and
# type. Terminal cells never rerun on their own; they turn "stale" when an
# input changes.

### config:
[ -n "${GREETING+set}" ] || GREETING='hi from the notebook'
export GREETING
# @text GREETING default="hi from the notebook"
export LOG_DIR=${TMPDIR:-/tmp}
##/ inputs= outputs=LOG_DIR

### pty shell:
if [[ -z ${GREETING+set} ]]; then
  echo 'sherry: cell shell waits for GREETING' >&2
else
# An interactive shell. Widget values and exported variables such as
# LOG_DIR reach the programs that the cell starts.
echo "$GREETING"
bash -i
fi
##/ inputs=GREETING outputs=

### pty monitor:
# Full-screen programs work too. Quit with q.
top
##/ inputs= outputs=
