# sherry

Edit a bash script as a reactive notebook in the browser.

## Install

Install with Go 1.27.5 or later:

```sh
go install github.com/exlee/sherry@latest
```

Or download a binary for macOS or Linux from the
[releases page](https://github.com/exlee/sherry/releases). For example, on a
Mac with Apple silicon:

```sh
curl -fL https://github.com/exlee/sherry/releases/latest/download/sherry_darwin_arm64.tar.gz | tar -xz sherry
mkdir -p ~/.local/bin && mv sherry ~/.local/bin/
```

The other archives are `sherry_darwin_amd64`, `sherry_linux_amd64` and
`sherry_linux_arm64`.

## Usage

```sh
sherry edit file.sh        # a missing file is created with one empty cell
sherry play file.sh        # read-only: code hidden, widgets and outputs shown
sherry edit file.sh a b    # the cells see a and b as $1 and $2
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

The file stays a plain bash script that `bash file.sh` runs from top to
bottom. A `### NAME:` line opens a cell and a `##/` line closes it. On save,
sherry sorts the cells: setup cells first, then every cell after the cells
that set its inputs or whose `${CELL[name]}` it reads. Without a
dependency the editor order stays. The editor shows the saved order on the
next load.

Around each body, sherry writes plain bash:

- the widget defaults that the environment does not set;
- an `if` that skips the cell when an input is unset (with a message on
  stderr), when no selected tag in `SHERRY_TAGS` matches, or when the
  condition fails;
- a capture of the stdout into `CELL[name]` when a later cell reads
  `${CELL[name]}`, with a `### sherry:` block at the top that declares
  `CELL`.

```bash
#!/usr/bin/env bash

### sherry:
# CELL[name] holds the stdout of a cell that a later cell reads. CELL needs bash 4.
declare -A CELL 2>/dev/null || { echo 'sherry: this script needs bash 4 or later' >&2; exit 1; }

### setup:
set -o pipefail
##/ inputs= outputs=

### fetch: tags=api
[ -n "${COUNT+set}" ] || COUNT=10
export COUNT
[ -n "${QUERY+set}" ] || QUERY=golang
export QUERY
if [[ -z ${SHERRY_TAGS-} || ,$SHERRY_TAGS, == *,api,* ]]; then
__sherry_stdout=$(mktemp)
{
# @slider COUNT min=1 max=50 default=10
# @text QUERY default="golang"
RESULTS=$(curl -s "https://api.example.test?q=$QUERY&n=$COUNT")
echo 42
} > >(tee "$__sherry_stdout"); wait "$!" 2>/dev/null
CELL[fetch]=$(<"$__sherry_stdout")
rm -f "$__sherry_stdout"
fi
##/ inputs=COUNT,QUERY outputs=RESULTS

### show: if=[[ -n $RESULTS ]]
if [[ -z ${RESULTS+set} ]]; then
  echo 'sherry: cell show waits for RESULTS' >&2
elif [[ -n $RESULTS ]]; then
echo "$RESULTS" | jq .
echo "count: ${CELL[fetch]}"
fi
##/ inputs=RESULTS outputs=
```

The editor shows the bodies without the code around them. Load removes that
code only when a save writes the same text again, so hand-written code stays.
A `###` line is a marker only when its first or second word ends with `:`,
so `### Section ###` comments stay comments. A plain cell is `### NAME:`,
the other kinds keep the kind word (`### pty shell:`, `### setup:`), and so
does a cell named after a kind or `sherry` (`### cell setup:`). Files in
the old form (`# %% cell NAME:`, functions, `run` lines and the runners
block) still load, and the next save converts them.

The `##/` line lists the inputs and the outputs of the cell. Inputs are the
variables that the cell reads before it assigns them, without a fallback
(see Reactivity). Outputs come from the last run in sherry when the cell
ran, and else from the analysis: the variables that the cell assigns and
the functions that it defines.

A plain script run has no `sherry` command and no `$_`; both exist only
inside sherry. Inside sherry a cell runs as a function call, so `local` and
`return` work there, but not in a plain run.

## Cells

| Marker | Runs |
| --- | --- |
| `### NAME:` | in a fresh bash, output shown as text |
| `### setup:` | before every cell |
| `### pty NAME:` | in a terminal (xterm.js), interactive |

`type=` overrides the kind: `### shell: type=pty`. New cells get a name such
as `quiet_heron`.

Every run is a fresh bash process in the notebook directory. Before the
body runs, sherry exports the widget values, sources the setup cells and
restores the variables and functions that earlier cells set. `$_` holds
the stdout of the previous cell, without trailing newlines.

`${CELL[name]}` holds the stdout of an earlier cell by name, also without
trailing newlines. A cell without a name uses its ID as the key. Setup
cells and hidden cells have no entry. A change in the stdout of a cell
reruns the later cells that read `CELL`. `CELL` is an associative array,
so it needs bash 4 or later (`--bash`).

`CELL` also works in a plain `bash file.sh` run, through the capture that
save writes. A PTY cell runs without capture, so its stdout stays a terminal
and it leaves no entry.

Words after the file name are the script arguments. Setup cells, conditions,
widget attributes and cell bodies see them as `$1`, `$@` and `$#`. Flags of
sherry go before the file name. Every cell starts with the same arguments:
`shift` or `set --` in a cell does not reach later cells, but in a setup
cell it does.

## Saving

The editor saves shortly after each edit. Changes that another editor makes
to the file show up in the open page. While sherry is stopped, edits stay in
the page, and the page saves them after it reconnects. When a cell changed
both in the page and in the file, the cell shows the version of the file
with the buttons Keep mine and Use the file; until a choice, the file keeps
its version and the cell does not run.

A save through a symbolic link writes the file behind the link.

`z` in command mode and the Undo delete button bring back the cell that was
deleted or cut last, until the page closes.

## Tags and conditions

```bash
### who:
# @option ROLE options=devops,vendor-admin

### deploy: tags=devops,sre if=[[ $ROLE == devops ]]
```

`tags=` is a comma-separated list. The page header has a button per tag.
With tags selected, the page shows only the cells that have a selected tag;
cells without tags always show. The selection is in the URL hash, for
example `#tags=devops`, so a link can carry it. In a plain script run,
`SHERRY_TAGS` selects the tags the same way:
`SHERRY_TAGS=devops,sre bash file.sh` runs the untagged cells and the cells
tagged `devops` or `sre`.

`if=` holds a bash condition that runs to the end of the marker line, so it
needs no quotes. The saved script checks the same condition in the `if`
around the body. A quoted `if=` stays part of a value. Setup cells take no
condition.

The condition runs before the body, in a subshell, after the widgets, setup
cells and earlier outputs are loaded. It also sees the environment of
sherry (`ROLE=devops sherry play file.sh`). When the condition fails, the
body does not run, the cell is `hidden` and later cells get no outputs
from it. The page hides such cells; Show hidden in the gear menu shows them
dimmed. The variables that the condition reads rerun the cell like any other
input. PTY cells get a check without a body when their inputs change.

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
# @number   NAME min= max= step= default= placeholder=
# @text     NAME default= placeholder=
# @textarea NAME default= placeholder=
# @option      NAME options=a,b,c default=b placeholder= search=   # drop-down list
# @radio       NAME options=a,b,c default=b search=                # radio buttons
# @multiselect NAME options=a,b,c default=a,c search=              # checkbox list
# @checkbox    NAME default=false        # value is true or false
# @toggle      NAME default=false        # a switch; value is true or false
```

`options=` takes values, or `value=Label` items:
`options="s=Small,m=Medium,l=Large"`. The widget shows the labels, and the
variable holds the value. `search=` with any value adds a search box that
filters the options. A multiselect value is the picked values joined with
commas, in option order, such as `a,c`; picking nothing gives an empty
value.

Every widget takes `label=` and `validate=`. The widgets show above the
code of the cell.

A widget without `default=` has no value until the user sets it, and the
cells that read it wait. Text inputs without a value send on Enter or
blur only. The saved main block sets only the declared defaults.

An attribute value can read variables: `options="$OPTIONS"`,
`default="${OPTIONS%%,*}"`, `label="Size for $NAME"`. Before the cell runs,
bash expands the value with the setup cells, the earlier outputs, the
widget values and the environment. Until then the widget has no value, and
the cells that read it wait. A change in a variable that an attribute reads
reruns the cell and updates the widget. In the saved script, such a default
is set right before the call of the cell.

`validate=` is bash code that checks a new value before the widget takes
it. The code sees the new value in `$NAME`, runs in the environment of the
cell, and runs again on every change. A non-zero exit status rejects the
value, and the output of the code shows under the widget. Quote the code
with single quotes, so that its variables expand when the check runs:

```
# @text PORT default=8080 validate='[[ $PORT =~ ^[0-9]+$ ]] || { echo "not a number"; false; }'
```

## UI from bash

`sherry ui` in a cell shows an element in the cell output:

```sh
sherry ui form [action=get|post] target=URL [mode=tab|fetch] [submit=LABEL] [title=T] NAME=VALUE...
sherry ui link URL [LABEL]
sherry ui html '<b>hi</b>'        # or HTML on standard input
```

`sherry ui` writes the element to stdout. The element is output only: it
does not set variables and does not rerun cells. Use widgets for input.
An element inside `$(...)` goes to the variable, not to the output.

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

A style line above the first cell marker sets the look of one document:

```bash
#!/usr/bin/env bash
# sherry: theme=light font="Iosevka Aile" mono="Iosevka, monospace" size=15
```

`theme` names a theme, `font` sets the text font, `mono` the code font and
`size` the text size in pixels (code is one pixel smaller). `colors`
overrides colors of the theme with `name=#rrggbb` pairs, split by blanks or
commas: `colors="accent=#ff8800 bg=#101010 term.red=#cc0000"`. Names are the
theme keys; terminal keys take the `term.` prefix. Unknown names and values
that are not hex colors are ignored. Every key is optional. A font value is a comma-separated list. The theme of the style
line wins over the browser choice and `--theme`. In `sherry edit`, the
theme selector writes the theme into the style line and saves the file. In
`sherry play`, the browser keeps the choice.

## Keyboard shortcuts

The shortcuts are copied from marimo (Mod is Cmd on macOS, Ctrl elsewhere): Mod-Enter runs a cell, Shift-Enter runs it and goes to the next cell, and Mod-Shift-o or Mod-Shift-p adds a cell above or below. Esc in the editor starts command mode, where a, b, c, x and v add, copy, cut and paste cells. Mod-Shift-h or the `?` button lists every shortcut. The table is in `web/src/shortcuts.ts`.

## Development

The frontend bundle in `internal/server/dist` is committed, so `go build`
needs no Node.

```sh
task web          # typecheck and bundle the frontend
task build        # build ./sherry
task install:local # build, then copy sherry to ~/.local/bin
task test         # unit and property tests (rapid, fast-check)
task integration  # real bash, PTY and WebSocket tests
task fuzz         # every fuzz target, 10s each
task bench        # benchmarks, skipped on high load
task e2e          # headless Chrome over CDP, saves e2e/out/*.png
task lint         # golangci-lint (all linters), nilaway, govulncheck
task check        # all of the above
```

## Languages

The editor picks its language from the browser (`navigator.languages`). The
command line and the server messages pick theirs from `LANGUAGE`, `LC_ALL`,
`LC_MESSAGES` and `LANG`, as gettext does. English is the only language so
far. A message that a language leaves out shows in English.

To add a language, add a catalog: `web/src/i18n.ts` (an object in `LOCALES`)
for the editor and `internal/i18n/locales/TAG.json` for the command line. The
tests check that every key exists in English and keeps the placeholders of
the English message.
