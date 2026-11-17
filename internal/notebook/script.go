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

		if header.Cond != "" {
			calls.WriteString("if " + header.Cond + "; then " + name + "; fi\n")
		} else {
			calls.WriteString(name + "\n")
		}
	}

	out = append(out, Cell{Marker: MainMarker + "\n", Body: widgets.String() + calls.String()})

	return Format(Spaced(out)), nil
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
