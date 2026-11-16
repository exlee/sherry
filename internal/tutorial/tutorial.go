// Package tutorial holds the tutorial notebooks of `sherry tutorial`.
//
// Each topic is an embedded notebook. Its second line is
// "# sherry tutorial: SUMMARY".
package tutorial

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

//go:embed topics/*.sh
var topics embed.FS

// SummaryPrefix starts the summary line of a topic.
const SummaryPrefix = "# sherry tutorial: "

// ErrUnknownTopic is returned for a topic that does not exist.
var ErrUnknownTopic = errors.New("unknown tutorial topic")

// Topic is one tutorial notebook.
type Topic struct {
	Name    string
	Summary string
	Source  string
}

// List returns every topic, sorted by name.
func List() []Topic {
	entries, err := fs.ReadDir(topics, "topics")
	if err != nil {
		return nil
	}

	out := make([]Topic, 0, len(entries))

	for _, entry := range entries {
		data, err := fs.ReadFile(topics, path.Join("topics", entry.Name()))
		if err != nil {
			continue
		}

		out = append(out, Topic{
			Name:    strings.TrimSuffix(entry.Name(), ".sh"),
			Summary: summary(string(data)),
			Source:  string(data),
		})
	}

	return out
}

// Find returns the topic with the given name.
func Find(name string) (Topic, error) {
	for _, topic := range List() {
		if topic.Name == name {
			return topic, nil
		}
	}

	return Topic{}, fmt.Errorf("%q: %w", name, ErrUnknownTopic)
}

func summary(src string) string {
	for line := range strings.SplitSeq(src, "\n") {
		if rest, ok := strings.CutPrefix(line, SummaryPrefix); ok {
			return rest
		}
	}

	return ""
}
