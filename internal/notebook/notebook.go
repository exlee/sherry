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
	// ShowAttr is a bash test. The cell runs and shows only when it succeeds.
	ShowAttr = "show"
)

// Errors for marker parsing.
var (
	ErrUnknownKind = errors.New("unknown cell kind")
	ErrExtraWords  = errors.New("unexpected words in marker")
	ErrNotMarker   = errors.New("line is not a cell marker")
	ErrBadName     = errors.New("cell name must not contain '=' or end with ':'")
)

var markerRe = regexp.MustCompile(`^#[ \t]*%%([ \t].*)?$`)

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

// Show returns the visibility condition, or "" when the cell always shows.
// Setup cells have no condition: they run before every cell.
func (h Header) Show() string {
	if h.Kind == KindSetup {
		return ""
	}

	return strings.TrimSpace(h.Attrs[ShowAttr])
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
// Grammar: "# %%" [kind ":"] [name] {key=value}. The type attribute
// overrides the kind prefix.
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

	list, err := words.Split(match[1])
	if err != nil {
		return header, fmt.Errorf("marker: %w", err)
	}

	if len(list) > 0 {
		if kind, ok := strings.CutSuffix(list[0], ":"); ok {
			header.Kind = Kind(kind)
			list = list[1:]
		}
	}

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

	return header, nil
}

// FormatMarker writes header as a marker line with a trailing newline.
func FormatMarker(header Header) (string, error) {
	kind := header.Kind
	if kind == "" {
		kind = KindCell
	}

	parts := []string{MarkerPrefix, string(kind) + ":"}

	if header.Name != "" {
		if strings.Contains(header.Name, "=") || strings.HasSuffix(header.Name, ":") {
			return "", fmt.Errorf("%q: %w", header.Name, ErrBadName)
		}

		quoted, err := words.Quote(header.Name)
		if err != nil {
			return "", fmt.Errorf("marker name: %w", err)
		}

		parts = append(parts, quoted)
	}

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

	return strings.Join(parts, " ") + "\n", nil
}
