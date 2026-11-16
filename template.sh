#!/usr/bin/env bash
# A sherry notebook. Every "# %%" line starts a cell.
# Widgets are "# @" lines. Cells rerun when a widget or variable they read changes.

# %% setup:
# The setup cell runs before every cell.
set -o pipefail

# %% cell: inputs
# @slider COUNT min=1 max=20 default=5 label="How many"
# @text QUERY default="bash notebook"
# @select ENGINE options=ddg,wikipedia
echo "COUNT=$COUNT QUERY=$QUERY ENGINE=$ENGINE"
WORDS=$(seq "$COUNT" | tr '\n' ' ')

# %% cell: uses-outputs
# WORDS comes from the cell above. Move the slider: this cell reruns.
echo "words: $WORDS"

# %% cell: search
case $ENGINE in
  ddg) sherry ui form target=https://duckduckgo.com/ submit=Search q="$QUERY" ;;
  wikipedia) sherry ui form target=https://en.wikipedia.org/w/index.php submit=Search search="$QUERY" ;;
esac

# %% pty: shell
# A terminal cell. Press run, then type.
bash -i
