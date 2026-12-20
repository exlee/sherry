# sherry

Edit a bash script as a reactive notebook in the browser.

## Install

With Go 1.27.5 or later:

```sh
go install github.com/exlee/sherry@latest
```

Or get a macOS or Linux binary from the
[releases page](https://github.com/exlee/sherry/releases). On a Mac with Apple
silicon:

```sh
curl -fL https://github.com/exlee/sherry/releases/latest/download/sherry_darwin_arm64.tar.gz | tar -xz sherry
mkdir -p ~/.local/bin && mv sherry ~/.local/bin/
```

## Usage

```sh
sherry edit file.sh        # creates the file if it is missing
sherry play file.sh        # read-only: hides the code, runs every cell on start
sherry edit file.sh a b    # cells see a and b as $1 and $2
sherry tutorial            # lists the tutorials
sherry tutorial widgets    # opens a copy of a tutorial
```

Flags go before the file name. `sherry play -run=false` doesn't run the cells
on start.

## Cells

The file stays a plain script, and `bash file.sh` runs it from top to bottom.

```bash
### fetch:
# @slider COUNT min=1 max=50 default=10
RESULTS=$(curl -s "https://api.example.test?n=$COUNT")
##/

### show: if=[[ -n $RESULTS ]]
echo "$RESULTS" | jq .
##/
```

| Marker | Runs |
| --- | --- |
| `### NAME:` | in a fresh bash |
| `### setup:` | before every cell |
| `### pty NAME:` | in an interactive terminal |

- sherry saves after each edit. It puts setup cells first, and puts each cell
  after the cells that it depends on.
- On save, sherry adds bash around the cells for defaults, tags and conditions.
  The editor hides that code.
- Cells share variables and functions.
- `$_` holds the stdout of the previous cell. It only works inside sherry, and
  so does the `sherry` command.
- `${CELL[name]}` holds the stdout of an earlier cell. It needs bash 4 or later
  (`--bash` picks the bash). Setup, hidden and PTY cells have no entry.
- `local` and `return` at the top of a cell only work inside sherry.
- If a cell changed both in the page and in the file, you pick Keep mine or Use
  the file. The cell doesn't run until you pick.

## Reactivity

- A cell reruns when a variable that it reads changes. The same goes for `$_`
  and `CELL`.
- A cell waits while a variable that it reads is unset. Reads with a fallback,
  such as `${X:-}`, don't count. Neither do reads in arithmetic or in functions.
- A cell that calls `source`, `.` or `eval` never waits.
- PTY cells don't rerun on their own. sherry marks them as stale.

## Tags and conditions

```bash
### deploy: tags=devops,sre if=[[ $ROLE == devops ]]
```

- `tags=` is a comma-separated list. Pick tags in the page header, in the URL
  (`#tags=devops`) or in a plain run (`SHERRY_TAGS=devops,sre bash file.sh`).
  Cells without tags always show and run.
- `if=` takes a bash condition without quotes, up to the end of the line. If it
  fails, sherry skips the cell and hides it. Setup cells can't have one.

## Widgets

```
# @slider      NAME min=0 max=100 step=1 default=10
# @number      NAME min= max= step= default= placeholder=
# @text        NAME default= placeholder=
# @textarea    NAME default= placeholder=
# @option      NAME options=a,b,c default=b placeholder= search=   # drop-down list
# @radio       NAME options=a,b,c default=b search=
# @multiselect NAME options=a,b,c default=a,c search=              # value: a,c
# @checkbox    NAME default=false                                  # true or false
# @toggle      NAME default=false                                  # true or false
```

- Every widget takes `label=` and `validate=`.
- `options="s=Small,m=Medium"` shows the labels and stores the values.
- `search=` with any value adds a search box.
- Without `default=`, the cells that read the widget wait until you set it.
- Attributes can read variables: `options="$OPTIONS"`.
- `validate=` is bash code in single quotes. If it fails, sherry rejects the
  value and shows the output of the code:

```
# @text PORT default=8080 validate='[[ $PORT =~ ^[0-9]+$ ]] || { echo "not a number"; false; }'
```

## Output

```sh
sherry ui form [action=get|post] target=URL [mode=tab|fetch] [submit=LABEL] [title=T] NAME=VALUE...
sherry ui link URL [LABEL]
sherry ui html '<b>hi</b>'        # or HTML on stdin
sherry render MODE [TEXT...]      # or text on stdin
```

A form opens its result in a new tab. `mode=fetch` shows it inline and needs
CORS on the target. Write `+name=value` if a field has the name of a form
attribute.

The render modes are `text`, `markdown`, `html` (in a sandboxed frame), `json`
(also one value per line) and `csv`. `json` ends with its input. The other modes
stay on until you switch, for example with `sherry render text`.
`echo "%% output: MODE"` also switches the mode.

## Themes

`sherry themes` lists the themes and `--theme NAME` sets the default. Put your
own in `~/Library/Application Support/sherry/themes/` on macOS, or in
`~/.config/sherry/themes/` on Linux. Start from
[`dark.json`](internal/theme/themes/dark.json).

To style one file, add a line above the first cell. Every key is optional:

```bash
# sherry: theme=light font="Iosevka Aile" mono="Iosevka, monospace" size=15 colors="accent=#ff8800 term.red=#cc0000"
```

## Keyboard shortcuts

Mod is Cmd on macOS and Ctrl elsewhere.

| Keys | Action |
| --- | --- |
| Mod-Enter | run the cell |
| Shift-Enter | run the cell and go to the next one |
| Mod-Shift-o, Mod-Shift-p | add a cell above, below |
| Esc, then a, b | add a cell above, below |
| Esc, then c, x, v | copy, cut, paste the cell |
| Esc, then z | bring back the last deleted cell |
| Mod-Shift-h | list every shortcut |

## Development

`internal/server/dist` is committed, so `go build` needs no Node.

```sh
task build          # build ./sherry
task install:local  # build and copy to ~/.local/bin
task web            # typecheck and bundle the frontend
task test           # unit and property tests
task check          # every test, benchmark and linter
```

To add a language, add a catalog to `web/src/i18n.ts` for the editor and to
`internal/i18n/locales/TAG.json` for the command line.
