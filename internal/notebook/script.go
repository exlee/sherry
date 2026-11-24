package notebook

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"axk.sh/sherry/internal/runner"
	"axk.sh/sherry/internal/shellast"
	"axk.sh/sherry/internal/words"
)

// On disk, every cell with a marker except setup cells is a bash function
// followed by a cellend marker with the inputs and outputs of the cell. A
// generated main block lists the cells in file order with run, which the
// start block defines to only queue the cell. The runners block at the end
// holds every sherry helper and runs the queue.
// The file then runs as a plain script: conditions decide which cells run,
// and the cells share one shell, so variables flow from cell to cell.
//
//	# %% cell deploy: if=[[ $ROLE == devops ]]
//	cell_deploy() {
//	kubectl apply -f "$MANIFEST"
//	}
//	# %% cellend deploy: inputs=MANIFEST outputs=
//
//	# %% main:
//	run deploy
//
//	# %% sherry runners %%
//	...
//
// Load removes the wrappers, the cellend markers, the main block and both
// sherry blocks; Save writes them again.

// MainMarker opens the generated main block.
const MainMarker = MarkerPrefix + " main:"

// EndKind is the kind word of the marker that closes a cell.
const EndKind = "cellend"

// Attributes of the cellend marker. Both are comma-separated names.
const (
	InputsAttr  = "inputs"
	OutputsAttr = "outputs"
)

// FuncPrefix starts the function name of every cell.
const FuncPrefix = "cell_"

// RunFunc queues a cell by name. The main block calls it; the runners
// block at the end runs the queued cells.
const RunFunc = "run"

// HelperPrefix starts the names of the sherry helpers in the saved script.
const HelperPrefix = "__sherry_"

// StartMarker opens the block at the start of the saved script that defines
// RunFunc. RunnersMarker opens the block at the end with the sherry helpers.
const (
	StartMarker   = MarkerPrefix + " sherry run %%"
	RunnersMarker = MarkerPrefix + " sherry runners %%"
)

// startBody defines RunFunc, which only queues the cell, because the
// helpers that run it are defined at the end.
const startBody = "# run queues a cell; the sherry runners at the end run the queue.\n" +
	orderVar + "=()\n" + RunFunc + "() { " + orderVar + "+=(\"$@\"); }\n"

// lastName is $_, which sherry sets to the stdout of the previous cell.
const lastName = "_"

// Names of the main block helpers. metaFunc sets the __sherry_ locals of
// tryFunc for one cell; tryFunc runs a cell or sets waitVar; endFunc
// reports the cells that still wait.
const (
	lastVar  = HelperPrefix + "last"
	waitVar  = HelperPrefix + "wait"
	queueVar = HelperPrefix + "queue"
	orderVar = HelperPrefix + "order"
	metaFunc = HelperPrefix + "meta"
	tryFunc  = HelperPrefix + "try"
	runFunc  = HelperPrefix + "run"
	endFunc  = HelperPrefix + "end"
	mainFunc = HelperPrefix + "main"
)

// runnersPrelude starts the runners block.
//
// runFunc runs a cell when every input is set and its condition passes. It
// sets $_ to the stdout of the previous cell, tees the stdout of the cell to
// a file and stores the stdout in CELL[name], as sherry does. A cell with
// an unset input goes to the queue; after every cell that ran, the queue is
// retried until no queued cell can run. A failed condition clears $_. A PTY
// cell runs without capture, so its stdout stays a terminal. A cell without
// a name sets only $_. Bash 3 has no associative arrays, so there only $_
// works. A widget default with an expression is set right before the
// cell, from __sherry_pre. The process substitution keeps the cell in the main shell, so the
// variables of the cell stay set. The helpers keep their state in __sherry_
// names, because a cell function sees the locals of its caller.
// With tags in TagsEnv, a cell with tags runs only when one of them is
// selected, as on the page; a skipped cell clears $_ like a failed condition.
//
//nolint:dupword // Bash closes an if with fi and a loop with done.
const runnersPrelude = `declare -A CELL=() 2>/dev/null || true
` + lastVar + `=
` + queueVar + `=()
` + tryFunc + `() {
  local __sherry_fn= __sherry_key= __sherry_kind= __sherry_in= __sherry_cond= __sherry_pre= __sherry_tags=
  local __sherry_v __sherry_out __sherry_rc
  ` + metaFunc + ` "$1" || { printf 'sherry: no cell %s\n' "$1" >&2; return 1; }
  if [[ -n ${` + TagsEnv + `-} && -n $__sherry_tags ]]; then
    for __sherry_v in ${` + TagsEnv + `//,/ }; do [[ $__sherry_tags == *,"$__sherry_v",* ]] && break; done
    [[ $__sherry_tags == *,"$__sherry_v",* ]] || { ` + lastVar + `=; return 0; }
  fi
  [[ -z $__sherry_pre ]] || eval "$__sherry_pre"
  for __sherry_v in $__sherry_in; do
    [[ -n ${!__sherry_v+set} ]] || { ` + waitVar + `=1; return 0; }
  done
  if [[ -n $__sherry_cond ]] && ! ( eval "$__sherry_cond" ); then ` + lastVar + `=; return 0; fi
  if [[ $__sherry_kind == pty ]]; then ` + lastVar + `=; "$__sherry_fn"; return; fi
  __sherry_out=$(mktemp) || return
  : "$` + lastVar + `"; "$__sherry_fn" > >(tee "$__sherry_out"); __sherry_rc=$?
  [[ -z ${!-} ]] || wait "$!" 2>/dev/null
  ` + lastVar + `=$(<"$__sherry_out")
  rm -f "$__sherry_out"
  [[ -z $__sherry_key || ${BASH_VERSINFO[0]} -lt 4 ]] || CELL[$__sherry_key]=$` + lastVar + `
  return "$__sherry_rc"
}
` + runFunc + `() {
  local __sherry_rc __sherry_more=1 __sherry_n
  ` + waitVar + `=
  ` + tryFunc + ` "$1"; __sherry_rc=$?
  if [[ -n $` + waitVar + ` ]]; then ` + queueVar + `+=("$1"); return 0; fi
  while [[ -n $__sherry_more && ${#` + queueVar + `[@]} -gt 0 ]]; do
    __sherry_more=
    set -- "${` + queueVar + `[@]}"
    ` + queueVar + `=()
    for __sherry_n; do
      ` + waitVar + `=
      ` + tryFunc + ` "$__sherry_n"
      if [[ -n $` + waitVar + ` ]]; then ` + queueVar + `+=("$__sherry_n"); else __sherry_more=1; fi
    done
  done
  return "$__sherry_rc"
}
` + endFunc + `() {
  local __sherry_fn= __sherry_key= __sherry_kind= __sherry_in= __sherry_cond= __sherry_pre= __sherry_tags=
  local __sherry_n __sherry_v __sherry_miss
  [[ ${#` + queueVar + `[@]} -gt 0 ]] || return 0
  for __sherry_n in "${` + queueVar + `[@]}"; do
    ` + metaFunc + ` "$__sherry_n"
    __sherry_miss=
    for __sherry_v in $__sherry_in; do [[ -n ${!__sherry_v+set} ]] || __sherry_miss+=" $__sherry_v"; done
    printf 'sherry: cell %s waits for%s\n' "$__sherry_n" "$__sherry_miss" >&2
  done
  return 1
}
` + mainFunc + `() {
  local __sherry_n
  for __sherry_n in ${` + orderVar + `[@]+"${` + orderVar + `[@]}"}; do ` + runFunc + ` "$__sherry_n"; done
  ` + endFunc + `
}
`

// emptyBody keeps the function of a cell without statements valid bash.
const emptyBody = ":\n"

var (
	openRe    = regexp.MustCompile(`^` + FuncPrefix + `[A-Za-z0-9_]*\(\) \{\n`)
	nonFuncRe = regexp.MustCompile(`[^A-Za-z0-9_]+`)
)

// IsMain reports whether marker opens the generated main block.
func IsMain(marker string) bool {
	return strings.TrimRight(marker, "\r\n") == MainMarker
}

// IsStart reports whether marker opens the start block.
func IsStart(marker string) bool {
	return strings.TrimRight(marker, "\r\n") == StartMarker
}

// IsRunners reports whether marker opens the runners block.
func IsRunners(marker string) bool {
	return strings.TrimRight(marker, "\r\n") == RunnersMarker
}

// End is the parsed cellend marker.
type End struct {
	Name    string
	Inputs  []string
	Outputs []string
}

// ParseEnd parses a cellend marker. ok is false for every other line.
func ParseEnd(marker string) (End, bool) {
	match := markerRe.FindStringSubmatch(strings.TrimRight(marker, "\r\n"))
	if match == nil {
		return End{}, false
	}

	list, err := words.Split(match[1])
	if err != nil || len(list) == 0 {
		return End{}, false
	}

	end := End{}

	switch {
	case list[0] == EndKind+":":
		list = list[1:]
	case list[0] == EndKind && len(list) > 1 && strings.HasSuffix(list[1], ":"):
		end.Name = strings.TrimSuffix(list[1], ":")
		list = list[2:]
	default:
		return End{}, false
	}

	for _, word := range list {
		key, value, ok := words.KeyValue(word)
		if !ok {
			continue
		}

		switch key {
		case InputsAttr:
			end.Inputs = splitNames(value)
		case OutputsAttr:
			end.Outputs = splitNames(value)
		}
	}

	return end, true
}

func splitNames(value string) []string {
	return slices.DeleteFunc(strings.Split(value, ","), func(name string) bool { return name == "" })
}

// formatEnd writes the cellend marker of a cell with a trailing newline.
func formatEnd(name string, inputs, outputs []string) (string, error) {
	head, err := markerHead(EndKind, name)
	if err != nil {
		return "", err
	}

	return head + " " + InputsAttr + "=" + strings.Join(inputs, ",") +
		" " + OutputsAttr + "=" + strings.Join(outputs, ",") + "\n", nil
}

// wrapped reports whether a cell with this marker is a function on disk.
func wrapped(marker string) bool {
	if marker == "" || IsMain(marker) {
		return false
	}

	header, err := ParseMarker(marker)

	return err == nil && header.Kind != KindSetup
}

// FuncName returns the function name of a cell; index makes unnamed cells
// unique.
func FuncName(name string, index int) string {
	base := strings.Trim(nonFuncRe.ReplaceAllString(name, "_"), "_")
	if base == "" {
		base = strconv.Itoa(index)
	}

	return FuncPrefix + base
}

// Load parses notebook source and returns the cells as the editor shows
// them: without function wrappers, cellend markers and the main block.
// Text after a cellend marker stays with the cell before it.
func Load(src string) []Cell {
	raw := Parse(src)
	cells := make([]Cell, 0, len(raw))

	for _, cell := range raw {
		if IsMain(cell.Marker) || IsStart(cell.Marker) || IsRunners(cell.Marker) {
			continue
		}

		if _, ok := ParseEnd(cell.Marker); ok {
			if strings.TrimSpace(cell.Body) != "" && len(cells) > 0 {
				cells[len(cells)-1].Body = Canonical(cells[len(cells)-1].Body) + cell.Body
			}

			continue
		}

		if wrapped(cell.Marker) {
			cell.Body = unwrap(cell.Body)
		}

		cells = append(cells, cell)
	}

	return cells
}

// unwrap returns the function body, or body itself when it is not a
// wrapper that Save wrote.
func unwrap(body string) string {
	open := openRe.FindString(body)
	if open == "" {
		return body
	}

	inner := strings.TrimRight(body[len(open):], " \t\r\n")

	inner, ok := strings.CutSuffix(inner, "}")
	if !ok || (inner != "" && !strings.HasSuffix(inner, "\n")) {
		return body
	}

	return strings.TrimSuffix(inner, emptyBody)
}

// Canonical is the body that Load returns after Save: trailing blank lines
// are dropped and a non-empty body ends with a newline.
func Canonical(body string) string {
	body = strings.TrimRight(body, " \t\r\n")
	if body == "" {
		return ""
	}

	return body + "\n"
}

// Inputs returns the names that a cell needs set before it runs: the
// required reads of the body without $_ and CELL, which sherry and the main
// block always provide.
func Inputs(analysis shellast.Analysis) []string {
	return slices.DeleteFunc(slices.Clone(analysis.Required), func(name string) bool {
		return name == lastName || name == runner.CellVar
	})
}

// Outputs returns the variables and functions that the body of a cell
// assigns or defines, sorted.
func Outputs(analysis shellast.Analysis) []string {
	names := slices.Concat(analysis.Assigns, analysis.Functions)
	names = slices.DeleteFunc(names, func(name string) bool { return name == lastName })
	slices.Sort(names)

	return slices.Compact(names)
}

// Save writes cells as a runnable script. Bodies are wrapped in functions
// and closed by cellend markers, markers are written in the current form,
// and the main block sets the widget defaults and runs the cells. The
// cellend markers carry the outputs from the analysis.
func Save(cells []Cell) (string, error) {
	return SaveOutputs(cells, nil)
}

// SaveOutputs is Save with the outputs of the last run of a cell, by cell
// index. They replace the outputs from the analysis in the cellend marker.
func SaveOutputs(cells []Cell, runs map[int][]string) (string, error) {
	out := make([]Cell, 0, len(cells)+1)
	funcs := map[string]bool{}
	ids := map[string]bool{}

	var widgets, calls, metas strings.Builder

	seen := map[string]bool{}

	for index, cell := range cells {
		late, err := widgetDefaults(cell.Body, seen, &widgets)
		if err != nil {
			return "", err
		}

		if !wrapped(cell.Marker) {
			widgets.WriteString(late)

			if header, err := ParseMarker(cell.Marker); err == nil && cell.Marker != "" && !IsMain(cell.Marker) {
				if marker, err := FormatMarker(header); err == nil {
					cell.Marker = marker
				}
			}

			out = append(out, Cell{Marker: cell.Marker, Body: cell.Body})

			continue
		}

		outputs, ran := runs[index]

		wrappedCell, meta, call, err := wrapCell(cell, index, outputs, ran, late, funcs, ids)
		if err != nil {
			return "", err
		}

		out = append(out, wrappedCell)

		metas.WriteString(meta)
		calls.WriteString(call)
	}

	start := 0
	if len(out) > 0 && out[0].Marker == "" {
		start = 1
	}

	out = slices.Insert(out, start, Cell{Marker: StartMarker + "\n", Body: startBody})

	runners := runnersPrelude +
		metaFunc + "() {\n  case $1 in\n" + metas.String() + "    *) return 1 ;;\n  esac\n}\n" + mainFunc + "\n"

	out = append(out,
		Cell{Marker: MainMarker + "\n", Body: widgets.String() + calls.String()},
		Cell{Marker: RunnersMarker + "\n", Body: runners},
	)

	return Format(Spaced(out)), nil
}

// wrapCell returns the on-disk form of a cell that runs as a function: the
// function and the cellend marker, the case branch of metaFunc and the run
// line of the main block. outputs replace the outputs from the analysis
// when ran is set. pre sets the widget defaults with expressions.
func wrapCell(
	cell Cell, index int, outputs []string, ran bool, pre string, funcs, ids map[string]bool,
) (Cell, string, string, error) {
	header, _ := ParseMarker(cell.Marker)

	marker, err := FormatMarker(header)
	if err != nil {
		return Cell{}, "", "", err
	}

	name := unique(FuncName(header.Name, index), funcs)

	id := header.Name
	if id == "" {
		id = strconv.Itoa(index)
	}

	id = unique(id, ids)

	body := Canonical(cell.Body)
	analysis := shellast.Analyze(body)

	if analysis.Statements == 0 {
		body += emptyBody
	}

	if !ran {
		outputs = Outputs(analysis)
	}

	inputs := Inputs(analysis)

	end, err := formatEnd(header.Name, inputs, outputs)
	if err != nil {
		return Cell{}, "", "", err
	}

	meta, err := metaCase(id, name, header, inputs, pre)
	if err != nil {
		return Cell{}, "", "", err
	}

	quoted, err := words.Quote(id)
	if err != nil {
		return Cell{}, "", "", fmt.Errorf("cell %s name: %w", id, err)
	}

	return Cell{Marker: marker, Body: name + "() {\n" + body + "}\n" + end}, meta, RunFunc + " " + quoted + "\n", nil
}

// unique returns name, or name with a number suffix when taken already, and
// marks the result as taken.
func unique(name string, taken map[string]bool) string {
	base := name
	for suffix := 2; taken[name]; suffix++ {
		name = base + "_" + strconv.Itoa(suffix)
	}

	taken[name] = true

	return name
}

// widgetDefaults writes the defaults of the widgets in body that are not in
// seen to widgets, and returns the defaults with expressions, which read
// variables of earlier cells and so are set right before the cell runs.
func widgetDefaults(body string, seen map[string]bool, widgets *strings.Builder) (string, error) {
	declared, _ := ParseWidgets(body)

	var late strings.Builder

	for _, widget := range declared {
		if seen[widget.Name] || !words.IsIdent(widget.Name) {
			continue
		}

		seen[widget.Name] = true

		value, ok, err := scriptDefault(widget)
		if err != nil {
			return "", err
		}

		if !ok {
			continue
		}

		target := widgets
		if len(widget.Exprs) > 0 {
			target = &late
		}

		target.WriteString(`[ -n "${` + widget.Name + `+set}" ] || ` + widget.Name + "=" + value + "\n")
		target.WriteString("export " + widget.Name + "\n")
	}

	return late.String(), nil
}

// metaCase writes the case branch of metaFunc for one cell.
func metaCase(id, fn string, header Header, inputs []string, pre string) (string, error) {
	tags := ""
	if list := header.Tags(); len(list) > 0 {
		tags = "," + strings.Join(list, ",") + ","
	}

	values := []string{id, header.Name, string(header.Kind), strings.Join(inputs, " "), header.Cond, pre, tags}
	quoted := make([]string, len(values))

	for i, value := range values {
		word, err := words.Quote(value)
		if err != nil {
			return "", fmt.Errorf("cell %s: %w", id, err)
		}

		if word == "" {
			word = "''"
		}

		quoted[i] = word
	}

	return "    " + quoted[0] + ") __sherry_fn=" + fn + " __sherry_key=" + quoted[1] + " __sherry_kind=" + quoted[2] +
		" __sherry_in=" + quoted[3] + " __sherry_cond=" + quoted[4] + " __sherry_pre=" + quoted[5] + " __sherry_tags=" + quoted[6] + " ;;\n", nil
}

// scriptDefault returns the shell word that sets the default of widget in
// the saved script. ok is false when the widget has no default.
func scriptDefault(widget Widget) (string, bool, error) {
	if raw, ok := widget.Exprs[AttrDefault]; ok {
		return raw, true, nil
	}

	def, ok := widget.Attrs[AttrDefault]

	switch {
	case len(widget.Exprs) == 0 && widget.HasDefault():
		def, ok = widget.Default(), true
	case len(widget.Exprs) == 0:
		ok = false
	}

	if !ok {
		return "", false, nil
	}

	value, err := words.Quote(def)
	if err != nil {
		return "", false, fmt.Errorf("widget %s default: %w", widget.Name, err)
	}

	return value, true, nil
}
