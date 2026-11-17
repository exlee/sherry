# sherry

Edit a bash script as a reactive notebook in the browser.

```sh
sherry edit file.sh        # a missing file is created with one empty cell
sherry play file.sh        # read-only: code hidden, widgets and outputs shown
sherry tutorial             # list the tutorials
sherry tutorial widgets     # open a copy of a tutorial notebook
```

Tutorials: `basics` (cells, setup, outputs), `widgets`, `ui` (forms, links,
HTML), `pty` (terminal cells) and `audience` (tags and conditions). A tutorial is copied to a temporary
directory, or to `-out FILE`, and its cells run on start.

The Play button in `sherry edit` switches between editing and playing. Play
hides the code and the editing tools; widgets, UI elements and outputs stay.
Play also hides anonymous cells: cells without widgets and without output,
such as `A=123`. A cell that failed stays visible.
`sherry play` stays in play mode, refuses saves and runs every cell on
start (`-run=false` turns that off). A cell that waits for an input stops
only itself and the cells that depend on it; the other cells run.

The file stays a plain bash script that `bash file.sh` runs. Comment lines
mark cells and widgets. On save, sherry wraps every cell except setup cells
in a function and writes a `# %% main:` block at the end. The block sets
the widget defaults that the environment does not set, then calls the
cells in order. A cell with a condition runs only when the condition
succeeds. The cells share one shell, so variables flow from cell to cell.

```bash
# %% setup:
set -o pipefail

# %% cell: fetch
cell_fetch() {
# @slider COUNT min=1 max=50 default=10
# @text QUERY default="golang"
RESULTS=$(curl -s "https://api.example.test?q=$QUERY&n=$COUNT")
}

# %% cell: show if [[ -n $RESULTS ]]
cell_show() {
echo "$RESULTS" | jq .
sherry ui form target=https://duckduckgo.com/ q="$QUERY"
}

# %% main:
[ -n "${COUNT+set}" ] || COUNT=10
export COUNT
[ -n "${QUERY+set}" ] || QUERY=golang
export QUERY
cell_fetch
if [[ -n $RESULTS ]]; then cell_show; fi
```

The editor shows the cell bodies without the function lines, and sherry
rewrites the main block on every save. Files without the functions still
load, and the next save converts them. The function name is `cell_` and
the cell name, with other characters than letters, digits and `_` replaced
by `_`.

Inside sherry, a cell also runs as a function call, so `declare` and
`local` make function-local variables in both places. A plain script run
has no `sherry` command, no `$_` from the previous cell and no `CELL`
array; those exist only inside sherry.

## Cells

| Marker | Runs |
| --- | --- |
| `# %% cell: NAME` | in a fresh bash, output shown as text |
| `# %% setup:` | before every cell |
| `# %% pty: NAME` | in a terminal (xterm.js), interactive |

`type=` overrides the prefix: `# %% cell: shell type=pty`.

Every run is a fresh bash process in the notebook directory. Before the
body runs, sherry exports the widget values, sources the setup cells and
restores the variables and functions that earlier cells set. `$_` holds
the stdout of the previous cell, without trailing newlines.

## Tags and conditions

```bash
# %% cell: who
# @select ROLE options=devops,vendor-admin

# %% cell: deploy tags=devops,sre if [[ $ROLE == devops ]]
```

`tags=` is a comma-separated list. The page header has a button per tag.
With tags selected, the page shows only the cells that have a selected tag;
cells without tags always show. The selection is in the URL hash, for
example `#tags=devops`, so a link can carry it.

`if` starts a bash condition that runs to the end of the marker line. The
main block runs the same condition when the file runs as a script. A
quoted `if` stays part of the name or a value. Setup cells take no
condition.

The condition runs before the body, in a subshell, after the widgets, setup
cells and earlier outputs are loaded. It also sees the environment of
sherry (`ROLE=devops sherry play file.sh`). When the condition fails, the
body does not run, the cell is `hidden` and later cells get no outputs
from it. Play mode hides such cells; edit mode dims them. The variables
that the condition reads rerun the cell like any other input. PTY cells
get a check without a body when their inputs change.

## Reactivity

sherry parses each cell into a bash AST (mvdan.cc/sh). A cell's inputs are
the variables it reads before it assigns them, and the commands it calls.

After a run, sherry diffs `declare -p` and `declare -f` snapshots taken
before and after the body. The changed variables, exported variables and
functions are the cell's outputs. They are passed to later cells.

- A widget change reruns the cells that read the widget variable.
- A run that changes an output reruns the later cells that read it.
- A change in the stdout of a cell reruns the next cell when it reads `$_`.
- PTY cells never rerun on their own. They are marked stale instead.

A cell waits while one of its inputs is unset. Before the condition and
the body, sherry checks each input with `declare -p`. An unset input stops
the run, and the cell gets the status `waiting` with the unset names. A
cell that waits has no outputs, so the cells that read its outputs wait
too. Setting the input, for example through a widget, runs the cell.

Reads with a fallback (`${X:-}`, `${X-}`, `${X:=}`, `${X:+}`), reads in
arithmetic and reads inside a function body do not count. A cell that
calls `source`, `.` or `eval` never waits, because that code can set any
variable.

## Widgets

```
# @slider   NAME min=0 max=100 step=1 default=10 label="Text"
# @number   NAME min= max= step= default=
# @text     NAME default=
# @textarea NAME default=
# @select   NAME options=a,b,c default=b
# @checkbox NAME default=false        # value is true or false
```

A widget without `default=` has no value until the user sets it, and the
cells that read it wait. Text inputs without a value send on Enter or
blur only. The saved main block sets only the declared defaults.

## UI from bash

`sherry ui` in a cell shows an element in the cell output:

```sh
sherry ui form [action=get|post] target=URL [mode=tab|fetch] [submit=LABEL] [title=T] NAME=VALUE...
sherry ui link URL [LABEL]
sherry ui html '<b>hi</b>'        # or HTML on standard input
```

`sherry ui text_input` shows a text input and prints the name of a variable
that the editor exports with the typed value, or the default. Read the value
with `${!NAME}` in a later cell. Typing reruns the cells that read the name;
the cell of the input does not rerun. The name is `REF_<name>` with
`name=`, or `REF_<hash of the arguments>`. It is the same outside the
editor, so a script run elsewhere can get the value from the environment.

```sh
RESULT=$(sherry ui text_input [name=N] [label=L] [placeholder=P] [default=D])
echo "${!RESULT}"                     # in a later cell
```

In the editor, `sherry ui` sends elements to the socket in `$SHERRY_SOCKET`
instead of stdout, so elements show up also from inside `$(...)`.

### Output modes

A stdout line `%% output: MODE` sets how the rest of the stdout renders.
The text after the line renders as one block and updates while the cell
runs.

`sherry render MODE [TEXT...]` prints the mode line and then standard
input, or TEXT when the input is empty.

`json` is bounded: a `%% JSONEND` line ends the block and the mode before
it resumes. `sherry render json` prints that line. The other modes stick
until the next `%% output:` line; `sherry render text` switches back.

| Mode | Renders |
| --- | --- |
| `text` | plain terminal text (the default) |
| `markdown` | Markdown, sanitized |
| `html` | HTML in a sandboxed frame |
| `json` | pretty JSON; also one JSON value per line |
| `csv` | a table, the first row as header |

```sh
echo "%% output: markdown"
echo "# Report"
curl -s https://api.github.com/repos/golang/go | sherry render json
sherry render markdown "**done**"
```

Stderr stays plain text. An unknown mode shows an error and keeps text.

The browser sends the form. `mode=tab` (the default) opens the result in a
new tab. `mode=fetch` uses `fetch()` and shows the response inline, which
needs CORS on the target. Use `+name=value` for a field whose name is a
form attribute.

## Themes

`sherry themes` lists the themes. `--theme NAME` sets the default, and the
page has a theme selector. Add or override a theme with a JSON file in
`$(os.UserConfigDir)/sherry/themes/` (macOS:
`~/Library/Application Support/sherry/themes/`). See
`internal/theme/themes/dark.json` for the keys.

## Keyboard shortcuts

The shortcuts are copied from marimo (Mod is Cmd on macOS, Ctrl elsewhere): Mod-Enter runs a cell, Shift-Enter runs it and goes to the next cell, and Mod-Shift-o or Mod-Shift-p adds a cell above or below. Esc in the editor starts command mode, where a, b, c, x and v add, copy, cut and paste cells. Mod-Shift-h or the `?` button lists every shortcut. The table is in `web/src/shortcuts.ts`.

## Development

The frontend bundle in `internal/server/dist` is committed, so `go build`
needs no Node.

```sh
rake web          # typecheck and bundle the frontend
rake build        # build ./sherry
rake test         # unit and property tests (rapid, fast-check)
rake integration  # real bash, PTY and WebSocket tests
rake fuzz         # every fuzz target, 10s each
rake bench        # benchmarks, skipped on high load
rake e2e          # headless Chrome over CDP, saves e2e/out/*.png
rake lint         # golangci-lint (all linters), nilaway, govulncheck
rake check        # all of the above
```
