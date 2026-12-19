package notebook

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/exlee/sherry/internal/runner"
	"github.com/exlee/sherry/internal/shellast"
	"github.com/exlee/sherry/internal/words"
)

// On disk, the saved script runs top to bottom as a plain bash script. Save
// sorts the cells so that a cell comes after the cells that set its inputs.
// Every cell with a marker ends with an end line that lists its inputs and
// outputs. Save writes plain bash around the body: the widget defaults, an
// if that skips the cell when an input is unset, when no selected tag
// matches or when the condition fails, and a capture of the stdout into
// CELL[name] when a later cell reads it.
//
//	### deploy: if=[[ $ROLE == devops ]]
//	if [[ -z ${MANIFEST+set} ]]; then
//	  echo 'sherry: cell deploy waits for MANIFEST' >&2
//	elif [[ $ROLE == devops ]]; then
//	kubectl apply -f "$MANIFEST"
//	fi
//	##/ inputs=MANIFEST outputs=
//
// Load removes what Save wrote around the body, and only when Save would
// write the same text again, so hand-written code stays as it is.

// Attributes of the end line. Both are comma-separated names.
const (
	InputsAttr  = "inputs"
	OutputsAttr = "outputs"
)

// SherryMarker opens the block with the sherry code in the saved script.
const SherryMarker = MarkerPrefix + " " + SherryName + ":"

// sherryBody declares CELL for the cells that capture their stdout.
const sherryBody = "# CELL[name] holds the stdout of a cell that a later cell reads. CELL needs bash 4.\n" +
	"declare -A " + runner.CellVar + " 2>/dev/null || { echo 'sherry: this script needs bash 4 or later' >&2; exit 1; }\n"

// HelperPrefix starts the names of the sherry variables in the saved script.
const HelperPrefix = "__sherry_"

// stdoutVar holds the path of the file that captures the stdout of a cell.
const stdoutVar = HelperPrefix + "stdout"

// The old saved form wrapped each cell in a function, closed it with a
// cellend marker and ran the cells from generated blocks. Load still reads
// that form.
const (
	// EndKind is the kind word of the old marker that closes a cell.
	EndKind = "cellend"
	// FuncPrefix starts the function name of every cell in the old form.
	FuncPrefix = "cell_"

	oldMainMarker    = OldMarkerPrefix + " main:"
	oldStartMarker   = OldMarkerPrefix + " sherry run %%"
	oldRunnersMarker = OldMarkerPrefix + " sherry runners %%"
)

// lastName is $_, which sherry sets to the stdout of the previous cell.
const lastName = "_"

// checkPrefix starts the line that cellChecks writes.
const checkPrefix = "[[ ${" + runner.CellVar + "["

// emptyBody keeps a wrapped cell without statements valid bash.
const emptyBody = ":\n"

// Bounds of the search in Load for the lines that Save wrote around a body.
const (
	maxPrologue = 64
	maxEpilogue = 8
)

var (
	openRe    = regexp.MustCompile(`^` + FuncPrefix + `[A-Za-z0-9_]*\(\) \{\n`)
	cellRefRe = regexp.MustCompile(runner.CellVar + `\[["']?([^]"'$]+)["']?\]`)
)

// IsGenerated reports whether marker opens a block that Save writes and Load
// drops: the sherry block, and the generated blocks of the old form.
func IsGenerated(marker string) bool {
	switch strings.TrimRight(marker, "\r\n") {
	case SherryMarker, oldMainMarker, oldStartMarker, oldRunnersMarker:
		return true
	}

	return false
}

// End is the parsed end line of a cell. Name is set only by the old form.
type End struct {
	Name    string
	Inputs  []string
	Outputs []string
}

// ParseEnd parses an end line, or a cellend marker of the old form. ok is
// false for every other line.
func ParseEnd(marker string) (End, bool) {
	line := strings.TrimRight(marker, "\r\n")
	end := End{}

	var list []string

	if match := endRe.FindStringSubmatch(line); match != nil {
		split, err := words.Split(match[1])
		if err != nil {
			return End{}, false
		}

		list = split
	} else {
		match := oldMarkerRe.FindStringSubmatch(line)
		if match == nil {
			return End{}, false
		}

		split, err := words.Split(match[1])
		if err != nil || len(split) == 0 {
			return End{}, false
		}

		switch {
		case split[0] == EndKind+":":
			list = split[1:]
		case split[0] == EndKind && len(split) > 1 && strings.HasSuffix(split[1], ":"):
			end.Name = strings.TrimSuffix(split[1], ":")
			list = split[2:]
		default:
			return End{}, false
		}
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

// formatEnd writes the end line of a cell with a trailing newline.
func formatEnd(inputs, outputs []string) string {
	return EndPrefix + " " + InputsAttr + "=" + strings.Join(inputs, ",") +
		" " + OutputsAttr + "=" + strings.Join(outputs, ",") + "\n"
}

// Load parses notebook source and returns the cells as the editor shows
// them: without the code that Save wrote around the bodies, the end lines
// and the sherry block. Text after an end line stays with the cell before
// it.
func Load(src string) []Cell {
	raw := Parse(src)
	cells := make([]Cell, 0, len(raw))

	for index, cell := range raw {
		if IsGenerated(cell.Marker) {
			continue
		}

		if _, ok := ParseEnd(cell.Marker); ok {
			if strings.TrimSpace(cell.Body) != "" && len(cells) > 0 {
				cells[len(cells)-1].Body = Canonical(cells[len(cells)-1].Body) + cell.Body
			}

			continue
		}

		closed := index+1 < len(raw)
		if closed {
			_, closed = ParseEnd(raw[index+1].Marker)
		}

		if header, err := ParseMarker(cell.Marker); closed && cell.Marker != "" && err == nil {
			if open := openRe.FindString(cell.Body); open != "" {
				cell.Body = unwrap(cell.Body, open)
			} else {
				cell.Body = extract(header, cell.Body)
			}
		}

		cells = append(cells, cell)
	}

	return cells
}

// unwrap returns the function body of the old form, or body itself when it
// is not a wrapper that Save wrote.
func unwrap(body, open string) string {
	inner := strings.TrimRight(body[len(open):], " \t\r\n")

	inner, ok := strings.CutSuffix(inner, "}")
	if !ok || (inner != "" && !strings.HasSuffix(inner, "\n")) {
		return body
	}

	return strings.TrimSuffix(inner, emptyBody)
}

// extract returns the body inside the code that Save wrote around it. It
// tries the longest wrappers first and takes a body only when section
// writes text again from it, with or without a capture; otherwise text is
// the body.
func extract(header Header, text string) string {
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	// The text itself always rewrites to itself when the cell has no guard,
	// so the longest wrapper wins: a captured cell or a check is unwrapped.
	for total := min(len(lines), maxPrologue+maxEpilogue); total >= 0; total-- {
		for head := max(0, total-maxEpilogue); head <= min(total, maxPrologue); head++ {
			tail := total - head
			if !wrapperEdges(lines, head, tail) {
				continue
			}

			body := strings.Join(lines[head:len(lines)-tail], "")
			if body, ok := rewrites(header, body, text); ok {
				return body
			}
		}
	}

	return text
}

// wrapperEdges reports whether the lines next to a body that starts after
// head lines and ends tail lines before the end can be lines that Save
// wrote.
func wrapperEdges(lines []string, head, tail int) bool {
	if head+tail > len(lines) {
		return false
	}

	if head > 0 {
		last := lines[head-1]
		if !strings.HasSuffix(last, "then\n") && last != "else\n" && last != "{\n" &&
			!strings.HasPrefix(last, "export ") && !strings.HasPrefix(last, checkPrefix) {
			return false
		}
	}

	if tail > 0 {
		first := lines[len(lines)-tail]
		if first != "fi\n" && !strings.HasPrefix(first, "} > ") {
			return false
		}
	}

	return true
}

// rewrites returns the body from which section writes text: body itself,
// or the empty body when body is only the placeholder.
func rewrites(header Header, body, text string) (string, bool) {
	candidates := []string{body}
	if body == emptyBody {
		candidates = []string{"", body}
	}

	for _, candidate := range candidates {
		for _, capture := range []bool{false, true} {
			// Scripts from before the checks have none.
			for _, checked := range []bool{true, false} {
				if got, err := section(header, candidate, capture, checked); err == nil && got == text {
					return candidate, true
				}
			}
		}
	}

	return "", false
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
// required reads of the body without $_ and CELL, which sherry always
// provides.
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

// CellRefs returns the names in the CELL[name] reads of body, in order.
func CellRefs(body string) []string {
	var names []string

	for _, match := range cellRefRe.FindAllStringSubmatch(body, -1) {
		if !slices.Contains(names, match[1]) {
			names = append(names, match[1])
		}
	}

	return names
}

// Save writes cells as a runnable script, sorted by dependency. Markers are
// written in the current form and the end lines carry the outputs from the
// analysis.
func Save(cells []Cell) (string, error) {
	return SaveOutputs(cells, nil)
}

// planned is a cell on its way to the saved script.
type planned struct {
	cell    Cell
	header  Header
	parsed  bool
	body    string
	inputs  []string
	outputs []string
	refs    []string
}

// SaveOutputs is Save with the outputs of the last run of a cell, by cell
// index. They replace the outputs from the analysis in the end line.
func SaveOutputs(cells []Cell, runs map[int][]string) (string, error) {
	var out []Cell

	offset := 0

	if len(cells) > 0 && cells[0].Marker == "" {
		out = append(out, cells[0])
		offset = 1
	}

	plans := make([]planned, 0, len(cells)-offset)
	captured := map[string]bool{}

	for index := offset; index < len(cells); index++ {
		cell := plan(cells[index], runs, index)
		for _, name := range cell.refs {
			captured[name] = true
		}

		plans = append(plans, cell)
	}

	if len(captured) > 0 {
		out = append(out, Cell{Marker: SherryMarker + "\n", Body: sherryBody})
	}

	for _, index := range order(plans) {
		cell, err := written(plans[index], captured)
		if err != nil {
			return "", err
		}

		out = append(out, cell)
	}

	return Format(Spaced(out)), nil
}

// plan analyzes one cell. A cell whose marker does not parse keeps its text.
func plan(cell Cell, runs map[int][]string, index int) planned {
	header, err := ParseMarker(cell.Marker)
	if err != nil {
		return planned{cell: cell}
	}

	body := Canonical(cell.Body)
	analysis := shellast.Analyze(body)

	outputs, ran := runs[index]
	if !ran {
		outputs = Outputs(analysis)
	}

	return planned{
		cell: cell, header: header, parsed: true, body: body,
		inputs: Inputs(analysis), outputs: outputs, refs: CellRefs(body),
	}
}

// written returns the saved form of a planned cell: the marker, and the
// section with the end line as body.
func written(cell planned, captured map[string]bool) (Cell, error) {
	if !cell.parsed {
		return cell.cell, nil
	}

	marker, err := FormatMarker(cell.header)
	if err != nil {
		return Cell{}, err
	}

	text, err := section(cell.header, cell.body, cell.header.Name != "" && captured[cell.header.Name], true)
	if err != nil {
		return Cell{}, err
	}

	return Cell{Marker: marker, Body: text + formatEnd(cell.inputs, cell.outputs)}, nil
}

// order returns the cell indexes in the order of the saved script. Setup
// cells come first. Every other cell comes after the cells that set its
// inputs and the cells whose CELL[name] it reads; otherwise the editor
// order stays. A cycle keeps the editor order for the cells in it.
func order(plans []planned) []int {
	deps := make([][]int, len(plans))

	for index, cell := range plans {
		for _, name := range cell.inputs {
			deps[index] = appendProducer(deps[index], plans, index, func(other planned) bool {
				return slices.Contains(other.outputs, name)
			})
		}

		for _, name := range cell.refs {
			deps[index] = appendProducer(deps[index], plans, index, func(other planned) bool {
				return other.header.Name == name
			})
		}
	}

	result := make([]int, 0, len(plans))
	placed := make([]bool, len(plans))

	for index, cell := range plans {
		if cell.parsed && cell.header.Kind == KindSetup {
			result = append(result, index)
			placed[index] = true
		}
	}

	for len(result) < len(plans) {
		next := -1

		for index := range plans {
			if !placed[index] && !slices.ContainsFunc(deps[index], func(dep int) bool { return !placed[dep] }) {
				next = index

				break
			}
		}

		if next < 0 {
			next = slices.Index(placed, false)
		}

		result = append(result, next)
		placed[next] = true
	}

	return result
}

// appendProducer adds the cell that produces what index needs: the nearest
// earlier cell that matches, or else the first later one.
func appendProducer(deps []int, plans []planned, index int, matches func(planned) bool) []int {
	for other := index - 1; other >= 0; other-- {
		if plans[other].parsed && matches(plans[other]) {
			return append(deps, other)
		}
	}

	for other := index + 1; other < len(plans); other++ {
		if plans[other].parsed && matches(plans[other]) {
			return append(deps, other)
		}
	}

	return deps
}

// section writes the body of a cell with the code around it: the widget
// defaults, the if that decides whether the cell runs, and the capture of
// the stdout into CELL[name] when capture is set. Setup cells get only the
// defaults, and PTY cells never capture, so their stdout stays a terminal.
// When checked is set, the cell first stops the script when a CELL[name]
// that it reads is unset, because the cell that sets it did not run.
func section(header Header, body string, capture, checked bool) (string, error) {
	body = Canonical(body)

	defaults, defaulted, err := widgetDefaults(body)
	if err != nil {
		return "", err
	}

	if header.Kind == KindSetup {
		return defaults + body, nil
	}

	// A widget with a default is always set, so only the other inputs can
	// be unset.
	inputs := slices.DeleteFunc(Inputs(shellast.Analyze(body)), func(name string) bool { return defaulted[name] })
	guard := cellGuard(header)
	capture = capture && header.Kind != KindPTY
	inner := body

	if inner == "" && (capture || guard != "" || len(inputs) > 0) {
		inner = emptyBody
	}

	if capture {
		if inner, err = captured(header.Name, inner); err != nil {
			return "", err
		}
	}

	if checked {
		checks, err := cellChecks(header.Name, body)
		if err != nil {
			return "", err
		}

		inner = checks + inner
	}

	inner, err = guarded(header.Name, inputs, guard, inner)
	if err != nil {
		return "", err
	}

	return defaults + inner, nil
}

// cellGuard is the bash test that runs the cell: the tag test and the
// condition, or "" when the cell always runs.
func cellGuard(header Header) string {
	guard := tagGuard(header.Tags())

	switch cond := strings.TrimSpace(header.Cond); {
	case cond != "" && guard != "":
		return guard + " && { " + cond + "; }"
	case cond != "":
		return cond
	}

	return guard
}

// captured wraps inner so that its stdout also goes to CELL[name].
func captured(name, inner string) (string, error) {
	key, err := words.Quote(name)
	if err != nil {
		return "", fmt.Errorf("cell %s: %w", name, err)
	}

	// wait on its own line hangs under bash -c: tee never sees the end of
	// its input. On the line of the redirection it returns.
	return stdoutVar + "=$(mktemp)\n{\n" + inner + "} > >(tee \"$" + stdoutVar + "\"); wait \"$!\" 2>/dev/null\n" +
		runner.CellVar + "[" + key + "]=$(<\"$" + stdoutVar + "\")\n" +
		"rm -f \"$" + stdoutVar + "\"\n", nil
}

// cellChecks writes one line per CELL[name] that body reads. The line stops
// the script with an error when CELL[name] is unset, for example when the
// tags or the condition of that cell skipped it.
func cellChecks(name, body string) (string, error) {
	var out strings.Builder

	for _, ref := range CellRefs(body) {
		if ref == name {
			continue
		}

		key, err := words.Quote(ref)
		if err != nil {
			return "", fmt.Errorf("cell %s: %w", name, err)
		}

		message, err := words.Quote(strings.Join(slices.DeleteFunc(
			[]string{"sherry: cell", name, "needs the output of cell", ref, "which did not run"},
			func(word string) bool { return word == "" }), " "))
		if err != nil {
			return "", fmt.Errorf("cell %s: %w", name, err)
		}

		out.WriteString(checkPrefix + key + "]+set} ]] || { echo " + message + " >&2; exit 1; }\n")
	}

	return out.String(), nil
}

// guarded wraps inner in an if that reports an unset input on stderr and
// runs inner only when guard succeeds.
func guarded(name string, inputs []string, guard, inner string) (string, error) {
	if len(inputs) == 0 {
		if guard == "" {
			return inner, nil
		}

		return "if " + guard + "; then\n" + inner + "fi\n", nil
	}

	message, err := words.Quote(strings.Join(slices.DeleteFunc(
		[]string{"sherry: cell", name, "waits for", strings.Join(inputs, " ")},
		func(word string) bool { return word == "" }), " "))
	if err != nil {
		return "", fmt.Errorf("cell %s: %w", name, err)
	}

	branch := "else\n"
	if guard != "" {
		branch = "elif " + guard + "; then\n"
	}

	return "if " + unsetTest(inputs) + "; then\n  echo " + message + " >&2\n" + branch + inner + "fi\n", nil
}

// unsetTest is the bash test that succeeds when one of names is unset.
func unsetTest(names []string) string {
	tests := make([]string, len(names))
	for i, name := range names {
		tests[i] = "-z ${" + name + "+set}"
	}

	return "[[ " + strings.Join(tests, " || ") + " ]]"
}

// tagGuard is the bash test that succeeds when TagsEnv is empty or holds
// one of tags, or "" for a cell without tags.
func tagGuard(tags []string) string {
	if len(tags) == 0 {
		return ""
	}

	tests := []string{"-z ${" + TagsEnv + "-}"}

	for _, tag := range tags {
		quoted, err := words.Quote(tag)
		if err != nil || quoted == "" {
			quoted = "''"
		}

		tests = append(tests, ",$"+TagsEnv+", == *,"+quoted+",*")
	}

	return "[[ " + strings.Join(tests, " || ") + " ]]"
}

// widgetDefaults writes the defaults of the widgets in body that the
// environment does not set, and returns the names that get a default.
func widgetDefaults(body string) (string, map[string]bool, error) {
	declared, _ := ParseWidgets(body)
	seen := map[string]bool{}
	defaulted := map[string]bool{}

	var out strings.Builder

	for _, widget := range declared {
		if seen[widget.Name] || !words.IsIdent(widget.Name) {
			continue
		}

		seen[widget.Name] = true

		value, ok, err := scriptDefault(widget)
		if err != nil {
			return "", nil, err
		}

		if ok {
			defaulted[widget.Name] = true

			out.WriteString(`[ -n "${` + widget.Name + `+set}" ] || ` + widget.Name + "=" + value + "\n")
			out.WriteString("export " + widget.Name + "\n")
		}
	}

	return out.String(), defaulted, nil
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
