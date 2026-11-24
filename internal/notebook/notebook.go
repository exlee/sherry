// Package notebook parses and formats sherry notebooks.
//
// A notebook is a plain bash script. A line that starts with "# %%" opens a
// new cell. Parse and Format are lossless: Format(Parse(s)) == s.
package notebook

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"axk.sh/sherry/internal/words"
)

// Kind is the execution mode of a cell.
type Kind string

// Cell kinds.
const (
	KindCell  Kind = "cell"
	KindSetup Kind = "setup"
	KindPTY   Kind = "pty"
)

// Kinds lists every valid cell kind.
func Kinds() []Kind {
	return []Kind{KindCell, KindSetup, KindPTY}
}

// MarkerPrefix opens every marker line that Format writes.
const MarkerPrefix = "# %%"

// Marker attributes.
const (
	// TypeAttr overrides the kind prefix.
	TypeAttr = "type"
	// TagsAttr is a comma-separated list of tags. The page filters cells by tag.
	TagsAttr = "tags"

	// TagsEnv holds the comma-separated tags that select the cells when the
	// saved script runs in bash, as the tag buttons do on the page.
	TagsEnv = "SHERRY_TAGS"
)

// CondKeyword starts the condition in the old marker form:
// "# %% cell: deploy if [[ $ROLE == devops ]]".
const CondKeyword = "if"

// CondAttr holds the condition at the end of a marker:
// "# %% cell deploy: if=[[ $ROLE == devops ]]". The value is bash and runs
// to the end of the line, so it needs no quotes.
const CondAttr = "if"

// Errors for marker parsing.
var (
	ErrUnknownKind   = errors.New("unknown cell kind")
	ErrExtraWords    = errors.New("unexpected words in marker")
	ErrNotMarker     = errors.New("line is not a cell marker")
	ErrBadName       = errors.New("cell name must not contain '=' or end with ':'")
	ErrSetupCond     = errors.New("setup cells run before every cell and take no condition")
	ErrMultiLineCond = errors.New("a marker condition must fit on one line")
)

var (
	markerRe = regexp.MustCompile(`^#[ \t]*%%([ \t].*)?$`)
	// condRe finds a candidate condition keyword: a separate word with text
	// after it.
	condRe = regexp.MustCompile(`(?:^|[ \t])` + CondKeyword + `[ \t]+\S`)
	// condAttrRe finds a candidate if= attribute.
	condAttrRe = regexp.MustCompile(`(?:^|[ \t])` + CondAttr + `=`)
)

// Cell is one raw section of a notebook.
type Cell struct {
	// Marker is the raw marker line with its newline. The implicit first
	// cell, which holds the text before the first marker, has no marker.
	Marker string `json:"marker"`
	Body   string `json:"body"`
}

// Header is the parsed form of a marker line.
type Header struct {
	Kind  Kind              `json:"kind"`
	Name  string            `json:"name"`
	Attrs map[string]string `json:"attrs"`
	// Cond is the bash condition after "if", or "" when the cell always
	// runs. The cell runs and shows only when the condition succeeds.
	Cond string `json:"cond,omitempty"`
}

// Tags returns the tags of the header in order, without blanks and
// duplicates.
func (h Header) Tags() []string {
	tags := []string{}

	for tag := range strings.SplitSeq(h.Attrs[TagsAttr], ",") {
		tag = strings.TrimSpace(tag)
		if tag != "" && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}

	return tags
}

// splitCond cuts the condition off the marker text. The condition starts at
// the first unquoted if= attribute, or in the old form at the first unquoted
// "if" word with text after it: the text before must split into words on
// its own. A quoted if= value that is one word loses its quotes.
func splitCond(text string) (string, string) {
	for _, loc := range condAttrRe.FindAllStringIndex(text, -1) {
		start := loc[0] + strings.Index(text[loc[0]:], CondAttr+"=")

		prefix := text[:start]
		if _, err := words.Split(prefix); err != nil {
			continue
		}

		cond := strings.TrimSpace(text[start+len(CondAttr)+1:])
		if list, err := words.Split(cond); err == nil && len(list) == 1 && strings.ContainsAny(cond[:1], `'"`) {
			cond = list[0]
		}

		return prefix, cond
	}

	for _, loc := range condRe.FindAllStringIndex(text, -1) {
		start := loc[0] + strings.Index(text[loc[0]:], CondKeyword)

		prefix := text[:start]
		if _, err := words.Split(prefix); err != nil {
			continue
		}

		return prefix, strings.TrimSpace(text[start+len(CondKeyword):])
	}

	return text, ""
}

// IsMarker reports whether line (without its newline) opens a cell.
func IsMarker(line string) bool {
	return markerRe.MatchString(strings.TrimSuffix(line, "\r"))
}

// Parse splits src into cells. Text before the first marker becomes a cell
// without a marker; it is omitted when empty.
func Parse(src string) []Cell {
	var cells []Cell

	current := Cell{}
	started := false

	for line := range strings.SplitAfterSeq(src, "\n") {
		if IsMarker(strings.TrimSuffix(line, "\n")) {
			if started || current.Body != "" {
				cells = append(cells, current)
			}

			current = Cell{Marker: line}
			started = true

			continue
		}

		current.Body += line
	}

	if started || current.Body != "" {
		cells = append(cells, current)
	}

	return cells
}

// Format joins cells into notebook source. Format(Parse(s)) == s for every s.
// Cells that Parse cannot produce are repaired: a missing newline before a
// marker is added, and a cell after the first one without a marker gets the
// bare MarkerPrefix marker.
func Format(cells []Cell) string {
	var b strings.Builder

	for i, cell := range cells {
		marker := cell.Marker
		if i > 0 && !IsMarker(strings.TrimSuffix(marker, "\n")) {
			marker = MarkerPrefix + "\n"
		}

		if b.Len() > 0 && !strings.HasSuffix(b.String(), "\n") {
			b.WriteString("\n")
		}

		b.WriteString(marker)

		if cell.Body != "" && marker != "" && !strings.HasSuffix(marker, "\n") {
			b.WriteString("\n")
		}

		b.WriteString(cell.Body)
	}

	return b.String()
}

// ParseMarker parses a marker line. An empty marker (the implicit first
// cell) yields a plain cell header.
//
// Grammar: "# %%" [kind ":"] [name] {key=value} ["if" condition]. The type
// attribute overrides the kind prefix. The condition is bash and runs to the
// end of the line.
func ParseMarker(marker string) (Header, error) {
	header := Header{Kind: KindCell, Attrs: map[string]string{}}

	line := strings.TrimRight(marker, "\r\n")
	if line == "" {
		return header, nil
	}

	match := markerRe.FindStringSubmatch(line)
	if match == nil {
		return header, fmt.Errorf("%q: %w", line, ErrNotMarker)
	}

	text, cond := splitCond(match[1])
	header.Cond = cond

	list, err := words.Split(text)
	if err != nil {
		return header, fmt.Errorf("marker: %w", err)
	}

	list = markerHeadWords(&header, list)

	var extra []string

	for _, word := range list {
		if key, value, ok := words.KeyValue(word); ok {
			header.Attrs[key] = value

			continue
		}

		if header.Name == "" {
			header.Name = word

			continue
		}

		extra = append(extra, word)
	}

	if kind, ok := header.Attrs[TypeAttr]; ok {
		header.Kind = Kind(kind)
	}

	if !slices.Contains(Kinds(), header.Kind) {
		return header, fmt.Errorf("%q: %w", header.Kind, ErrUnknownKind)
	}

	if len(extra) > 0 {
		return header, fmt.Errorf("%q: %w", extra, ErrExtraWords)
	}

	if header.Kind == KindSetup && header.Cond != "" {
		return header, ErrSetupCond
	}

	return header, nil
}

// markerHeadWords sets the kind and the name of header from the words
// before the colon and returns the words after it: "kind name: ...", or
// "kind: ..." where the old form may name the cell after the colon.
func markerHeadWords(header *Header, list []string) []string {
	switch {
	case len(list) > 0 && strings.HasSuffix(list[0], ":"):
		header.Kind = Kind(strings.TrimSuffix(list[0], ":"))

		return list[1:]
	case len(list) > 1 && strings.HasSuffix(list[1], ":") && !strings.Contains(list[0], "="):
		header.Kind = Kind(list[0])
		header.Name = strings.TrimSuffix(list[1], ":")

		return list[2:]
	}

	return list
}

// FormatMarker writes header as a marker line with a trailing newline.
func FormatMarker(header Header) (string, error) {
	kind := header.Kind
	if kind == "" {
		kind = KindCell
	}

	head, err := markerHead(string(kind), header.Name)
	if err != nil {
		return "", err
	}

	parts := []string{head}

	keys := make([]string, 0, len(header.Attrs))
	for key := range header.Attrs {
		keys = append(keys, key)
	}

	slices.Sort(keys)

	for _, key := range keys {
		if key == TypeAttr {
			continue
		}

		quoted, err := words.Quote(header.Attrs[key])
		if err != nil {
			return "", fmt.Errorf("marker attr %s: %w", key, err)
		}

		parts = append(parts, key+"="+quoted)
	}

	if cond := strings.TrimSpace(header.Cond); cond != "" {
		if strings.ContainsAny(cond, "\r\n") {
			return "", fmt.Errorf("%q: %w", cond, ErrMultiLineCond)
		}

		parts = append(parts, CondAttr+"="+cond)
	}

	return strings.Join(parts, " ") + "\n", nil
}

// markerHead writes "# %% kind name:", or "# %% kind:" without a name.
func markerHead(kind, name string) (string, error) {
	if name == "" {
		return MarkerPrefix + " " + kind + ":", nil
	}

	if strings.Contains(name, "=") || strings.HasSuffix(name, ":") {
		return "", fmt.Errorf("%q: %w", name, ErrBadName)
	}

	quoted, err := words.Quote(name)
	if err != nil {
		return "", fmt.Errorf("marker name: %w", err)
	}

	return MarkerPrefix + " " + kind + " " + quoted + ":", nil
}

// Spaced returns cells with a blank line at the end of every body that
// precedes a marker, so that saved cells are visually apart. Bodies that
// already end in a blank line keep their text.
func Spaced(cells []Cell) []Cell {
	out := slices.Clone(cells)

	for i := range out[:max(len(out)-1, 0)] {
		cell := &out[i]
		if cell.Marker == "" && cell.Body == "" {
			continue
		}

		eol := "\n"
		if strings.HasSuffix(cell.Body, "\r\n") {
			eol = "\r\n"
		}

		if cell.Body == eol || strings.HasSuffix(cell.Body, "\n"+eol) {
			continue
		}

		if cell.Body != "" && !strings.HasSuffix(cell.Body, "\n") {
			cell.Body += eol
		}

		cell.Body += eol
	}

	return out
}
