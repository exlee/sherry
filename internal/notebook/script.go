package notebook

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"axk.sh/sherry/internal/shellast"
	"axk.sh/sherry/internal/words"
)

// On disk, every cell with a marker except setup cells is a bash function,
// and a generated main block at the end calls the functions in file order.
// The file then runs as a plain script: conditions decide which cells run,
// and the cells share one shell, so variables flow from cell to cell.
//
//	# %% cell: deploy if [[ $ROLE == devops ]]
//	cell_deploy() {
//	kubectl apply -f deploy.yaml
//	}
//
//	# %% main:
//	if [[ $ROLE == devops ]]; then cell_deploy; fi
//
// Load removes the wrappers and the main block; Save writes them again.

// MainMarker opens the generated main block.
const MainMarker = MarkerPrefix + " main:"

// FuncPrefix starts the function name of every cell.
const FuncPrefix = "cell_"

// runCell is the main block function that runs a cell and records its
// stdout. lastVar holds the stdout of the previous cell.
const (
	runCell = "__sherry_cell"
	lastVar = "__sherry_last"
)

// mainPrelude starts the main block. runCell calls a cell function with $_
// set to the stdout of the previous cell, tees the stdout of the cell to a
// file and stores the stdout in CELL[name], as sherry does. A cell without
// a name sets only $_. Bash 3 has no associative arrays, so there only $_
// works. The process substitution keeps the cell in the main shell, so the
// variables of the cell stay set.
const mainPrelude = `declare -A CELL=() 2>/dev/null || true
` + lastVar + `=
` + runCell + `() {
  local __sherry_out __sherry_rc
  __sherry_out=$(mktemp) || return
  : "$` + lastVar + `"; "$2" > >(tee "$__sherry_out"); __sherry_rc=$?
  [[ -z ${!-} ]] || wait "$!" 2>/dev/null
  ` + lastVar + `=$(<"$__sherry_out")
  rm -f "$__sherry_out"
  [[ -z $1 || ${BASH_VERSINFO[0]} -lt 4 ]] || CELL[$1]=$` + lastVar + `
  return "$__sherry_rc"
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
// them: without function wrappers and without the main block.
func Load(src string) []Cell {
	raw := Parse(src)
	cells := make([]Cell, 0, len(raw))

	for _, cell := range raw {
		if IsMain(cell.Marker) {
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

// Save writes cells as a runnable script. Bodies are wrapped in functions,
// and the main block sets the widget defaults and calls the cells.
func Save(cells []Cell) (string, error) {
	out := make([]Cell, 0, len(cells)+1)
	names := map[string]bool{}

	var widgets, calls strings.Builder

	seen := map[string]bool{}

	for index, cell := range cells {
		declared, _ := ParseWidgets(cell.Body)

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

			// Expressions read variables of earlier cells, so the default is
			// set right before the cell runs.
			target := &widgets
			if len(widget.Exprs) > 0 {
				target = &late
			}

			target.WriteString(`[ -n "${` + widget.Name + `+set}" ] || ` + widget.Name + "=" + value + "\n")
			target.WriteString("export " + widget.Name + "\n")
		}

		calls.WriteString(late.String())

		if !wrapped(cell.Marker) {
			out = append(out, cell)

			continue
		}

		header, _ := ParseMarker(cell.Marker)

		name := FuncName(header.Name, index)
		for suffix := 2; names[name]; suffix++ {
			name = FuncName(header.Name, index) + "_" + strconv.Itoa(suffix)
		}

		names[name] = true

		body := Canonical(cell.Body)
		if shellast.Analyze(body).Statements == 0 {
			body += emptyBody
		}

		out = append(out, Cell{Marker: cell.Marker, Body: name + "() {\n" + body + "}\n\n"})

		call, err := mainCall(header, name)
		if err != nil {
			return "", err
		}

		// A hidden cell leaves no stdout, as in sherry.
		if header.Cond != "" {
			calls.WriteString("if " + header.Cond + "; then " + call + "; else " + lastVar + "=; fi\n")
		} else {
			calls.WriteString(call + "\n")
		}
	}

	out = append(out, Cell{Marker: MainMarker + "\n", Body: mainPrelude + widgets.String() + calls.String()})

	return Format(Spaced(out)), nil
}

// mainCall returns the main block command that runs the function name of a
// cell. A PTY cell needs the terminal on stdout, so it runs without capture
// and leaves no stdout.
func mainCall(header Header, name string) (string, error) {
	if header.Kind == KindPTY {
		return lastVar + "=; " + name, nil
	}

	key := `""`

	if header.Name != "" {
		quoted, err := words.Quote(header.Name)
		if err != nil {
			return "", fmt.Errorf("cell %s name: %w", header.Name, err)
		}

		key = quoted
	}

	return runCell + " " + key + " " + name, nil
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
