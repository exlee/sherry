package runner_test

import (
	"strconv"
	"testing"

	"pgregory.net/rapid"

	"github.com/exlee/sherry/internal/runner"
)

func TestParseBashVersion(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		major := rapid.IntRange(0, 2*runner.AssocMajor).Draw(rt, "major")
		rest := rapid.StringMatching(`[0-9]{1,2}\.[0-9]{1,3}\([0-9]\)-[a-z]{0,8}`).Draw(rt, "rest")
		version := strconv.Itoa(major) + "." + rest

		info := runner.ParseBashVersion(version)
		if info.Version != version || info.Assoc != (major >= runner.AssocMajor) {
			rt.Fatalf("%q: %+v", version, info)
		}
	})
}

func TestParseBashVersionGarbage(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		version := rapid.StringMatching(`[^0-9][^.]*`).Draw(rt, "version")
		if runner.ParseBashVersion(version).Assoc {
			rt.Fatalf("%q has associative arrays", version)
		}
	})
}
