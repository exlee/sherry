package tutorial_test

import (
	"errors"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/notebook"
	"github.com/exlee/sherry/internal/shellast"
	"github.com/exlee/sherry/internal/tutorial"
)

// TestTopicsAreValidNotebooks checks that every tutorial has a summary and
// parses without marker, widget or bash errors.
func TestTopicsAreValidNotebooks(t *testing.T) {
	t.Parallel()

	topics := tutorial.List()
	if len(topics) == 0 {
		t.Fatal("no tutorial topics")
	}

	for _, topic := range topics {
		if topic.Summary == "" {
			t.Errorf("%s: no %q line", topic.Name, tutorial.SummaryPrefix)
		}

		for i, cell := range notebook.Load(topic.Source) {
			if _, err := notebook.ParseMarker(cell.Marker); err != nil {
				t.Errorf("%s cell %d: %v", topic.Name, i, err)
			}

			if _, errs := notebook.ParseWidgets(cell.Body); len(errs) > 0 {
				t.Errorf("%s cell %d: %v", topic.Name, i, errs)
			}

			if analysis := shellast.Analyze(cell.Body); analysis.Err != "" {
				t.Errorf("%s cell %d: %s", topic.Name, i, analysis.Err)
			}
		}
	}
}

// TestFind checks that Find returns every listed topic and rejects other
// names.
func TestFind(t *testing.T) {
	t.Parallel()

	topics := tutorial.List()

	rapid.Check(t, func(t *rapid.T) {
		name := rapid.OneOf(
			rapid.SampledFrom(namesOf(topics)),
			rapid.StringMatching(`[a-z]{0,10}`),
		).Draw(t, "name")

		topic, err := tutorial.Find(name)

		known := slices.Contains(namesOf(topics), name)
		if known && (err != nil || topic.Name != name) {
			t.Fatalf("Find(%q) = %v, %v", name, topic.Name, err)
		}

		if !known && !errors.Is(err, tutorial.ErrUnknownTopic) {
			t.Fatalf("Find(%q) error %v", name, err)
		}
	})
}

func namesOf(topics []tutorial.Topic) []string {
	names := make([]string, 0, len(topics))
	for _, topic := range topics {
		names = append(names, topic.Name)
	}

	return names
}
