package notebook

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/exlee/sherry/internal/words"
)

// WidgetType names an input widget.
type WidgetType string

// Widget types.
const (
	WidgetSlider   WidgetType = "slider"
	WidgetNumber   WidgetType = "number"
	WidgetText     WidgetType = "text"
	WidgetTextarea WidgetType = "textarea"
	WidgetCheckbox WidgetType = "checkbox"
	// WidgetToggle is a switch; its value is true or false like a checkbox.
	WidgetToggle WidgetType = "toggle"
	// WidgetOption picks one choice from a drop-down list.
	WidgetOption WidgetType = "option"
	// WidgetRadio picks one choice from a list of radio buttons.
	WidgetRadio WidgetType = "radio"
	// WidgetMultiselect picks any number of choices from a list of
	// checkboxes. The value joins the picked values with ChoiceSep, in
	// option order.
	WidgetMultiselect WidgetType = "multiselect"
)

// WidgetTypes lists every valid widget type.
func WidgetTypes() []WidgetType {
	return []WidgetType{
		WidgetSlider, WidgetNumber, WidgetText, WidgetTextarea, WidgetCheckbox, WidgetToggle,
		WidgetOption, WidgetRadio, WidgetMultiselect,
	}
}

// Widget attribute names.
const (
	AttrMin     = "min"
	AttrMax     = "max"
	AttrStep    = "step"
	AttrDefault = "default"
	AttrOptions = "options"
	AttrLabel   = "label"
	// AttrPlaceholder is the hint of an empty text, textarea or number input.
	AttrPlaceholder = "placeholder"
	// AttrValidate is bash code that checks a new value before the widget
	// takes it. The value is in the widget variable. A non-zero exit status
	// rejects the value, and the output of the code is the error message.
	AttrValidate = "validate"
	// AttrSearch adds a search box that filters the choices of an option,
	// radio or multiselect widget. Any value turns it on.
	AttrSearch = "search"
)

// ChoiceSep separates the items of options= and the values of a
// multiselect. ChoiceLabel separates the value of an item from its label:
// options="v1=Label 1,v2=Label 2".
const (
	ChoiceSep   = ","
	ChoiceLabel = "="
)

// Choice is one item of options=.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Checkbox values as bash sees them, so that `if $FLAG; then` works.
const (
	CheckboxOn  = "true"
	CheckboxOff = "false"
)

// Slider bounds when the widget line does not set them.
const (
	DefaultMin  = 0
	DefaultMax  = 100
	DefaultStep = 1
)

// Widget errors.
var (
	ErrUnknownWidget = errors.New("unknown widget type")
	ErrWidgetName    = errors.New("widget needs one variable name")
	ErrBadNumber     = errors.New("attribute is not a number")
	ErrBadRange      = errors.New("min must not be greater than max")
	ErrNoOptions     = errors.New("widget needs options=a,b,c or options=a=Label,b=Label")
	ErrBadValue      = errors.New("value is not valid for widget")
	ErrPending       = errors.New("widget attributes are not expanded yet")
	ErrValidateExpr  = errors.New("validate is bash code; quote it with '...'")
)

var widgetRe = regexp.MustCompile(`^[ \t]*#[ \t]*@([A-Za-z]+)(?:[ \t]+(.*))?$`)

// Widget is an input declared by a "# @type NAME key=value" line.
type Widget struct {
	Type  WidgetType        `json:"type"`
	Name  string            `json:"name"`
	Attrs map[string]string `json:"attrs"`
	// Exprs holds the attributes whose value has an expansion, such as
	// options="$OPTIONS", as shell text. The runner expands them before the
	// cell runs; Resolve puts the results in Attrs.
	Exprs map[string]string `json:"exprs,omitempty"`
	// Pending is set while an expression has no value. A pending widget has
	// no value, and the cells that read it wait.
	Pending bool `json:"pending,omitempty"`
	// Line is the zero-based line of the declaration in the cell body.
	Line int `json:"line"`
}

// WidgetError is a widget line that failed to parse.
type WidgetError struct {
	Line int    `json:"line"`
	Err  string `json:"error"`
}

// ParseWidgets returns the widgets declared in a cell body.
func ParseWidgets(body string) ([]Widget, []WidgetError) {
	var (
		widgets []Widget
		errs    []WidgetError
	)

	for index, line := range strings.Split(body, "\n") {
		match := widgetRe.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if match == nil {
			continue
		}

		widget, err := parseWidget(WidgetType(match[1]), match[2])
		if err != nil {
			errs = append(errs, WidgetError{Line: index, Err: err.Error()})

			continue
		}

		widget.Line = index
		widgets = append(widgets, widget)
	}

	return widgets, errs
}

func parseWidget(kind WidgetType, rest string) (Widget, error) {
	widget := Widget{Type: kind, Attrs: map[string]string{}}

	if !slices.Contains(WidgetTypes(), kind) {
		return widget, fmt.Errorf("@%s: %w", kind, ErrUnknownWidget)
	}

	list, err := words.SplitRaw(rest)
	if err != nil {
		return widget, fmt.Errorf("@%s: %w", kind, err)
	}

	for _, word := range list {
		if word.Literal {
			if key, value, ok := words.KeyValue(word.Value); ok {
				widget.Attrs[key] = value

				continue
			}
		} else if key, raw, ok := words.KeyValue(word.Raw); ok {
			if key == AttrValidate {
				return widget, fmt.Errorf("@%s %s: %w", kind, key, ErrValidateExpr)
			}

			if widget.Exprs == nil {
				widget.Exprs = map[string]string{}
			}

			widget.Exprs[key] = raw

			continue
		}

		if widget.Name != "" || !word.Literal || !words.IsIdent(word.Value) {
			return widget, fmt.Errorf("@%s %q: %w", kind, word.Raw, ErrWidgetName)
		}

		widget.Name = word.Value
	}

	if widget.Name == "" {
		return widget, fmt.Errorf("@%s: %w", kind, ErrWidgetName)
	}

	if len(widget.Exprs) > 0 {
		widget.Pending = true

		return widget, nil
	}

	if err := widget.validate(); err != nil {
		return widget, err
	}

	return widget, nil
}

// ExprList returns the expressions of the widget, sorted.
func (w Widget) ExprList() []string {
	return slices.Sorted(maps.Values(w.Exprs))
}

// Resolve fills the attributes that have expressions from expanded, which
// maps the shell text of an expression to its value. The widget stays
// Pending while an expression has no value.
func (w Widget) Resolve(expanded map[string]string) (Widget, error) {
	if len(w.Exprs) == 0 {
		return w, nil
	}

	resolved := w
	resolved.Attrs = maps.Clone(w.Attrs)
	resolved.Pending = false

	for key, raw := range w.Exprs {
		value, ok := expanded[raw]
		if !ok {
			resolved.Attrs = w.Attrs
			resolved.Pending = true

			return resolved, nil
		}

		resolved.Attrs[key] = value
	}

	if err := resolved.validate(); err != nil {
		resolved.Attrs = w.Attrs
		resolved.Pending = true

		return resolved, err
	}

	return resolved, nil
}

// Choices returns the items of options=. An item "v=Label" has value v and
// label Label; an item without "=" is its own label. Spaces around items
// are dropped, and empty items are skipped.
func (w Widget) Choices() []Choice {
	var choices []Choice

	for item := range strings.SplitSeq(w.Attrs[AttrOptions], ChoiceSep) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}

		value, label, found := strings.Cut(item, ChoiceLabel)
		value = strings.TrimSpace(value)

		if !found {
			label = value
		}

		choices = append(choices, Choice{Value: value, Label: strings.TrimSpace(label)})
	}

	return choices
}

// Options returns the values of the choices.
func (w Widget) Options() []string {
	choices := w.Choices()
	values := make([]string, 0, len(choices))

	for _, choice := range choices {
		values = append(values, choice.Value)
	}

	return values
}

// MarshalJSON adds the parsed choices, so that the browser does not parse
// options= again.
func (w Widget) MarshalJSON() ([]byte, error) {
	type plain Widget

	out := struct {
		plain

		Choices []Choice `json:"choices,omitempty"`
	}{plain: plain(w)}

	if w.choosing() {
		out.Choices = w.Choices()
	}

	data, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("widget json: %w", err)
	}

	return data, nil
}

// HasDefault reports whether the widget declares a valid default. A widget
// without one has no value until the user sets it, and the cells that read
// it wait.
func (w Widget) HasDefault() bool {
	if w.Pending {
		return false
	}

	def, ok := w.Attrs[AttrDefault]
	if !ok {
		return false
	}

	_, err := w.Normalize(def)

	return err == nil
}

// Default returns the initial value of the widget.
func (w Widget) Default() string {
	if def, ok := w.Attrs[AttrDefault]; ok {
		if value, err := w.Normalize(def); err == nil {
			return value
		}
	}

	switch w.Type {
	case WidgetSlider, WidgetNumber:
		lo, hi, _, err := w.bounds()
		if err != nil {
			return "0"
		}

		value, err := w.normalizeNumber(formatNumber(math.Min(math.Max(0, lo), hi)))
		if err != nil {
			return "0"
		}

		return value
	case WidgetOption, WidgetRadio:
		if options := w.Options(); len(options) > 0 {
			return options[0]
		}
	case WidgetCheckbox, WidgetToggle:
		return CheckboxOff
	case WidgetText, WidgetTextarea, WidgetMultiselect:
	}

	return ""
}

// Normalize validates value for the widget and returns its canonical form.
// Numbers are clamped to the widget bounds and snapped to its step.
func (w Widget) Normalize(value string) (string, error) {
	if w.Pending {
		return "", fmt.Errorf("@%s %s: %w", w.Type, w.Name, ErrPending)
	}

	switch w.Type {
	case WidgetSlider, WidgetNumber:
		return w.normalizeNumber(value)
	case WidgetOption, WidgetRadio:
		if !slices.Contains(w.Options(), value) {
			return "", fmt.Errorf("@%s %s %q: %w", w.Type, w.Name, value, ErrBadValue)
		}
	case WidgetMultiselect:
		return w.normalizeMulti(value)
	case WidgetCheckbox, WidgetToggle:
		if value != CheckboxOn && value != CheckboxOff {
			return "", fmt.Errorf("@%s %s %q: %w", w.Type, w.Name, value, ErrBadValue)
		}
	case WidgetText, WidgetTextarea:
	}

	return value, nil
}

// choosing reports whether the widget picks from options=.
func (w Widget) choosing() bool {
	return w.Type == WidgetOption || w.Type == WidgetRadio || w.Type == WidgetMultiselect
}

func (w Widget) validate() error {
	switch w.Type {
	case WidgetSlider, WidgetNumber:
		lo, hi, step, err := w.bounds()
		if err != nil {
			return err
		}

		if lo > hi {
			return fmt.Errorf("@%s %s: %w", w.Type, w.Name, ErrBadRange)
		}

		if step <= 0 {
			return fmt.Errorf("@%s %s step: %w", w.Type, w.Name, ErrBadNumber)
		}
	case WidgetOption, WidgetRadio, WidgetMultiselect:
		if len(w.Options()) == 0 {
			return fmt.Errorf("@%s %s: %w", w.Type, w.Name, ErrNoOptions)
		}
	case WidgetText, WidgetTextarea, WidgetCheckbox, WidgetToggle:
	}

	if def, ok := w.Attrs[AttrDefault]; ok {
		if _, err := w.Normalize(def); err != nil {
			return err
		}
	}

	return nil
}

// normalizeMulti keeps the picked values in option order, once each. An
// empty value picks nothing.
func (w Widget) normalizeMulti(value string) (string, error) {
	picked := map[string]bool{}

	for item := range strings.SplitSeq(value, ChoiceSep) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}

		if !slices.Contains(w.Options(), item) {
			return "", fmt.Errorf("@%s %s %q: %w", w.Type, w.Name, item, ErrBadValue)
		}

		picked[item] = true
	}

	var out []string

	for _, option := range w.Options() {
		if picked[option] {
			out = append(out, option)
			delete(picked, option)
		}
	}

	return strings.Join(out, ChoiceSep), nil
}

func (w Widget) bounds() (float64, float64, float64, error) {
	lo, err := w.number(AttrMin, DefaultMin)
	if err != nil {
		return 0, 0, 0, err
	}

	defaultHi := float64(DefaultMax)
	if w.Type == WidgetNumber {
		defaultHi = math.MaxFloat64
		if _, ok := w.Attrs[AttrMin]; !ok {
			lo = -math.MaxFloat64
		}
	}

	hi, err := w.number(AttrMax, defaultHi)
	if err != nil {
		return 0, 0, 0, err
	}

	step, err := w.number(AttrStep, DefaultStep)
	if err != nil {
		return 0, 0, 0, err
	}

	return lo, hi, step, nil
}

func (w Widget) number(key string, fallback float64) (float64, error) {
	raw, ok := w.Attrs[key]
	if !ok {
		return fallback, nil
	}

	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("@%s %s %s=%q: %w", w.Type, w.Name, key, raw, ErrBadNumber)
	}

	return value, nil
}

func (w Widget) normalizeNumber(value string) (string, error) {
	number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return "", fmt.Errorf("@%s %s %q: %w", w.Type, w.Name, value, ErrBadValue)
	}

	lo, hi, step, err := w.bounds()
	if err != nil {
		return "", err
	}

	number = math.Min(math.Max(number, lo), hi)

	if w.Type == WidgetSlider || w.Attrs[AttrStep] != "" {
		base := lo
		if base == -math.MaxFloat64 {
			base = 0
		}

		steps := math.Round((number - base) / step)
		number = base + steps*step

		if number > hi {
			number = base + (steps-1)*step
		}

		if number < lo {
			number = base + (steps+1)*step
		}
	}

	return formatNumber(number), nil
}

func formatNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
