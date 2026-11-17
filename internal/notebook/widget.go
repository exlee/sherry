package notebook

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"axk.sh/sherry/internal/words"
)

// WidgetType names an input widget.
type WidgetType string

// Widget types.
const (
	WidgetSlider   WidgetType = "slider"
	WidgetNumber   WidgetType = "number"
	WidgetText     WidgetType = "text"
	WidgetTextarea WidgetType = "textarea"
	WidgetSelect   WidgetType = "select"
	WidgetCheckbox WidgetType = "checkbox"
)

// WidgetTypes lists every valid widget type.
func WidgetTypes() []WidgetType {
	return []WidgetType{WidgetSlider, WidgetNumber, WidgetText, WidgetTextarea, WidgetSelect, WidgetCheckbox}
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
)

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
	ErrNoOptions     = errors.New("select needs options=a,b,c")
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

// Options returns the choices of a select widget.
func (w Widget) Options() []string {
	raw := w.Attrs[AttrOptions]
	if raw == "" {
		return nil
	}

	return strings.Split(raw, ",")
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
	case WidgetSelect:
		if options := w.Options(); len(options) > 0 {
			return options[0]
		}
	case WidgetCheckbox:
		return CheckboxOff
	case WidgetText, WidgetTextarea:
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
	case WidgetSelect:
		if !slices.Contains(w.Options(), value) {
			return "", fmt.Errorf("@%s %s %q: %w", w.Type, w.Name, value, ErrBadValue)
		}
	case WidgetCheckbox:
		if value != CheckboxOn && value != CheckboxOff {
			return "", fmt.Errorf("@%s %s %q: %w", w.Type, w.Name, value, ErrBadValue)
		}
	case WidgetText, WidgetTextarea:
	}

	return value, nil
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
	case WidgetSelect:
		if len(w.Options()) == 0 {
			return fmt.Errorf("@%s %s: %w", w.Type, w.Name, ErrNoOptions)
		}
	case WidgetText, WidgetTextarea, WidgetCheckbox:
	}

	if def, ok := w.Attrs[AttrDefault]; ok {
		if _, err := w.Normalize(def); err != nil {
			return err
		}
	}

	return nil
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
