package notebook_test

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/notebook"
	"github.com/exlee/sherry/internal/words"
)

// Tags and roles in the test notebooks.
const (
	devops = "devops"
	vendor = "vendor"
)

// lineGen draws notebook lines, biased toward markers and widget lines.
func lineGen() *rapid.Generator[string] {
	return rapid.OneOf(
		rapid.StringMatching(`[^\n]{0,20}`),
		rapid.StringMatching(`# ?%%( [a-z]{1,6}:)?( [a-z]{1,6})?( [a-z]=[a-z0-9]{0,3})?`),
		rapid.StringMatching(`# @(slider|text|select) [A-Z]{1,4}( min=[0-9])?`),
		rapid.Just(""),
	)
}

func sourceGen() *rapid.Generator[string] {
	return rapid.Custom(func(t *rapid.T) string {
		lines := rapid.SliceOfN(lineGen(), 0, 12).Draw(t, "lines")
		eol := rapid.SampledFrom([]string{"\n", "\r\n"}).Draw(t, "eol")
		trailing := rapid.Bool().Draw(t, "trailing")

		src := strings.Join(lines, eol)
		if trailing && src != "" {
			src += eol
		}

		return src
	})
}

// TestParseFormatLossless checks Format(Parse(s)) == s.
func TestParseFormatLossless(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		src := rapid.OneOf(sourceGen(), rapid.String()).Draw(t, "src")

		if got := notebook.Format(notebook.Parse(src)); got != src {
			t.Fatalf("round trip changed source:\n got %q\nwant %q", got, src)
		}
	})
}

// TestFormatParseCells checks that edited cells survive a save and reload:
// cells whose bodies hold no marker lines come back unchanged, with a newline
// added where a body did not end in one.
func TestFormatParseCells(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		cells := rapid.SliceOfN(rapid.Custom(func(t *rapid.T) notebook.Cell {
			lines := rapid.SliceOfN(rapid.StringMatching(`[^\n]{0,12}`).Filter(func(s string) bool { return !notebook.IsMarker(s) }), 0, 4).Draw(t, "lines")

			return notebook.Cell{
				Marker: rapid.StringMatching(`# %%( [a-z]{1,4})?\n`).Draw(t, "marker"),
				Body:   strings.Join(lines, "\n"),
			}
		}), 1, 6).Draw(t, "cells")

		got := notebook.Parse(notebook.Format(cells))
		if len(got) != len(cells) {
			t.Fatalf("got %d cells, want %d", len(got), len(cells))
		}

		for i, cell := range cells {
			want := cell.Body
			if i < len(cells)-1 && want != "" && !strings.HasSuffix(want, "\n") {
				want += "\n"
			}

			if got[i].Marker != cell.Marker || got[i].Body != want {
				t.Fatalf("cell %d: got %+v, want marker %q body %q", i, got[i], cell.Marker, want)
			}
		}
	})
}

// TestCellsStartAtMarkers checks that every parsed cell after the first one
// starts with a marker and no body line is a marker.
func TestCellsStartAtMarkers(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		cells := notebook.Parse(sourceGen().Draw(t, "src"))

		for i, cell := range cells {
			if i > 0 && cell.Marker == "" {
				t.Fatalf("cell %d has no marker", i)
			}

			for line := range strings.SplitSeq(cell.Body, "\n") {
				if notebook.IsMarker(line) {
					t.Fatalf("cell %d body holds marker %q", i, line)
				}
			}
		}
	})
}

func headerGen() *rapid.Generator[notebook.Header] {
	return rapid.Custom(func(t *rapid.T) notebook.Header {
		attrs := rapid.MapOfN(
			rapid.StringMatching(`[a-z_][a-z0-9_]{0,6}`).Filter(func(s string) bool { return s != notebook.TypeAttr && s != notebook.CondAttr }),
			rapid.StringMatching(`[^\x00]{0,10}`),
			0, 4,
		).Draw(t, "attrs")

		return notebook.Header{
			Kind:  rapid.SampledFrom(notebook.Kinds()).Draw(t, "kind"),
			Name:  rapid.StringMatching(`([A-Za-z0-9_.-][A-Za-z0-9_. -]{0,10})?`).Draw(t, "name"),
			Attrs: attrs,
		}
	})
}

// TestMarkerRoundTrip checks ParseMarker(FormatMarker(h)) == h.
func TestMarkerRoundTrip(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		header := headerGen().Draw(t, "header")

		line, err := notebook.FormatMarker(header)
		if err != nil {
			t.Skip("unquotable header")
		}

		if !notebook.IsMarker(strings.TrimSuffix(line, "\n")) {
			t.Fatalf("formatted marker %q is not a marker", line)
		}

		got, err := notebook.ParseMarker(line)
		if err != nil {
			t.Fatalf("parse %q: %v", line, err)
		}

		if got.Kind != header.Kind || got.Name != header.Name || !maps.Equal(got.Attrs, header.Attrs) {
			t.Fatalf("got %+v, want %+v (line %q)", got, header, line)
		}
	})
}

// TestTypeAttrOverridesKind checks the documented precedence of type=.
func TestTypeAttrOverridesKind(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		prefix := rapid.SampledFrom(notebook.Kinds()).Draw(t, "prefix")
		kind := rapid.SampledFrom(notebook.Kinds()).Draw(t, "kind")

		got, err := notebook.ParseMarker(notebook.MarkerPrefix + " " + string(prefix) + ": x " + notebook.TypeAttr + "=" + string(kind))
		if err != nil || got.Kind != kind {
			t.Fatalf("got %v, %v; want kind %v", got.Kind, err, kind)
		}
	})
}

func widgetGen() *rapid.Generator[notebook.Widget] {
	return rapid.Custom(func(t *rapid.T) notebook.Widget {
		kind := rapid.SampledFrom([]notebook.WidgetType{notebook.WidgetSlider, notebook.WidgetNumber}).Draw(t, "type")
		lo := rapid.IntRange(-1000, 1000).Draw(t, "min")
		hi := lo + rapid.IntRange(0, 1000).Draw(t, "span")
		step := rapid.SampledFrom([]string{"1", "0.5", "3", "0.1", "7"}).Draw(t, "step")

		return notebook.Widget{Type: kind, Name: "X", Attrs: map[string]string{
			notebook.AttrMin:  strconv.Itoa(lo),
			notebook.AttrMax:  strconv.Itoa(hi),
			notebook.AttrStep: step,
		}}
	})
}

// TestNormalizeNumberProperties checks that normalized numbers are idempotent
// and stay inside the widget bounds.
func TestNormalizeNumberProperties(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		widget := widgetGen().Draw(t, "widget")
		input := rapid.Float64Range(-1e6, 1e6).Draw(t, "input")

		once, err := widget.Normalize(strconv.FormatFloat(input, 'f', -1, 64))
		if err != nil {
			t.Fatalf("normalize: %v", err)
		}

		twice, err := widget.Normalize(once)
		if err != nil || twice != once {
			t.Fatalf("not idempotent: %q -> %q (%v)", once, twice, err)
		}

		value, _ := strconv.ParseFloat(once, 64)
		lo, _ := strconv.ParseFloat(widget.Attrs[notebook.AttrMin], 64)
		hi, _ := strconv.ParseFloat(widget.Attrs[notebook.AttrMax], 64)

		if value < lo || value > hi {
			t.Fatalf("%v outside [%v, %v]", value, lo, hi)
		}
	})
}

// TestDefaultIsNormalized checks that every widget default is a valid value.
func TestDefaultIsNormalized(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		widget := widgetGen().Draw(t, "widget")

		got, err := widget.Normalize(widget.Default())
		if err != nil || got != widget.Default() {
			t.Fatalf("default %q normalizes to %q (%v)", widget.Default(), got, err)
		}
	})
}

// TestParseWidgetLines checks that a generated widget line parses back into
// its name, type and attributes, at the right line.
func TestParseWidgetLines(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		name := rapid.StringMatching(`[A-Z_][A-Z0-9_]{0,6}`).Draw(t, "name")
		kind := rapid.SampledFrom([]notebook.WidgetType{notebook.WidgetText, notebook.WidgetTextarea, notebook.WidgetCheckbox}).Draw(t, "type")
		label := rapid.StringMatching(`[a-z ]{0,10}`).Draw(t, "label")
		before := rapid.IntRange(0, 4).Draw(t, "before")

		body := strings.Repeat("echo hi\n", before) + "# @" + string(kind) + " " + name + " " + notebook.AttrLabel + "='" + label + "'\n"

		widgets, errs := notebook.ParseWidgets(body)
		if len(errs) > 0 || len(widgets) != 1 {
			t.Fatalf("widgets %+v errors %+v", widgets, errs)
		}

		got := widgets[0]
		if got.Name != name || got.Type != kind || got.Attrs[notebook.AttrLabel] != label || got.Line != before {
			t.Fatalf("got %+v", got)
		}
	})
}

func FuzzParse(f *testing.F) {
	f.Add("#!/bin/bash\n# %% cell: a\necho $X\n# %%\n")
	f.Add("# %% pty: shell\nhtop")

	f.Fuzz(func(t *testing.T, src string) {
		cells := notebook.Parse(src)
		if got := notebook.Format(cells); got != src {
			t.Fatalf("lossy: %q -> %q", src, got)
		}

		for _, cell := range cells {
			_, _ = notebook.ParseMarker(cell.Marker)
			_, _ = notebook.ParseWidgets(cell.Body)
		}
	})
}

func BenchmarkParse(b *testing.B) {
	var src strings.Builder
	for i := range 200 {
		src.WriteString("# %% cell: c" + strconv.Itoa(i) + "\n# @slider N min=0 max=10\necho \"$N\"\n")
	}

	text := src.String()

	b.ReportAllocs()

	for b.Loop() {
		for _, cell := range notebook.Parse(text) {
			_, _ = notebook.ParseMarker(cell.Marker)
			_, _ = notebook.ParseWidgets(cell.Body)
		}
	}
}

// TestTagsRoundTrip checks that tags written into a marker come back in
// order, without blanks and duplicates.
func TestTagsRoundTrip(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		tags := rapid.SliceOfN(rapid.StringMatching(`[a-z-]{0,6}`), 0, 6).Draw(t, "tags")
		header := notebook.Header{Kind: notebook.KindCell, Name: "x", Attrs: map[string]string{notebook.TagsAttr: strings.Join(tags, " , ")}}

		marker, err := notebook.FormatMarker(header)
		if err != nil {
			t.Fatal(err)
		}

		parsed, err := notebook.ParseMarker(marker)
		if err != nil {
			t.Fatal(err)
		}

		var want []string
		for _, tag := range tags {
			if tag != "" && !slices.Contains(want, tag) {
				want = append(want, tag)
			}
		}

		if got := parsed.Tags(); !slices.Equal(got, want) {
			t.Fatalf("tags %q, want %q", got, want)
		}
	})
}

// TestCondRoundTrip checks that a bash condition after "if" survives the
// marker next to any name, tags and type, also names and conditions that
// hold the keyword themselves.
func TestCondRoundTrip(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		kw := notebook.CondKeyword
		cond := rapid.SampledFrom([]string{
			`[[ $ROLE == devops || $ROLE == sre ]]`,
			`test -n "$X" && [ "$Y" != 'a b' ]`,
			`grep -q ` + kw + ` file`,
			kw + ` true; then :; fi; true`,
			`[[ $A = "x=y" ]]`,
		}).Draw(t, "cond")
		name := rapid.SampledFrom([]string{"", "deploy", kw, "a " + kw + " b", "x" + kw}).Draw(t, "name")
		kind := rapid.SampledFrom([]notebook.Kind{notebook.KindCell, notebook.KindPTY}).Draw(t, "kind")
		attrs := map[string]string{}

		if rapid.Bool().Draw(t, "tagged") {
			attrs[notebook.TagsAttr] = rapid.SampledFrom([]string{devops, kw, "a," + kw}).Draw(t, "tags")
		}

		header := notebook.Header{Kind: kind, Name: name, Attrs: attrs, Cond: cond}

		marker, err := notebook.FormatMarker(header)
		if err != nil {
			t.Fatal(err)
		}

		parsed, err := notebook.ParseMarker(marker)
		if err != nil {
			t.Fatalf("%q: %v", marker, err)
		}

		if parsed.Cond != cond || parsed.Name != name || parsed.Kind != kind || !maps.Equal(parsed.Attrs, attrs) {
			t.Fatalf("%q parsed to %+v, want %+v", marker, parsed, header)
		}
	})
}

// TestSetupTakesNoCond checks that a condition on a setup cell is an error.
func TestSetupTakesNoCond(t *testing.T) {
	t.Parallel()

	marker, err := notebook.FormatMarker(notebook.Header{Kind: notebook.KindSetup, Cond: "true"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := notebook.ParseMarker(marker); !errors.Is(err, notebook.ErrSetupCond) {
		t.Fatalf("%q: err %v, want %v", marker, err, notebook.ErrSetupCond)
	}
}

// TestSpacedBlankLineBeforeMarkers checks that a spaced notebook has a blank
// line before every marker after the first line, that Spaced only appends
// line ends to bodies, and that a second Spaced changes nothing.
func TestSpacedBlankLineBeforeMarkers(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		cells := notebook.Parse(sourceGen().Draw(t, "src"))
		spaced := notebook.Spaced(cells)

		lines := strings.Split(notebook.Format(spaced), "\n")
		for i, line := range lines {
			if i > 0 && notebook.IsMarker(line) && strings.TrimSuffix(lines[i-1], "\r") != "" {
				t.Fatalf("line %d %q has no blank line before it", i, line)
			}
		}

		for i, cell := range spaced {
			if cell.Marker != cells[i].Marker || strings.TrimRight(cell.Body, "\r\n") != strings.TrimRight(cells[i].Body, "\r\n") {
				t.Fatalf("cell %d text changed: got %+v, from %+v", i, cell, cells[i])
			}
		}

		if again := notebook.Spaced(spaced); !slices.Equal(again, spaced) {
			t.Fatalf("second Spaced changed cells:\n got %+v\nwant %+v", again, spaced)
		}
	})
}

// TestWidgetExprsResolve checks that an attribute with an expansion keeps
// the widget pending until the expression has a value, and that the
// resolved widget validates the expanded value.
func TestWidgetExprsResolve(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		options := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z]{1,5}`), 1, 5, rapid.ID).Draw(t, "options")
		expr := rapid.SampledFrom([]string{`"$OPTS"`, `$OPTS`, `"${OPTS:-x}"`}).Draw(t, "expr")

		widgets, errs := notebook.ParseWidgets("# @option PICK " + notebook.AttrOptions + "=" + expr + "\n")
		if len(errs) > 0 || len(widgets) != 1 {
			t.Fatalf("widgets %+v errors %+v", widgets, errs)
		}

		widget := widgets[0]
		if !widget.Pending || widget.HasDefault() || !slices.Equal(widget.ExprList(), []string{expr}) {
			t.Fatalf("parsed %+v, want pending with expression %q", widget, expr)
		}

		if still, err := widget.Resolve(map[string]string{}); err != nil || !still.Pending {
			t.Fatalf("resolve without values: %+v, %v", still, err)
		}

		resolved, err := widget.Resolve(map[string]string{expr: strings.Join(options, ",")})
		if err != nil || resolved.Pending || !slices.Equal(resolved.Options(), options) {
			t.Fatalf("resolved %+v, %v", resolved, err)
		}

		if _, err := resolved.Normalize(options[0]); err != nil {
			t.Fatalf("option %q rejected: %v", options[0], err)
		}

		if empty, err := widget.Resolve(map[string]string{expr: ""}); !errors.Is(err, notebook.ErrNoOptions) || !empty.Pending {
			t.Fatalf("empty options: %+v, %v", empty, err)
		}
	})
}

// TestValidateIsCode checks that validate= keeps single-quoted bash code
// as written and rejects code with an expansion outside single quotes.
func TestValidateIsCode(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		code := `[[ $X == ` + rapid.StringMatching(`[a-z]{1,5}`).Draw(t, "word") + ` ]]`

		widgets, errs := notebook.ParseWidgets("# @text X " + notebook.AttrValidate + "='" + code + "'\n")
		if len(errs) > 0 || len(widgets) != 1 || widgets[0].Attrs[notebook.AttrValidate] != code {
			t.Fatalf("widgets %+v errors %+v", widgets, errs)
		}

		if _, errs := notebook.ParseWidgets("# @text X " + notebook.AttrValidate + `="` + code + `"` + "\n"); len(errs) != 1 {
			t.Fatalf("double-quoted validate parsed without error: %+v", errs)
		}
	})
}

func choiceGen() *rapid.Generator[[]notebook.Choice] {
	return rapid.Custom(func(t *rapid.T) []notebook.Choice {
		values := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z][a-z0-9_-]{0,5}`), 1, 6, rapid.ID).Draw(t, "values")
		choices := make([]notebook.Choice, 0, len(values))

		for _, value := range values {
			label := value
			if rapid.Bool().Draw(t, "labeled") {
				label = rapid.StringMatching(`[A-Za-z][A-Za-z0-9 ]{0,8}[A-Za-z0-9]`).Draw(t, "label")
			}

			choices = append(choices, notebook.Choice{Value: value, Label: label})
		}

		return choices
	})
}

// optionsAttr writes choices as options=: "v=Label" when the label differs.
func optionsAttr(choices []notebook.Choice) string {
	items := make([]string, 0, len(choices))

	for _, choice := range choices {
		item := choice.Value
		if choice.Label != choice.Value {
			item += notebook.ChoiceLabel + choice.Label
		}

		items = append(items, item)
	}

	return strconv.Quote(strings.Join(items, notebook.ChoiceSep+" "))
}

// TestChoicesRoundTrip checks that options= with and without labels parses
// back into its choices for every choosing widget.
func TestChoicesRoundTrip(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		choices := choiceGen().Draw(t, "choices")
		kind := rapid.SampledFrom([]notebook.WidgetType{notebook.WidgetOption, notebook.WidgetRadio, notebook.WidgetMultiselect}).Draw(t, "type")

		widgets, errs := notebook.ParseWidgets("# @" + string(kind) + " PICK " + notebook.AttrOptions + "=" + optionsAttr(choices) + "\n")
		if len(errs) > 0 || len(widgets) != 1 {
			t.Fatalf("widgets %+v errors %+v", widgets, errs)
		}

		if got := widgets[0].Choices(); !slices.Equal(got, choices) {
			t.Fatalf("choices %+v, want %+v", got, choices)
		}

		for _, choice := range choices {
			if _, err := widgets[0].Normalize(choice.Label + "#"); err == nil && choice.Label+"#" != choice.Value {
				t.Fatalf("label %q accepted as a value", choice.Label+"#")
			}
		}
	})
}

// TestMultiselectValue checks that a multiselect value keeps each picked
// value once, in option order, and rejects values outside the options.
func TestMultiselectValue(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		choices := choiceGen().Draw(t, "choices")
		widget := notebook.Widget{Type: notebook.WidgetMultiselect, Name: "M", Attrs: map[string]string{notebook.AttrOptions: strings.Trim(optionsAttr(choices), `"`)}}

		values := widget.Options()
		pickedValues := rapid.SliceOf(rapid.SampledFrom(values)).Draw(t, "picked")

		got, err := widget.Normalize(strings.Join(pickedValues, notebook.ChoiceSep))
		if err != nil {
			t.Fatal(err)
		}

		var want []string

		for _, value := range values {
			if slices.Contains(pickedValues, value) {
				want = append(want, value)
			}
		}

		if got != strings.Join(want, notebook.ChoiceSep) {
			t.Fatalf("Normalize(%q) = %q, want %q", pickedValues, got, want)
		}

		if again, err := widget.Normalize(got); err != nil || again != got {
			t.Fatalf("normalized value changed: %q -> %q (%v)", got, again, err)
		}

		if _, err := widget.Normalize(got + notebook.ChoiceSep + strings.Join(values, "") + "#"); !errors.Is(err, notebook.ErrBadValue) {
			t.Fatalf("unknown value accepted: %v", err)
		}
	})
}

// TestToggleIsBoolean checks that a toggle takes the checkbox values only
// and starts off.
func TestToggleIsBoolean(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		widget := notebook.Widget{Type: notebook.WidgetToggle, Name: "T", Attrs: map[string]string{}}
		value := rapid.String().Draw(t, "value")

		_, err := widget.Normalize(value)
		if valid := value == notebook.CheckboxOn || value == notebook.CheckboxOff; valid != (err == nil) {
			t.Fatalf("Normalize(%q) error %v", value, err)
		}

		if widget.Default() != notebook.CheckboxOff {
			t.Fatalf("default %q", widget.Default())
		}
	})
}

// legacyMarker writes header in the old form, "# %% kind: name attrs if
// cond", which files saved before the cellend markers use.
func legacyMarker(t *rapid.T, header notebook.Header) string {
	parts := []string{notebook.MarkerPrefix, string(header.Kind) + ":"}

	if header.Name != "" {
		quoted, err := words.Quote(header.Name)
		if err != nil {
			t.Skip("unquotable name")
		}

		if quoted == notebook.CondKeyword {
			quoted = "'" + quoted + "'"
		}

		parts = append(parts, quoted)
	}

	for _, key := range slices.Sorted(maps.Keys(header.Attrs)) {
		quoted, err := words.Quote(header.Attrs[key])
		if err != nil {
			t.Skip("unquotable attr")
		}

		parts = append(parts, key+"="+quoted)
	}

	if header.Cond != "" {
		parts = append(parts, notebook.CondKeyword, header.Cond)
	}

	return strings.Join(parts, " ") + "\n"
}

// TestLegacyMarkerParses checks that a marker in the old form parses to
// the same header as the marker that FormatMarker writes, and that the
// condition is written as the if= attribute.
func TestLegacyMarkerParses(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(t *rapid.T) {
		header := headerGen().Draw(t, "header")
		if header.Kind != notebook.KindSetup {
			header.Cond = rapid.SampledFrom([]string{"", `[[ $ROLE == devops ]]`, `test -n "$X"`, notebook.CondKeyword + ` true; then :; fi`}).Draw(t, "cond")
		}

		canonical, err := notebook.FormatMarker(header)
		if err != nil {
			t.Skip("unquotable header")
		}

		if header.Cond != "" && !strings.Contains(canonical, notebook.CondAttr+"="+header.Cond) {
			t.Fatalf("%q does not write the condition as %s=", canonical, notebook.CondAttr)
		}

		want, err := notebook.ParseMarker(canonical)
		if err != nil {
			t.Fatalf("parse %q: %v", canonical, err)
		}

		legacy := legacyMarker(t, header)

		got, err := notebook.ParseMarker(legacy)
		if err != nil {
			t.Fatalf("parse %q: %v", legacy, err)
		}

		if got.Kind != want.Kind || got.Name != want.Name || got.Cond != want.Cond || !maps.Equal(got.Attrs, want.Attrs) {
			t.Fatalf("%q parsed to %+v, %q to %+v", legacy, got, canonical, want)
		}
	})
}
