// Package uiproto carries UI elements from `sherry ui` inside a cell to the
// browser.
//
// `sherry ui` writes each element to stdout as an OSC escape sequence:
// ESC ] 7777 ; base64(JSON) BEL. The sequence keeps its place among the
// other output of the cell. Terminals ignore unknown OSC codes, so the same
// stream also works in a PTY cell, where xterm.js picks it up.
package uiproto

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"axk.sh/sherry/internal/words"
)

// MaxPayload is the largest encoded element that the Splitter accepts.
const MaxPayload = 1 << 20

const bel = 0x07

// oscStart opens a sherry OSC sequence: ESC ] OSC ;.
const oscStart = "\x1b]7777;"

// maxLinkArgs is URL and LABEL.
const maxLinkArgs = 2

// Kind names a UI element.
type Kind string

// Element kinds.
const (
	KindForm Kind = "form"
	KindLink Kind = "link"
	KindHTML Kind = "html"
	// KindTextInput is a line of text. `sherry ui text_input` prints the
	// current value; a change in the browser reruns the cell.
	KindTextInput Kind = "text_input"
)

// Kinds lists every element kind.
func Kinds() []Kind {
	return []Kind{KindForm, KindLink, KindHTML, KindTextInput}
}

// Text input attributes.
const (
	AttrPlaceholder = "placeholder"
	AttrDefault     = "default"
	// AttrName names the variable of an input: REF_<name>.
	AttrName = "name"
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func textInputAttrs() []string {
	return []string{AttrLabel, AttrPlaceholder, AttrDefault, AttrName}
}

// Input reports whether the element holds a value that `sherry ui` prints.
func (e Element) Input() bool {
	return e.Kind == KindTextInput
}

// Form attributes. Other key=value arguments of a form become fields.
const (
	AttrAction = "action"
	AttrTarget = "target"
	AttrSubmit = "submit"
	AttrMode   = "mode"
	AttrTitle  = "title"
	AttrURL    = "url"
	AttrLabel  = "label"
)

// Form modes.
const (
	// ModeTab submits the form as a normal browser navigation in a new tab.
	ModeTab = "tab"
	// ModeFetch sends the request with fetch() and shows the response
	// inline. The target must allow CORS.
	ModeFetch = "fetch"
)

// ForceField is the prefix that makes an argument a form field even when
// its name is a form attribute: +action=x is a field named action.
const ForceField = "+"

func formAttrs() []string {
	return []string{AttrAction, AttrTarget, AttrSubmit, AttrMode, AttrTitle}
}

// Field is one input of a form.
type Field struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Element is one UI element shown in the output of a cell.
type Element struct {
	Kind   Kind              `json:"kind"`
	Attrs  map[string]string `json:"attrs"`
	Fields []Field           `json:"fields,omitempty"`
	Body   string            `json:"body,omitempty"`
	// ID names an input; the browser sends it with a new value.
	ID string `json:"id,omitempty"`
	// Value is the current value of an input.
	Value *string `json:"value,omitempty"`
}

// Errors of the `sherry ui` argument parser.
var (
	ErrUnknownKind = errors.New("unknown ui element")
	ErrArgument    = errors.New("bad argument")
	ErrMissing     = errors.New("missing argument")
)

// Methods that a form accepts.
func Methods() []string {
	return []string{"get", "post"}
}

// ParseArgs builds an element from `sherry ui KIND ARGS...`. body is the
// standard input, used by html when no argument is given.
func ParseArgs(kind string, args []string, body string) (Element, error) {
	element := Element{Kind: Kind(kind), Attrs: map[string]string{}}

	switch element.Kind {
	case KindForm:
		return parseForm(element, args)
	case KindLink:
		return parseLink(element, args)
	case KindHTML:
		element.Body = body
		if len(args) > 0 {
			element.Body = strings.Join(args, " ")
		}

		return element, nil
	case KindTextInput:
		return parseTextInput(element, args)
	}

	return element, fmt.Errorf("%q: %w", kind, ErrUnknownKind)
}

func parseTextInput(element Element, args []string) (Element, error) {
	for _, arg := range args {
		key, value, ok := words.KeyValue(arg)
		if !ok || !slices.Contains(textInputAttrs(), key) {
			return element, fmt.Errorf("text_input %q: %w: want %s=VALUE", arg, ErrArgument, strings.Join(textInputAttrs(), "|"))
		}

		if key == AttrName && !nameRe.MatchString(value) {
			return element, fmt.Errorf("text_input %q: %w: want letters, digits or _", arg, ErrArgument)
		}

		element.Attrs[key] = value
	}

	return element, nil
}

func parseForm(element Element, args []string) (Element, error) {
	element.Attrs[AttrAction] = "get"
	element.Attrs[AttrMode] = ModeTab

	for _, arg := range args {
		forced := strings.HasPrefix(arg, ForceField)

		key, value, ok := words.KeyValue(strings.TrimPrefix(arg, ForceField))
		if !ok {
			return element, fmt.Errorf("form %q: %w: want name=value", arg, ErrArgument)
		}

		if !forced && slices.Contains(formAttrs(), key) {
			element.Attrs[key] = value

			continue
		}

		element.Fields = append(element.Fields, Field{Name: key, Value: value})
	}

	element.Attrs[AttrAction] = strings.ToLower(element.Attrs[AttrAction])

	if !slices.Contains(Methods(), element.Attrs[AttrAction]) {
		return element, fmt.Errorf("form action %q: %w: want get or post", element.Attrs[AttrAction], ErrArgument)
	}

	if mode := element.Attrs[AttrMode]; mode != ModeTab && mode != ModeFetch {
		return element, fmt.Errorf("form mode %q: %w: want tab or fetch", mode, ErrArgument)
	}

	if element.Attrs[AttrTarget] == "" {
		return element, fmt.Errorf("form: %w: target=URL", ErrMissing)
	}

	return element, nil
}

func parseLink(element Element, args []string) (Element, error) {
	if len(args) == 0 || len(args) > maxLinkArgs {
		return element, fmt.Errorf("link: %w: URL [LABEL]", ErrMissing)
	}

	element.Attrs[AttrURL] = args[0]
	element.Attrs[AttrLabel] = args[0]

	if len(args) == maxLinkArgs {
		element.Attrs[AttrLabel] = args[1]
	}

	return element, nil
}

// Encode returns the OSC sequence for the element.
func Encode(element Element) ([]byte, error) {
	payload, err := json.Marshal(element)
	if err != nil {
		return nil, fmt.Errorf("encode ui element: %w", err)
	}

	out := []byte(oscStart)
	out = base64.StdEncoding.AppendEncode(out, payload)

	return append(out, bel), nil
}

func decode(payload []byte) (Element, error) {
	var element Element

	raw, err := base64.StdEncoding.AppendDecode(nil, payload)
	if err != nil {
		return element, fmt.Errorf("decode ui element: %w", err)
	}

	if err := json.Unmarshal(raw, &element); err != nil {
		return element, fmt.Errorf("decode ui element: %w", err)
	}

	return element, nil
}

// Event is one piece of a split stream: text or a UI element.
type Event struct {
	Text    []byte   `json:"-"`
	Element *Element `json:"-"`
}

// Splitter separates UI elements from the text of an output stream. The
// result does not depend on how the stream is cut into chunks.
type Splitter struct {
	pending []byte
}

// Write consumes a chunk and returns the events that are complete.
func (s *Splitter) Write(chunk []byte) []Event {
	start := []byte(oscStart)
	data := slices.Concat(s.pending, chunk)
	s.pending = nil

	var events []Event

	text := 0

	for i := 0; i < len(data); {
		at := bytes.IndexByte(data[i:], start[0])
		if at < 0 {
			break
		}

		i += at
		rest := data[i:]

		if len(rest) < len(start) && bytes.HasPrefix(start, rest) {
			events = appendText(events, data[text:i])
			s.pending = slices.Clone(rest)

			return events
		}

		if !bytes.HasPrefix(rest, start) {
			i++

			continue
		}

		end := bytes.IndexByte(rest[len(start):], bel)
		if end < 0 {
			if len(rest)-len(start) > MaxPayload {
				i++

				continue
			}

			events = appendText(events, data[text:i])
			s.pending = slices.Clone(rest)

			return events
		}

		if end > MaxPayload {
			i++

			continue
		}

		sequence := rest[:len(start)+end+1]

		element, err := decode(rest[len(start) : len(start)+end])
		if err != nil {
			i += len(sequence)

			continue
		}

		events = appendText(events, data[text:i])
		events = append(events, Event{Element: &element})
		i += len(sequence)
		text = i
	}

	return appendText(events, data[text:])
}

// Flush returns the buffered bytes of an unfinished sequence as text.
func (s *Splitter) Flush() []Event {
	events := appendText(nil, s.pending)
	s.pending = nil

	return events
}

func appendText(events []Event, text []byte) []Event {
	if len(text) == 0 {
		return events
	}

	return append(events, Event{Text: slices.Clone(text)})
}

// OutputMarker starts a stdout line that sets how the browser renders the
// rest of the output: `%% output: MODE`. web/src/modes.ts mirrors it.
const OutputMarker = "%% output:"

// OutputText is the mode of plain terminal text.
const OutputText = "text"

// OutputModes lists the output modes. web/src/modes.ts mirrors it.
func OutputModes() []string {
	return []string{OutputText, "markdown", "html", "json", "csv"}
}

// EndLine returns the line that ends a bounded mode. A bounded mode ends at
// that line and the mode before it resumes; other modes hold until the next
// marker line. web/src/modes.ts mirrors it.
func EndLine(mode string) (string, bool) {
	if mode == "json" {
		return "%% JSONEND", true
	}

	return "", false
}

// Render returns the output of `sherry render MODE`: a marker line for mode,
// the content on whole lines and, for a bounded mode, its end line.
func Render(mode, content string) (string, error) {
	if !slices.Contains(OutputModes(), mode) {
		return "", fmt.Errorf("render mode %q: %w: want one of %s", mode, ErrArgument, strings.Join(OutputModes(), ", "))
	}

	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}

	out := OutputMarker + " " + mode + "\n" + content
	if end, ok := EndLine(mode); ok {
		out += end + "\n"
	}

	return out, nil
}
